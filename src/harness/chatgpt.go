package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"aro.computer/ai/chatgpt"
	"github.com/arocomputer/diffuse/src/store/config"
)

// LoginPrompt reads a masked redirect until the browser completes sign-in or the
// context expires. An empty link asks for a corrected paste on the same attempt.
type LoginPrompt func(ctx context.Context, link string) (string, error)

// planError hides the service's own text, which can quote a credential.
func planError(action string) error {
	return errors.New("could not complete ChatGPT " + action + ". Try 'diffuse login chatgpt' again")
}

func planContext(ctx context.Context) context.Context {
	return chatgpt.WithHTTPClient(ctx, &http.Client{Transport: transport})
}

func planAccount(p config.Plan) chatgpt.Account {
	return chatgpt.Account{
		ClientID: p.Client, Subject: p.Subject, AccessToken: p.Access,
		RefreshToken: p.Refresh, ExpiresAt: p.Expires, Scopes: p.Scopes,
	}
}

// grant applies a new session to p. It refuses one that belongs to another account.
func grant(p config.Plan, a chatgpt.Account) (config.Plan, bool) {
	if a.AccessToken == "" || a.RefreshToken == "" || a.ExpiresAt <= time.Now().UnixMilli() || a.Subject == "" || a.ClientID == "" ||
		p.Client != "" && (a.ClientID != p.Client || a.Subject != p.Subject) {
		return p, false
	}
	p.Client, p.Subject, p.Access, p.Refresh = a.ClientID, a.Subject, a.AccessToken, a.RefreshToken
	p.Expires, p.Scopes = a.ExpiresAt, a.Scopes
	return p, true
}

// signIn waits for the browser or a pasted address. A bad paste leaves the
// original listener and exchange active.
func signIn(ctx context.Context, p config.Plan, prompt LoginPrompt) (chatgpt.Account, error) {
	options := chatgpt.Options{App: "Diffuse", HostID: p.Host}
	if p.Client != "" {
		previous := planAccount(p)
		options.Previous = &previous
	}
	attempt, err := chatgpt.Begin(options)
	if err != nil {
		return chatgpt.Account{}, planError("login")
	}
	defer attempt.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/auth/callback?", attempt.Port)
	for link := attempt.URL; ; link = "" {
		address, landed, err := awaitCallback(ctx, attempt.Callback, prompt, link)
		if err != nil {
			return chatgpt.Account{}, err
		}
		if !landed && !strings.HasPrefix(strings.TrimSpace(address), redirect) {
			continue
		}
		account, err := attempt.Finish(ctx, address)
		var correctable *chatgpt.CallbackError
		if !landed && errors.As(err, &correctable) {
			continue
		}
		if err != nil {
			return chatgpt.Account{}, planError("login")
		}
		return account, nil
	}
}

// awaitCallback cancels the prompt when the browser returns first. It waits for
// the prompt to finish so that only one reader ever owns the terminal.
func awaitCallback(ctx context.Context, callback <-chan string, prompt LoginPrompt, link string) (address string, landed bool, err error) {
	waiting, cancel := context.WithCancel(ctx)
	defer cancel()
	arrived := make(chan string, 1)
	go func() {
		defer close(arrived)
		select {
		case address := <-callback:
			arrived <- address
			cancel()
		case <-waiting.Done():
		}
	}()
	address, err = prompt(waiting, link)
	cancel()
	if browser, ok := <-arrived; ok {
		return browser, true, nil
	}
	return address, false, err
}

// LoginChatGPT saves the grant before selecting from the account's visible models.
func LoginChatGPT(ctx context.Context, prompt LoginPrompt, preferred string) (string, error) {
	ctx, cancel := context.WithTimeout(planContext(ctx), 5*time.Minute)
	defer cancel()
	var models []string
	err := config.AuthorizePlan(ctx, func(p *config.Plan) error {
		account, err := signIn(ctx, *p, prompt)
		if err != nil {
			return err
		}
		next, ok := grant(*p, account)
		if !ok {
			return planError("login")
		}
		// The grant is worth saving even if its models can't be listed yet.
		visible, _ := chatgpt.Models(ctx, account.AccessToken, "")
		for _, m := range visible {
			if config.HostedModelID(config.ChatGPT + "/" + m.Slug) {
				models = append(models, m.Slug)
			}
		}
		next.Models = models
		*p = next
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(models) == 0 {
		return "", errors.New("signed in, but no ChatGPT models were returned. Check plan access and retry login")
	}
	for _, m := range models {
		if m == preferred {
			return m, nil
		}
	}
	if preferred != "" {
		return "", errors.New("configured model unavailable on this ChatGPT plan. Select an eligible model with diffuse setup --provider chatgpt --model <id>")
	}
	return models[0], nil
}

// LogoutChatGPT clears local tokens even if revocation cannot be confirmed.
func LogoutChatGPT() (bool, error) {
	preset, _ := config.Find(config.ChatGPT)
	settings := config.Settings{Provider: preset.ID, Endpoint: preset.Endpoint}
	if key, _, err := settings.Credential(); err != nil || key == "" {
		return err == nil, err
	}
	ctx, cancel := context.WithTimeout(planContext(context.Background()), 45*time.Second)
	defer cancel()
	revoked := true
	err := config.UpdatePlan(ctx, func(p *config.Plan) error {
		revoked = chatgpt.Revoke(ctx, planAccount(*p), "")
		*p = config.Plan{Host: p.Host, Client: p.Client, Subject: p.Subject}
		return nil
	})
	return revoked, err
}

// planKey returns an access token that outlives the review, renewing it under
// the account lock because the refresh token rotates.
func planKey(ctx context.Context, budget time.Duration) (string, error) {
	ctx = planContext(ctx)
	var key string
	err := config.UpdatePlan(ctx, func(p *config.Plan) error {
		if p.Access == "" {
			return errors.New("run 'diffuse login chatgpt' to sign in")
		}
		if p.Expires <= time.Now().Add(budget+time.Minute).UnixMilli() {
			account, err := chatgpt.Refresh(ctx, planAccount(*p), "")
			next, ok := grant(*p, account)
			if err != nil || !ok {
				return planError("refresh")
			}
			*p = next
		}
		key = p.Access
		return nil
	})
	return key, err
}
