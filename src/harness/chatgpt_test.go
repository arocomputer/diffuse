package harness

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/harness/tools"
	"github.com/arocomputer/diffuse/src/store/config"
)

const planFixture = `
import {generateKeyPairSync, sign} from "node:crypto"
const localFetch = globalThis.fetch
const log = console.log
let auth, jwk
console.log = line => {
  log(line)
  const url = JSON.parse(line).url
  if (!url) return
  auth = new URL(url).searchParams
  const target = new URL(auth.get("redirect_uri"))
  if (target.hostname !== "127.0.0.1") process.exit(1)
  target.search = new URLSearchParams({state:auth.get("state"), client_id:"app", code:"fixture"})
  if (automatic) localFetch(target, {redirect: "error"}).catch(()=>process.exit(1))
}
globalThis.fetch = async (url, options) => {
  const body = options.body
  switch (url) {
    case "https://auth.openai.com/api/accounts/oauth/token": {
      if (body.get("client_id") !== "app") break
      if (body.get("refresh_token") === "renew")
        return Response.json({access_token:"rotated", refresh_token:"next"})
      if (body.get("code") !== "fixture" || !auth.get("ext_agent_host_id").startsWith("urn:uuid:")) break
      const {privateKey,publicKey} = generateKeyPairSync("rsa",{modulusLength:2048})
      jwk = {...publicKey.export({format:"jwk"}),kid:"one"}
      const encode = x=>Buffer.from(JSON.stringify(x)).toString("base64url")
      const claims = {iss:"https://auth.openai.com",aud:"app",sub:"subject",nonce:auth.get("nonce"),exp:Date.now()/1000+300}
      const jwt = encode({kid:"one",alg:"RS256"})+"."+encode(claims)
      const id_token = jwt+"."+sign("RSA-SHA256",Buffer.from(jwt),privateKey).toString("base64url")
      return Response.json({id_token,access_token:"initial",refresh_token:"renew",scope:auth.get("scope"),expires_in:60})
    }
    case "https://auth.openai.com/.well-known/jwks.json": return Response.json({keys:[jwk]})
    case "https://api.openai.com/v1/models":
      if (options.headers.authorization !== "Bearer initial") break
      return Response.json({models:[{slug:"hidden"},{slug:"first",visibility:"list"},{slug:"preferred",visibility:"list"}]})
    case "https://auth.openai.com/api/accounts/oauth/revoke":
      return new Response("",{status:body.get("token")==="next"?200:400})
    case "https://api.openai.com/v1/responses": {
      const req = JSON.parse(body)
      if (options.headers.authorization !== "Bearer rotated" || req.tools[0].type !== "namespace" ||
          req.tools[0].name !== "diffuse" || req.max_output_tokens !== undefined || req.store !== false) break
      const call = {type:"function_call",call_id:"1",namespace:"diffuse",name:"diffuse.read",arguments:"{}"}
      return new Response("data: "+JSON.stringify({type:"response.completed",response:{status:"completed",output:[call]}})+"\n\n")
    }
  }
  throw Error("unexpected request")
}
`

func planHome(t *testing.T, automatic bool) {
	t.Helper()
	t.Setenv("DIFFUSE_HOME", t.TempDir()+"/private")
	t.Setenv("OPENAI_API_KEY", "api-billing")
	t.Setenv("DIFFUSE_API_KEY", "custom-billing")
	original := workerSource
	t.Cleanup(func() { workerSource = original })
	workerSource = "const automatic = " + strconv.FormatBool(automatic) + "\n" + planFixture + original
}

func waitForBrowser(ctx context.Context, _ string) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func TestChatGPTRemoteLoginRetriesOnTheSameAttempt(t *testing.T) {
	planHome(t, false)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var valid string
	attempts := 0
	model, err := LoginChatGPT(ctx, func(_ context.Context, link string) (string, error) {
		attempts++
		switch attempts {
		case 1:
			u, err := url.Parse(link)
			if err != nil {
				return "", err
			}
			q := u.Query()
			valid = q.Get("redirect_uri") + "?code=fixture&client_id=app&state=" + q.Get("state")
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
	planHome(t, true)
	model, err := LoginChatGPT(t.Context(), waitForBrowser, "preferred")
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
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	w, err := c.startWorker(ctx, "instructions", "input", tools.Definitions(false, false))
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	reply, err := w.next(ctx, &engine.Stats{})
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
	planHome(t, true)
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
	planHome(t, true)
	if model, err := LoginChatGPT(t.Context(), waitForBrowser, ""); err != nil || model != "first" {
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
