package config

// Custom requires an explicit Chat Completions URL and model.
const Custom = "custom"

// ChatGPT uses a plan grant and the account's live model list.
const ChatGPT = "chatgpt"

var plan = Provider{ID: ChatGPT, Name: "ChatGPT subscription", Protocol: "responses", Endpoint: "https://api.openai.com/v1/responses",
	Subscription: true, Detail: "Plan · diffuse login chatgpt"}

// Claude runs the operator's own claude program, which keeps its own sign-in.
const Claude = "claude"

var claude = Provider{ID: Claude, Name: "Claude subscription", Protocol: "claude", Endpoint: "https://api.anthropic.com/v1/messages", Model: "claude-sonnet-5-5",
	Subscription: true, External: true, Catalog: "anthropic", Detail: "Plan · your Claude Code program"}

// Provider describes a model destination and its authentication defaults.
type Provider struct {
	ID       string
	Name     string
	Protocol string // "chat", "messages", "responses" or "claude"
	Endpoint string
	KeyEnv   string // environment variable holding the key; empty for local servers, ChatGPT and Claude
	Model    string // default model; empty for local and account-specific models
	Local    bool

	Subscription bool   // signs in to a plan instead of taking an API key
	External     bool   // another program keeps the sign-in, for reviews the operator starts
	Catalog      string // a subscription's models.dev provider; empty when its models depend on the account
	Detail       string // menu description, replacing the name and key variable
}

// All returns the providers in menu order.
func All() []Provider { return append(append([]Provider(nil), all...), plan, claude) }

func Find(id string) (Provider, bool) {
	switch id {
	case ChatGPT:
		return plan, true
	case Claude:
		return claude, true
	}
	for _, p := range all {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// LoginProviders lists the presets that diffuse login accepts. ChatGPT and
// Claude come first because they take no API key.
func LoginProviders() []string {
	ids := []string{ChatGPT, Claude}
	for _, p := range all {
		if !p.Local {
			ids = append(ids, p.ID)
		}
	}
	return ids
}
