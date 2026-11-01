package capture

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Policy is operator-supplied, never loaded from repository configuration.
// Exact-path allows override automatic rules, but cannot conflict with Deny.
type Policy struct {
	Allow []string
	Deny  []string
}

// Exclusion records withheld context without quoting sensitive content.
type Exclusion struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Disclose clones admitted source from both sides and strips withheld diff quotes and
// diffs. Rules are conservative heuristics, not a comprehensive secret detector. A changed
// file that is binary on the side a review would read (head, or base when the change
// deleted it) is withheld too, with the reason "binary file": no reviewer can read it
// as text, so it is never required for, or counted as, coverage.
func Disclose(input Snapshot, policy Policy) (Snapshot, []Exclusion, error) {
	allow, deny := map[string]bool{}, map[string]bool{}
	for i, list := range [][]string{policy.Allow, policy.Deny} {
		target := allow
		if i == 1 {
			target = deny
		}
		for _, name := range list {
			_, head := input.Files[name]
			_, base := input.BaseFiles[name]
			if !safePath(name) || target[name] || (!head && !base) {
				return Snapshot{}, nil, fmt.Errorf("invalid, duplicate or absent disclosure path")
			}
			target[name] = true
		}
	}
	for name := range allow {
		if deny[name] {
			return Snapshot{}, nil, fmt.Errorf("conflicting disclosure overrides")
		}
	}
	names := map[string]bool{}
	for name := range input.Files {
		names[name] = true
	}
	for name := range input.BaseFiles {
		names[name] = true
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	out := Snapshot{Request: input.Request, Files: map[string]File{}, BaseFiles: map[string]File{}, Diffs: map[string]string{}, GuidanceIgnored: input.GuidanceIgnored, Author: input.Author}
	out.Request.ChangedFiles = append([]string(nil), input.Request.ChangedFiles...)
	out.Request.Lines = nil
	out.Request.ExcludedFiles = nil
	if deny[GuidancePath] && out.Request.Guidance != "" {
		// --exclude-path withholds the guidance file like any other file.
		out.Request.Guidance, out.GuidanceIgnored = "", "withheld by --exclude-path"
	}
	changed := map[string]bool{}
	for _, name := range input.Request.ChangedFiles {
		changed[name] = true
	}
	var excluded []Exclusion
	withheld := map[string]bool{}
	for _, name := range ordered {
		if !safePath(name) {
			return Snapshot{}, nil, fmt.Errorf("unsafe disclosure path")
		}
		reason := ""
		if deny[name] {
			reason = "operator policy"
		} else if !allow[name] {
			reason = sensitive(name, input.BaseFiles[name].Content, input.Files[name].Content)
		}
		if reason == "" && changed[name] && binaryChange(name, input.BaseFiles, input.Files) {
			reason = "binary file"
		}
		if reason != "" {
			excluded = append(excluded, Exclusion{name, reason})
			withheld[name] = true
			continue
		}
		if diff, ok := input.Diffs[name]; ok {
			out.Diffs[name] = diff
		}
		for i, source := range []map[string]File{input.BaseFiles, input.Files} {
			if file, ok := source[name]; ok {
				if file.Mode != "100644" && file.Mode != "100755" {
					return Snapshot{}, nil, fmt.Errorf("unsupported disclosure mode")
				}
				file.Content = bytes.Clone(file.Content)
				if i == 0 {
					out.BaseFiles[name] = file
				} else {
					out.Files[name] = file
				}
			}
		}
	}
	for _, name := range out.Request.ChangedFiles {
		if withheld[name] {
			out.Request.ExcludedFiles = append(out.Request.ExcludedFiles, name)
		}
	}
	for _, line := range input.Request.Lines {
		if !withheld[line.Path] {
			out.Request.Lines = append(out.Request.Lines, line)
		}
	}
	// Sort policy copies, not caller-owned slices, for stable scope identity.
	policy.Allow = append([]string(nil), policy.Allow...)
	sort.Strings(policy.Allow)
	policy.Deny = append([]string(nil), policy.Deny...)
	sort.Strings(policy.Deny)
	out.Request.Identity.ContextDigest = contextDigest(out.BaseFiles, out.Files, &policy, excluded)
	return out, excluded, nil
}

// binaryChange reports whether the side a review reads of a changed file (head, or
// base when the change deleted it) is not text.
func binaryChange(name string, base, head map[string]File) bool {
	file, ok := head[name]
	if !ok {
		file = base[name]
	}
	return !textSource(file.Content)
}

// sensitive examines both revisions so deleting a credential cannot disclose it.
func sensitive(name string, contents ...[]byte) string {
	lower := strings.ToLower(name)
	base := path.Base(lower)
	if base == ".env" || strings.HasPrefix(base, ".env.") || base == "credentials" || base == "credentials.json" || base == "id_rsa" || base == "id_ed25519" || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".p12") {
		return "sensitive path"
	}
	if base == "agents.md" || base == "claude.md" || base == "opencode.json" || base == "opencode.jsonc" || strings.Contains("/"+lower, "/.claude/") || strings.Contains("/"+lower, "/.opencode/") || strings.Contains("/"+lower, "/.codex/") || base == ".mcp.json" {
		return "agent configuration"
	}
	for _, content := range contents {
		if bytes.Contains(content, []byte("PRIVATE KEY-----")) || bytes.Contains(content, []byte("ghp_")) || bytes.Contains(content, []byte("github_pat_")) || bytes.Contains(content, []byte("AKIA")) {
			return "credential marker"
		}
	}
	return ""
}

// contextDigest binds admitted bytes, policy and exclusions independently of raw change identity.
func contextDigest(base, head map[string]File, policy *Policy, excluded []Exclusion) string {
	data, _ := json.Marshal(struct {
		Version, Base, Head string
		Policy              *Policy
		Excluded            []Exclusion
	}{"disclosure-v1", digest(base), digest(head), policy, excluded})
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
