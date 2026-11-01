package capture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// gitReader runs bounded plumbing without inheriting credentials or Git overrides.
type gitReader struct {
	ctx                         context.Context
	executable, directory, home string
	isolated                    bool
}

// boundedOutput rejects excess output. Do not embed bytes.Buffer: its ReaderFrom
// method would let io.Copy bypass this writer's size checks.
type boundedOutput struct {
	buffer    bytes.Buffer
	remaining int
	exceeded  bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > b.remaining {
		b.exceeded = true
		return 0, fmt.Errorf("Git output exceeds capture limit")
	}
	b.remaining -= len(p)
	return b.buffer.Write(p)
}

// execute supplies an allowlisted environment and disables executable Git extensions.
func (g gitReader) execute(limit int, args ...string) ([]byte, error) {
	flags := []string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-c", "core.hooksPath=" + os.DevNull}
	cmd := exec.CommandContext(g.ctx, g.executable, append(flags, args...)...)
	cmd.Dir = g.directory
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + g.home, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1"}
	if g.isolated {
		cmd.Env = append(cmd.Env, "GIT_CEILING_DIRECTORIES="+g.directory)
	}
	out := &boundedOutput{remaining: limit}
	cmd.Stdout = out
	err := cmd.Run()
	if out.exceeded {
		return nil, fmt.Errorf("Git output exceeds capture limit")
	}
	if g.ctx.Err() != nil {
		return nil, g.ctx.Err()
	}
	return out.buffer.Bytes(), err
}

// run suppresses Git's potentially source-bearing diagnostics in returned errors.
func (g gitReader) run(limit int, args ...string) ([]byte, error) {
	out, err := g.execute(limit, args...)
	if err != nil {
		return nil, fmt.Errorf("git %s failed: %w", args[0], err)
	}
	return out, nil
}

// revision resolves only commits; end-of-options prevents revision flag injection.
func (g gitReader) revision(ref string) (string, error) {
	out, err := g.run(256, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	return strings.TrimSpace(string(out)), err
}

// tree reads committed objects directly, avoiding smudge filters and checkout hooks.
func (g gitReader) tree(revision string, total *int) (map[string]File, error) {
	listing, err := g.run(maxFileBytes, "ls-tree", "-r", "-z", revision)
	if err != nil {
		return nil, err
	}
	files := make(map[string]File)
	for _, entry := range bytes.Split(listing, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		header, name, ok := strings.Cut(string(entry), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") || !safePath(name) {
			return nil, fmt.Errorf("unsupported committed tree entry")
		}
		if len(files) >= maxFiles {
			return nil, fmt.Errorf("committed tree exceeds %d files", maxFiles)
		}
		content, err := g.run(maxFileBytes, "cat-file", "blob", fields[2])
		if err != nil {
			return nil, err
		}
		*total += len(content)
		if *total > maxTotalBytes {
			return nil, fmt.Errorf("captured source exceeds 64 MiB")
		}
		files[name] = File{Mode: fields[0], Content: content}
	}
	return files, nil
}

// diff operates on captured temporary bytes, never on a changing live worktree. Three
// lines of context make the patch readable as the diff a reviewer is shown.
func (g gitReader) diff() ([]byte, error) {
	out, err := g.execute(maxFileBytes, "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "--unified=3", "--", "before", "after")
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return nil, fmt.Errorf("captured diff failed: %w", err)
	}
	return out, nil
}

// Locate returns the repository top-level directory and the full HEAD commit for
// directory, using the same isolated Git environment as capture. It reads no
// source and fails for an unborn HEAD or a directory outside a repository.
func Locate(ctx context.Context, directory string) (root, head string, err error) {
	git, err := exec.LookPath("git")
	if err != nil {
		return "", "", fmt.Errorf("Git is required: %w", err)
	}
	temp, err := os.MkdirTemp("", "diffuse-locate-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(temp)
	g := gitReader{ctx: ctx, executable: git, directory: directory, home: temp}
	out, err := g.run(4096, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", fmt.Errorf("not inside a Git repository")
	}
	root = strings.TrimSuffix(string(out), "\n")
	g.directory = root
	if head, err = g.revision("HEAD"); err != nil {
		return "", "", fmt.Errorf("repository has no commits")
	}
	return root, head, nil
}

// defaultBase discovers local symbolic remote HEADs without contacting a server.
// Multiple candidates are ambiguous even if they currently point to equal trees.
func (g gitReader) defaultBase() (string, error) {
	data, err := g.run(maxFileBytes, "for-each-ref", "--format=%(refname)%09%(symref)", "refs/remotes/")
	if err != nil {
		return "", err
	}
	var candidates []string
	for _, line := range strings.Split(string(data), "\n") {
		name, target, ok := strings.Cut(line, "\t")
		if ok && strings.HasSuffix(name, "/HEAD") && strings.HasPrefix(target, "refs/remotes/") {
			candidates = append(candidates, target)
		}
	}
	if len(candidates) != 1 {
		return "", fmt.Errorf("cannot discover a unique local default branch; select --base explicitly")
	}
	return candidates[0], nil
}

// mergeBase rejects unrelated or multiply-merged histories instead of guessing
// which changes belong to the branch. Both inputs are resolved full commit IDs.
func (g gitReader) mergeBase(base, head string) (string, error) {
	data, err := g.run(4096, "merge-base", "--all", base, head)
	if err != nil {
		return "", fmt.Errorf("cannot resolve a common ancestor; select a related --base: %w", err)
	}
	bases := strings.Fields(string(data))
	if len(bases) != 1 {
		return "", fmt.Errorf("multiple merge bases; select an unambiguous --base")
	}
	return bases[0], nil
}
