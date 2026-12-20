package harness

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/harness/tools"
	"github.com/arocomputer/diffuse/src/store/config"
)

var signingKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
})

// planService stands in for OpenAI. It learns the attempt's nonce from the
// sign-in link, as the real service does.
type planService struct{ auth url.Values }

func (s *planService) callback(link string) string {
	address, _ := url.Parse(link)
	s.auth = address.Query()
	return s.auth.Get("redirect_uri") + "?code=fixture&client_id=app&state=" + url.QueryEscape(s.auth.Get("state"))
}

// browser completes sign-in on the loopback listener, then waits to be cancelled.
func (s *planService) browser(ctx context.Context, link string) (string, error) {
	res, err := http.Get(s.callback(link))
	if err != nil {
		return "", err
	}
	res.Body.Close()
	<-ctx.Done()
	return "", ctx.Err()
}

func (s *planService) idToken() string {
	encode := func(v any) string {
		data, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(data)
	}
	signed := encode(map[string]string{"kid": "one", "alg": "RS256"}) + "." + encode(map[string]any{
		"iss": "https://auth.openai.com", "aud": "app", "sub": "subject", "nonce": s.auth.Get("nonce"), "exp": time.Now().Add(5 * time.Minute).Unix()})
	digest := sha256.Sum256([]byte(signed))
	signature, _ := rsa.SignPKCS1v15(rand.Reader, signingKey(), crypto.SHA256, digest[:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func (s *planService) answer(t *testing.T, r *http.Request, body string) (int, string) {
	encode := func(v any) string {
		data, _ := json.Marshal(v)
		return string(data)
	}
	form, _ := url.ParseQuery(body)
	switch r.URL.String() {
	case "https://auth.openai.com/api/accounts/oauth/token":
		if form.Get("client_id") == "app" && form.Get("refresh_token") == "renew" {
			return 200, `{"access_token":"rotated","refresh_token":"next"}`
		}
		if form.Get("client_id") == "app" && form.Get("code") == "fixture" && strings.HasPrefix(s.auth.Get("ext_agent_host_id"), "urn:uuid:") {
			return 200, encode(map[string]any{"id_token": s.idToken(), "access_token": "initial", "refresh_token": "renew", "scope": s.auth.Get("scope"), "expires_in": 60})
		}
	case "https://auth.openai.com/.well-known/jwks.json":
		key := signingKey().PublicKey
		return 200, encode(map[string]any{"keys": []map[string]string{{"kid": "one", "kty": "RSA",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
	case "https://api.openai.com/v1/models":
		if r.Header.Get("Authorization") == "Bearer initial" {
			return 200, `{"models":[{"slug":"hidden"},{"slug":"first","visibility":"list"},{"slug":"preferred","visibility":"list"}]}`
		}
	case "https://auth.openai.com/api/accounts/oauth/revoke":
		if form.Get("token") == "next" {
			return 200, ""
		}
		return 400, ""
	case "https://api.openai.com/v1/responses":
		var request struct {
			Store *bool
			Limit *int `json:"max_output_tokens"`
			Tools []struct{ Type, Name string }
		}
		if json.Unmarshal([]byte(body), &request) == nil && r.Header.Get("Authorization") == "Bearer rotated" && len(request.Tools) == 1 &&
			request.Tools[0].Type == "namespace" && request.Tools[0].Name == "diffuse" && request.Limit == nil && request.Store != nil && !*request.Store {
			return 200, event(map[string]any{"type": "response.completed", "response": map[string]any{"status": "completed", "output": []any{
				map[string]string{"type": "function_call", "call_id": "1", "namespace": "diffuse", "name": "diffuse.read", "arguments": "{}"}}}})
		}
	}
	t.Errorf("unexpected request to %s", r.URL)
	return 500, ""
}

func planHome(t *testing.T) *planService {
	t.Helper()
	t.Setenv("DIFFUSE_HOME", t.TempDir()+"/private")
	t.Setenv("OPENAI_API_KEY", "api-billing")
	t.Setenv("DIFFUSE_API_KEY", "custom-billing")
	service := &planService{}
	offline(t, func(r *http.Request, body string) (int, string) { return service.answer(t, r, body) })
	return service
}

func TestChatGPTRemoteLoginRetriesOnTheSameAttempt(t *testing.T) {
	service := planHome(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var valid string
	attempts := 0
	model, err := LoginChatGPT(ctx, func(_ context.Context, link string) (string, error) {
		attempts++
		switch attempts {
		case 1:
			valid = service.callback(link)
			return strings.Replace(valid, "127.0.0.1", "example.invalid", 1), nil
		case 2:
			return valid + "wrong", nil
		case 3:
			return valid, nil
		}
		return "", errors.New("valid redirect rejected")
	}, "preferred")
	if err != nil || model != "preferred" || attempts != 3 {
		t.Fatalf("remote sign-in after %d submissions: %v model %q", attempts, err, model)
	}
}

func TestChatGPTSubscriptionUsesRotatedGrantForNamespacedTools(t *testing.T) {
	service := planHome(t)
	model, err := LoginChatGPT(t.Context(), service.browser, "preferred")
	if err != nil || model != "preferred" {
		t.Fatalf("sign-in: %v model %q", err, model)
	}
	path, _ := config.Path()
	if err := config.Save(path, config.Settings{Provider: config.ChatGPT, Model: model}); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Current()
	if err != nil {
		t.Fatal(err)
	}
	c, err := Connect(settings)
	if err != nil || c.Profile().Adapter != "chatgpt-v1" {
		t.Fatalf("subscription configuration: %v", err)
	}
	conv, err := c.converse(t.Context(), "instructions", "input", tools.Result{}, tools.Definitions(false, false))
	if err != nil {
		t.Fatal(err)
	}
	reply, err := conv.next(t.Context(), update{}, &engine.Stats{})
	if err != nil || len(reply.Calls) != 1 || reply.Calls[0].Name != "read" {
		t.Fatalf("plan tool call: %v", err)
	}
	ids, err := config.SavedProviders()
	if err != nil || len(ids) != 1 || ids[0] != config.ChatGPT {
		t.Fatal("subscription missing from saved providers")
	}
	choices, err := config.PlanModels()
	if err != nil || len(choices) != 2 || choices[1].ID != "chatgpt/preferred" {
		t.Fatal("renewal lost plan models")
	}
	if revoked, err := LogoutChatGPT(); err != nil || !revoked {
		t.Fatalf("rotated token not revoked: %v", err)
	}
	if _, err := Connect(settings); err == nil {
		t.Fatal("fell back to API billing after logout")
	}
	s, _ := config.Current()
	saved, _ := s.KeyPath()
	data, err := os.ReadFile(saved)
	if err != nil || !bytes.Contains(data, []byte("client_id")) || bytes.Contains(data, []byte("token")) {
		t.Fatal("sign-out must retain only the registration")
	}
}

func TestChatGPTRejectsAPIKeyAndCredentialRedirection(t *testing.T) {
	planHome(t)
	if _, err := (config.Settings{Provider: config.ChatGPT, Model: "m", APIKeyEnv: "OPENAI_API_KEY"}).Resolve(); err == nil {
		t.Fatal("accepted key override")
	}
	s, _ := (config.Settings{Provider: config.ChatGPT, Model: "m"}).Resolve()
	s.Endpoint = "https://example.invalid/v1/responses"
	if _, err := FromSettings(s, ""); err == nil {
		t.Fatal("accepted another subscription endpoint")
	}
	if _, _, err := s.Credential(); err == nil {
		t.Fatal("accepted another credential destination")
	}
}

func TestFailedRevocationStillClearsChatGPTSession(t *testing.T) {
	service := planHome(t)
	if model, err := LoginChatGPT(t.Context(), service.browser, ""); err != nil || model != "first" {
		t.Fatalf("plan model selection: %v", err)
	}
	if revoked, err := LogoutChatGPT(); err != nil || revoked {
		t.Fatalf("expected unconfirmed revocation: %v", err)
	}
	s, _ := (config.Settings{Provider: config.ChatGPT, Model: "m"}).Resolve()
	if key, _, err := s.Credential(); key != "" || err != nil {
		t.Fatal("kept local grant")
	}
}
