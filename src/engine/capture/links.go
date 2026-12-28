package capture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// Link adds approved, nonrecursive trees only to the readable head namespace.
// The caller supplies local paths. Repository input can only request names.
func (s *Snapshot) Link(ctx context.Context, approved map[string]string) error {
	if len(s.Request.Repositories) == 0 {
		return nil
	}
	if len(s.Request.Links) != 0 {
		return fmt.Errorf("repository links already resolved")
	}
	for _, files := range []map[string]File{s.Files, s.BaseFiles} {
		for name := range files {
			if name == "@linked" || strings.HasPrefix(name, "@linked/") {
				return fmt.Errorf("repository uses the reserved @linked path")
			}
		}
	}
	total := 0
	for _, files := range []map[string]File{s.Files, s.BaseFiles} {
		for _, f := range files {
			total += len(f.Content)
		}
	}
	hash := sha256.New()
	hash.Write([]byte(s.Request.Identity.ContextDigest))
	for _, name := range s.Request.Repositories {
		if err := ctx.Err(); err != nil {
			return err
		}
		link := report.Link{Repository: name}
		dir := approved[name]
		switch {
		case dir == "":
			link.Reason = "not authorized"
		case len(s.Request.Links) >= 8:
			link.Reason = "repository limit reached"
		default:
			tree, err := linkedTree(ctx, dir, &total)
			if err != nil || len(tree.Files)+len(s.Files) > maxFiles {
				link.Reason = "snapshot unavailable or over limit"
				break
			}
			link.Head = tree.Request.Identity.HeadSHA
			link.Prefix = "@linked/" + name + "/"
			for file, data := range tree.Files {
				s.Files[link.Prefix+file] = data
			}
			hash.Write([]byte(tree.Request.Identity.ContextDigest))
		}
		s.Request.Links = append(s.Request.Links, link)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, _ := json.Marshal(s.Request.Links)
	hash.Write(data)
	s.Request.Identity.ContextDigest = hex.EncodeToString(hash.Sum(nil))
	return nil
}

func linkedTree(ctx context.Context, dir string, total *int, paths ...string) (Snapshot, error) {
	root, head, err := Locate(ctx, dir)
	if err != nil || !filepath.IsAbs(dir) || filepath.Clean(dir) != root {
		return Snapshot{}, fmt.Errorf("expected the root of a linked checkout")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return Snapshot{}, err
	}
	temp, err := os.MkdirTemp("", "diffuse-link-")
	if err != nil {
		return Snapshot{}, err
	}
	defer os.RemoveAll(temp)
	g := gitReader{ctx: ctx, executable: git, directory: root, home: temp}
	entries, err := g.list(head, paths...)
	if err != nil {
		return Snapshot{}, err
	}
	trees, err := g.read(total, entries)
	if err != nil {
		return Snapshot{}, err
	}
	files := trees[0]
	tree, _, err := Disclose(Snapshot{Files: files, BaseFiles: files}, Policy{})
	tree.Request.Identity.HeadSHA = head
	return tree, err
}
