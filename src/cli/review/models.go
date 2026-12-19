package review

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/cli/manage"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/publish/github"
	"github.com/arocomputer/diffuse/src/store/config"
)

func automaticLevel(r report.Request) (string, string) {
	excluded := make(map[string]bool, len(r.ExcludedFiles))
	for _, name := range r.ExcludedFiles {
		excluded[name] = true
	}
	files := 0
	for _, name := range r.ChangedFiles {
		if excluded[name] {
			continue
		}
		files++
		for _, part := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
			return strings.ContainsRune("/._-", r)
		}) {
			switch part {
			case "auth", "authn", "authz", "oauth", "authentication", "authorization", "permission", "permissions", "credential", "credentials", "migration", "migrations":
				return "deep", "sensitive path"
			}
		}
	}
	lines := len(r.Lines)
	scope := plural(files, "file") + ", " + plural(lines, "changed line")
	switch {
	case files >= 15 || lines >= 1000:
		return "deep", scope
	case files >= 5 || lines >= 200:
		return "medium", scope
	default:
		return "default", scope
	}
}

func knownLab(name string) string {
	family, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(name)), "/")
	family, rest, _ := strings.Cut(family, " ")
	if family == "claude" && rest != "" && !strings.HasPrefix(rest, "<") {
		switch word, _, _ := strings.Cut(rest, " "); word {
		case "code", "opus", "sonnet", "haiku":
		default:
			return ""
		}
	}
	family, _, _ = strings.Cut(family, "-")
	if family != "o1" && family != "o3" && family != "o4" {
		family = strings.TrimRight(family, "0123456789.")
	}
	switch family {
	case "gpt", "chatgpt", "codex", "openai", "o1", "o3", "o4":
		return "openai"
	case "claude", "anthropic":
		return "anthropic"
	case "gemini", "google", "gemma":
		return "google"
	case "kimi", "moonshotai", "moonshot":
		return "moonshot"
	case "qwen", "alibaba":
		return "alibaba"
	case "glm", "zai", "z.ai":
		return "zai"
	case "grok", "xai":
		return "xai"
	case "llama", "meta":
		return "meta"
	case "deepseek", "mistral", "minimax":
		return family
	}
	return ""
}

func modelLab(models config.ReviewModels, id string) string {
	if lab := models.Labs[id]; lab != "" {
		return lab
	}
	_, name, _ := strings.Cut(id, "/")
	return knownLab(name)
}

func authorLab(branch, title string, trailers []string) string {
	hints := trailers
	if prefix, _, ok := strings.Cut(branch, "/"); ok {
		hints = append(hints, prefix)
	}
	if strings.HasPrefix(title, "[") {
		if tag, _, ok := strings.Cut(title[1:], "]"); ok {
			hints = append(hints, tag)
		}
	}
	var author string
	for _, hint := range hints {
		lab := knownLab(hint)
		if lab == "" {
			continue
		}
		if author != "" && lab != author {
			return ""
		}
		author = lab
	}
	return author
}

func (o options) author(ctx context.Context, r report.Request, target github.Target) string {
	if lab := knownLab(o.authorLab); lab != "" {
		return lab
	}
	if o.authorLab != "" || o.working {
		return o.authorLab
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	branch, trailers := capture.AuthorHints(ctx, o.directory, r.Identity.BaseSHA, r.Identity.HeadSHA)
	if target.HeadSHA == r.Identity.HeadSHA {
		if target.HeadRef != "" {
			branch = target.HeadRef
		}
		return authorLab(branch, target.Title, trailers)
	}
	return authorLab(branch, "", trailers)
}

func (o options) selectModel(ctx context.Context, s config.Settings, r report.Request, target github.Target) (config.Settings, string, error) {
	m := s.ReviewModels
	level, reason := o.level, ""
	pinned := level != "" && level != "auto"
	if level == "auto" || level == "" && m.Auto {
		level, reason = automaticLevel(r)
		reason = "auto " + level + " · " + reason
	} else if pinned {
		reason = level
	}
	id := s.Provider + "/" + s.Model
	if level == "medium" || level == "deep" {
		choice := m.Medium
		if level == "deep" {
			choice = m.Deep
		}
		if choice != "" {
			id = choice
		} else if pinned {
			return s, "", fmt.Errorf("no %s reviewer configured. Choose one in diffuse settings", level)
		} else {
			reason += " · unassigned, using default"
		}
	}
	if !pinned && (len(m.Alternates) > 0 || o.authorLab != "") {
		author := o.author(ctx, r, target)
		reviewer := modelLab(m, id)
		note := "author unknown"
		switch {
		case author == "":
		case reviewer == "":
			note = "reviewer lab unknown"
		case reviewer != author:
			note = "different lab from " + author
		default:
			note = "no eligible alternative for " + author
			provider, _, _ := strings.Cut(id, "/")
			for _, alternate := range m.Alternates {
				crossProvider := !strings.HasPrefix(alternate, provider+"/")
				if crossProvider && o.authorLab == "" {
					continue
				}
				if lab := modelLab(m, alternate); lab != "" && lab != author {
					id, note = alternate, "different lab from "+author
					break
				}
			}
		}
		reason = strings.TrimPrefix(reason+" · "+note, " · ")
	}
	selected, err := s.ForModel(id)
	return selected, reason, err
}

func (o options) needsChanges(m config.ReviewModels) bool {
	return o.level == "auto" || o.level == "" && (m.Auto || len(m.Alternates) > 0 && !o.working && o.authorLab == "")
}

func destination(s, verifier config.Settings, reason string, verbose bool) string {
	where := s.Provider + "/" + s.Model
	if s.Provider == config.Custom {
		where += " · " + s.Endpoint
	}
	if verbose {
		where = manage.ReviewerName(s)
	}
	if verbose && reason != "" {
		where += " · " + reason
	}
	if verifier.Model != "" {
		where += " · verify with " + verifier.Provider + "/" + verifier.Model
	}
	return where
}

// approvedLinks requires a grant for the requesting checkout or PR repository
// and every model that could receive the captured bytes.
func approvedLinks(ctx context.Context, o options, target github.Target, settings, reviewer, verifier config.Settings) map[string]string {
	source := target.Repo
	if !o.publish {
		root, _, err := capture.Locate(ctx, o.directory)
		if err != nil {
			return nil
		}
		source = root
	}
	approved := map[string]string{}
	for name, grant := range settings.Repositories {
		if source == "" || !slices.Contains(grant.Sources, source) || !slices.Contains(grant.Destinations, reviewer.Provider+"/"+reviewer.Model) {
			continue
		}
		if verifier.Provider != "" && !slices.Contains(grant.Destinations, verifier.Provider+"/"+verifier.Model) {
			continue
		}
		approved[name] = grant.Path
	}
	return approved
}
