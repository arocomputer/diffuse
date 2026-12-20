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

	"github.com/arocomputer/diffuse/src/engine/report"
)

// Policy specifies operator overrides for exact repository paths.
type Policy struct {
	Allow     []string
	Deny      []string
	PriorDeny []string // Saved exclusions still apply if a file disappears and later returns.
}

const agentConfiguration = "agent configuration"

// Exclusion records withheld context without quoting sensitive content.
type Exclusion struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Disclose filters both revisions and binds the admitted bytes and exclusions to the change identity.
func Disclose(input Snapshot, policy Policy) (Snapshot, []Exclusion, error) {
	cfg, exclude, err := policyFor(input.BaseFiles)
	if err != nil {
		return Snapshot{}, nil, err
	}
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
	for _, name := range policy.PriorDeny {
		if !safePath(name) {
			return Snapshot{}, nil, fmt.Errorf("invalid saved disclosure path")
		}
		deny[name] = true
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
	out := Snapshot{Request: input.Request, Files: map[string]File{}, BaseFiles: map[string]File{}, Diffs: map[string]string{}, GuidanceIgnored: input.GuidanceIgnored}
	out.Request.ChangedFiles = append([]string(nil), input.Request.ChangedFiles...)
	out.Request.Lines = nil
	out.Request.ExcludedFiles, out.Request.AgentFiles = nil, nil
	changed := map[string]bool{}
	for _, name := range input.Request.ChangedFiles {
		changed[name] = true
	}
	var excluded []Exclusion
	withheld, agent := map[string]bool{}, map[string]bool{}
	for _, name := range ordered {
		if !safePath(name) {
			return Snapshot{}, nil, fmt.Errorf("unsafe disclosure path")
		}
		reason := ""
		if exclude != nil && exclude.MatchString(name) {
			reason = "repository policy"
		} else if deny[name] {
			reason = "operator policy"
		} else if input.BaseFiles[name].Mode == symlinkMode || input.Files[name].Mode == symlinkMode {
			reason = "symlink"
		} else if !allow[name] {
			reason = sensitive(name, input.BaseFiles[name].Content, input.Files[name].Content)
		}
		if reason == "" && changed[name] && binaryChange(name, input.BaseFiles, input.Files) {
			reason = "binary file"
		}
		if reason != "" {
			excluded = append(excluded, Exclusion{name, reason})
			withheld[name] = true
			agent[name] = reason == agentConfiguration
			if (name == out.Request.GuidancePath || out.Request.GuidancePath == "" && name == GuidancePath) && out.Request.Guidance != "" {
				out.Request.Guidance = ""
				out.GuidanceIgnored = reason
				if deny[name] {
					out.GuidanceIgnored = "withheld by --exclude-path"
				}
			}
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
			if agent[name] {
				out.Request.AgentFiles = append(out.Request.AgentFiles, name)
			}
		}
	}
	for _, line := range input.Request.Lines {
		if !withheld[line.Path] {
			out.Request.Lines = append(out.Request.Lines, line)
		}
	}
	out.directoryGuides(ordered, withheld, input.BaseFiles)
	out.Request.Repositories = cfg.Context.Repositories
	if !deny[referencesFile] && (exclude == nil || !exclude.MatchString(referencesFile)) {
		if err := out.referencesFor(input.BaseFiles, withheld); err != nil {
			return Snapshot{}, nil, err
		}
	}
	policy.Allow = append([]string(nil), policy.Allow...)
	sort.Strings(policy.Allow)
	policy.Deny = append([]string(nil), policy.Deny...)
	sort.Strings(policy.Deny)
	out.Request.Identity.ContextDigest = contextDigest(out.BaseFiles, out.Files, &policy, excluded)
	if _, ok := input.BaseFiles[policyFile]; ok || len(out.Request.ContextFiles) > 0 {
		data, _ := json.Marshal([]any{out.Request.Identity.ContextDigest, cfg, out.Request.ContextFiles})
		sum := sha256.Sum256(data)
		out.Request.Identity.ContextDigest = hex.EncodeToString(sum[:])
	}
	return out, excluded, nil
}

// directoryGuides only considers admitted base files above an admitted change.
// The root brief gets first use of the budget, followed by directory path order.
func (s *Snapshot) directoryGuides(paths []string, withheld map[string]bool, base map[string]File) {
	s.Request.ScopedGuidance = nil
	left := MaxGuidanceBytes - len(s.Request.Guidance)
	for _, name := range paths {
		prefix, ok := strings.CutSuffix(name, "/"+GuidancePath)
		legacy := ""
		if !ok {
			prefix, ok = strings.CutSuffix(name, "/"+legacyGuide)
			if _, exists := base[prefix+"/"+GuidancePath]; exists {
				continue
			}
			legacy = legacyGuide
		}
		file := s.BaseFiles[name]
		if !ok || len(file.Content) == 0 {
			continue
		}
		for _, change := range s.Request.ChangedFiles {
			if withheld[change] || !strings.HasPrefix(change, prefix+"/") {
				continue
			}
			why := guidanceProblem(file.Content)
			size := len(prefix) + len(file.Content)
			if why == "" && size > left {
				why = "combined guidance exceeds 8 KiB"
			}
			if why != "" {
				s.SkippedGuides = append(s.SkippedGuides, Exclusion{name, why})
			} else {
				s.Request.ScopedGuidance = append(s.Request.ScopedGuidance, report.DirectoryGuide{Directory: prefix, Path: legacy, Text: string(file.Content)})
				left -= size
			}
			break
		}
	}
}

func binaryChange(name string, base, head map[string]File) bool {
	return !textSource(base[name].Content) || !textSource(head[name].Content)
}

// CheckGuidance applies the same size, text and credential checks to personal rules.
func CheckGuidance(text string) error {
	if why := guidanceProblem([]byte(text)); why != "" {
		return fmt.Errorf("invalid local rules: %s", why)
	}
	if why := sensitive(GuidancePath, []byte(text)); why != "" {
		return fmt.Errorf("invalid local rules: %s", why)
	}
	return nil
}

// sensitive examines both revisions so deleting a credential cannot disclose it.
func sensitive(name string, contents ...[]byte) string {
	lower := strings.ToLower(name)
	base := path.Base(lower)
	guide := strings.HasSuffix("/"+name, "/"+GuidancePath) || strings.HasSuffix("/"+name, "/"+legacyGuide)
	if _, tail, ok := strings.Cut("/"+lower, "/.diffuse/"); ok && (!guide || strings.Contains(tail, "/")) {
		return "private Diffuse data"
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") || base == "credentials" || base == "credentials.json" || base == "auth.json" || base == "id_rsa" || base == "id_ed25519" || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".p12") {
		return "sensitive path"
	}
	if base == "agents.md" && !guide || base == "claude.md" || base == "opencode.json" || base == "opencode.jsonc" || strings.Contains("/"+lower, "/.claude/") || strings.Contains("/"+lower, "/.opencode/") || strings.Contains("/"+lower, "/.codex/") || base == ".mcp.json" {
		return agentConfiguration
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
