package capture

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/arocomputer/diffuse/src/engine/report"
)

const policyFile = ".diffuse/config.json"
const referencesFile = ".diffuse/files.json"

type repositoryPolicy struct {
	Schema  string   `json:"$schema"`
	Exclude []string `json:"exclude"`
	Context struct {
		Repositories []string `json:"repositories"`
	} `json:"context"`
}

type referenceList struct {
	Schema string `json:"$schema"`
	Files  []struct {
		Path        string   `json:"path"`
		Description string   `json:"description"`
		Scope       []string `json:"scope"`
	} `json:"files"`
}

func readPolicy(base map[string]File, name string, dst any) error {
	f, ok := base[name]
	if !ok {
		return nil
	}
	if f.Mode == symlinkMode || len(f.Content) > 64<<10 || sensitive("policy", f.Content) != "" {
		return fmt.Errorf("%s: unsafe or oversized base file", name)
	}
	d := jsontext.NewDecoder(bytes.NewReader(f.Content))
	for d.PeekKind() != 0 {
		tok, err := d.ReadToken()
		if err != nil || tok.Kind() == 'n' {
			return fmt.Errorf("%s: invalid value at %q", name, d.StackPointer())
		}
	}
	if err := json.Unmarshal(f.Content, dst, json.RejectUnknownMembers(true)); err != nil {
		var field *json.SemanticError
		if errors.As(err, &field) {
			return fmt.Errorf("%s: invalid or unknown setting %q", name, field.JSONPointer)
		}
		return fmt.Errorf("%s: invalid JSON", name)
	}
	return nil
}

// globs matches whole repository paths. Only a complete ** segment crosses directories.
func globs(patterns []string) (*regexp.Regexp, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	replace := strings.NewReplacer(`\*`, `[^/]*`, `\?`, `[^/]`)
	var b strings.Builder
	b.WriteString("^(?:")
	for i, pattern := range patterns {
		if !safePath(pattern) || len(pattern) > 256 || i >= 64 {
			return nil, fmt.Errorf("invalid or excessive path patterns")
		}
		if i > 0 {
			b.WriteByte('|')
		}
		parts := strings.Split(pattern, "/")
		for j, part := range parts {
			if part == "**" {
				if j == len(parts)-1 {
					b.WriteString(".*")
				} else {
					b.WriteString("(?:[^/]+/)*")
				}
				continue
			}
			if strings.Contains(part, "**") {
				return nil, fmt.Errorf("** must occupy a whole path segment")
			}
			part = regexp.QuoteMeta(part)
			b.WriteString(replace.Replace(part))
			if j < len(parts)-1 {
				b.WriteByte('/')
			}
		}
	}
	b.WriteString(")$")
	return regexp.Compile(b.String())
}

var repositoryName = regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)

func policyFor(base map[string]File) (repositoryPolicy, *regexp.Regexp, error) {
	var cfg repositoryPolicy
	if err := readPolicy(base, policyFile, &cfg); err != nil {
		return cfg, nil, err
	}
	seen := map[string]bool{}
	for _, name := range cfg.Context.Repositories {
		if !repositoryName.MatchString(name) || !safePath(name) || seen[name] || len(name) > 200 || len(seen) >= 8 {
			return cfg, nil, fmt.Errorf("%s: expected at most eight distinct owner/name entries in context.repositories", policyFile)
		}
		seen[name] = true
	}
	exclude, err := globs(cfg.Exclude)
	if err != nil {
		return cfg, nil, fmt.Errorf("%s: exclude: %w", policyFile, err)
	}
	return cfg, exclude, nil
}

// referencesFor applies scope only to admitted changes. A reference never
// authorizes a read and the description is untrusted navigation data.
func (s *Snapshot) referencesFor(base map[string]File, withheld map[string]bool) error {
	if _, ok := base[referencesFile]; !ok {
		return nil
	}
	var list referenceList
	if err := readPolicy(base, referencesFile, &list); err != nil {
		return err
	}
	if list.Files == nil || len(list.Files) > 64 {
		return fmt.Errorf("%s: expected files array of up to 64 entries", referencesFile)
	}
	for i, ref := range list.Files {
		scope, err := globs(ref.Scope)
		if err != nil || !safePath(ref.Path) || len(ref.Path) > 1024 || len(ref.Description) > 512 || strings.IndexFunc(ref.Description, unicode.IsControl) >= 0 || CheckGuidance(ref.Description) != nil {
			return fmt.Errorf("%s: invalid files[%d] path, scope or description", referencesFile, i)
		}
		file, ok := s.Files[ref.Path]
		if !ok || !textSource(file.Content) {
			continue
		}
		for _, change := range s.Request.ChangedFiles {
			if !withheld[change] && (scope == nil || scope.MatchString(change)) {
				s.Request.ContextFiles = append(s.Request.ContextFiles, report.ContextFile{Path: ref.Path, Description: ref.Description})
				break
			}
		}
	}
	return nil
}

// CheckRepository validates committed inputs offline without a working-tree scan.
func CheckRepository(ctx context.Context, directory string) error {
	total := 0
	tree, err := linkedTree(ctx, directory, &total, policyFile, referencesFile, GuidancePath, legacyGuide)
	if err == nil {
		for _, name := range []string{GuidancePath, legacyGuide} {
			if f, ok := tree.BaseFiles[name]; ok {
				return CheckGuidance(string(f.Content))
			}
		}
	}
	return err
}
