package harness

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/store/config"
)

type planReply struct {
	Account config.Plan
	Models  []string
	Revoked bool
	URL     string
	Retry   bool
}

// LoginPrompt reads a masked redirect until the browser completes sign-in or the
// context expires. An empty link asks for a corrected paste on the same attempt.
type LoginPrompt func(ctx context.Context, link string) (string, error)

func runPlanWorker(ctx context.Context, action string, p config.Plan, prompt LoginPrompt) (planReply, error) {
	bun, err := bunPath()
	if err != nil {
		return planReply{}, err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	w, err := launch(ctx, bun)
	if err != nil {
		return planReply{}, err
	}
	defer w.close()
	failed := errors.New("could not complete ChatGPT " + action + ". Try 'diffuse login chatgpt' again")
	if json.NewEncoder(w.input).Encode(map[string]any{"plan": map[string]any{"action": action, "account": p}}) != nil {
		return planReply{}, failed
	}
	read := func() (r planReply, ok bool) {
		ok = w.output.Scan() && json.Unmarshal(w.output.Bytes(), &r) == nil
		return
	}
	r, ok := read()
	if action == "login" {
		if !ok || !strings.HasPrefix(r.URL, "https://auth.openai.com/api/accounts/authorize?") || strings.ContainsAny(r.URL, "\r\n\x1b") {
			return planReply{}, failed
		}
		link := r.URL
		for {
			waiting, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				r, ok = read()
				cancel()
				close(done)
			}()
			address, err := prompt(waiting, link)
			if waiting.Err() == nil {
				if err == nil && json.NewEncoder(w.input).Encode(address) != nil {
					err = failed
				}
				if err != nil {
					stop()
					<-done
					return planReply{}, err
				}
			}
			<-done
			if !ok || !r.Retry {
				break
			}
			link = ""
		}
	}
	if !ok {
		return planReply{}, failed
	}
	if action != "logout" {
		a := &r.Account
		if a.Access == "" || a.Refresh == "" || a.Expires <= time.Now().UnixMilli() || a.Subject == "" || a.Client == "" ||
			p.Client != "" && (a.Client != p.Client || a.Subject != p.Subject) {
			return planReply{}, failed
		}
		a.Host = p.Host
		if action == "refresh" {
			a.Models = p.Models
		}
	}
	return r, nil
}

// LoginChatGPT saves the grant before selecting from the account's visible models.
func LoginChatGPT(ctx context.Context, prompt LoginPrompt, preferred string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var models []string
	err := config.AuthorizePlan(ctx, func(p *config.Plan) error {
		r, err := runPlanWorker(ctx, "login", *p, prompt)
		if err != nil {
			return err
		}
		*p = r.Account
		for _, slug := range r.Models {
			if config.HostedModelID(config.ChatGPT + "/" + slug) {
				models = append(models, slug)
			}
		}
		p.Models = models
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
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	revoked := true
	err := config.UpdatePlan(ctx, func(p *config.Plan) error {
		if p.Refresh != "" {
			r, _ := runPlanWorker(ctx, "logout", *p, nil)
			revoked = r.Revoked
		}
		*p = config.Plan{Host: p.Host, Client: p.Client, Subject: p.Subject}
		return nil
	})
	return revoked, err
}

func planKey(ctx context.Context, budget time.Duration) (string, error) {
	var key string
	err := config.UpdatePlan(ctx, func(p *config.Plan) error {
		if p.Access == "" {
			return errors.New("run 'diffuse login chatgpt' to sign in")
		}
		if p.Expires <= time.Now().Add(budget+time.Minute).UnixMilli() {
			r, err := runPlanWorker(ctx, "refresh", *p, nil)
			if err != nil {
				return err
			}
			*p = r.Account
		}
		key = p.Access
		return nil
	})
	return key, err
}
