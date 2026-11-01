// Providers lists the hosted and local model providers the diffuse reviewer
// can use. A provider is data, not code: a name, the request URL of one of two protocols
// (OpenAI-style Chat Completions, which nearly everyone speaks, or Anthropic Messages),
// the environment variable holding its key, and a default model. The table in
// providers_table.go is generated from the models.dev catalogue by scripts/providers.

package store

// Custom is the provider ID for an operator's own Chat Completions URL. It is not in the
// table: the config supplies its endpoint and model.
const Custom = "custom"

// Provider describes one way to reach a model.
type Provider struct {
	ID       string // short name used by `diffuse setup --provider` and the config
	Name     string // display name
	Protocol string // "chat" or "messages"
	Endpoint string // full request URL
	KeyEnv   string // environment variable holding the key; empty for local servers
	Model    string // default model; empty when the user must name one (local servers)
	Local    bool
}

// All returns the providers in menu order.
func All() []Provider { return append([]Provider(nil), all...) }

// Find returns the provider with the given ID.
func Find(id string) (Provider, bool) {
	for _, p := range all {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}
