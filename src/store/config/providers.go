package config

// Custom requires an explicit Chat Completions URL and model.
const Custom = "custom"

// ChatGPT uses a plan grant and the account's live model list.
const ChatGPT = "chatgpt"

var plan = Provider{ID: ChatGPT, Name: "ChatGPT subscription", Protocol: "responses", Endpoint: "https://api.openai.com/v1/responses"}

// Provider describes a model destination and its authentication defaults.
type Provider struct {
	ID       string
	Name     string
	Protocol string // "chat", "messages" or "responses"
	Endpoint string
	KeyEnv   string // environment variable holding the key; empty for local servers and ChatGPT
	Model    string // default model; empty for local and account-specific models
	Local    bool
}

// All returns the providers in menu order.
func All() []Provider { return append(append([]Provider(nil), all...), plan) }

func Find(id string) (Provider, bool) {
	if id == ChatGPT {
		return plan, true
	}
	for _, p := range all {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// LoginProviders lists the presets that accept locally saved credentials.
func LoginProviders() []string {
	ids := []string{ChatGPT}
	for _, p := range all {
		if !p.Local {
			ids = append(ids, p.ID)
		}
	}
	return ids
}
