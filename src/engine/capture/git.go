package capture

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type gitReader struct {
	ctx                         context.Context
	executable, directory, home string
	isolated                    bool
}

// Embedding bytes.Buffer would let io.Copy bypass the limit through ReaderFrom.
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

func (g gitReader) command(args ...string) *exec.Cmd {
	flags := []string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-c", "core.hooksPath=" + os.DevNull}
	cmd := exec.CommandContext(g.ctx, g.executable, append(flags, args...)...)
	cmd.Dir = g.directory
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + g.home, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1"}
	if g.isolated {
		cmd.Env = append(cmd.Env, "GIT_CEILING_DIRECTORIES="+g.directory)
	}
	return cmd
}

func (g gitReader) execute(limit int, args ...string) ([]byte, error) {
	cmd := g.command(args...)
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

type treeEntry struct{ path, mode, id string }

func (g gitReader) list(revision string, paths ...string) ([]treeEntry, error) {
	listing, err := g.run(maxFileBytes, append([]string{"ls-tree", "-r", "-z", revision, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	var entries []treeEntry
	for entry := range bytes.SplitSeq(listing, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		header, name, ok := strings.Cut(string(entry), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || fields[1] != "blob" || !supportedMode(fields[0]) || !safePath(name) {
			return nil, fmt.Errorf("unsupported committed tree entry")
		}
		if len(entries) >= maxFiles {
			return nil, fmt.Errorf("committed tree exceeds %d files", maxFiles)
		}
		entries = append(entries, treeEntry{name, fields[0], fields[2]})
	}
	return entries, nil
}

// read loads committed objects directly, avoiding smudge filters and checkout hooks. Each
// distinct blob is read once and shared, but every file counts toward the total.
func (g gitReader) read(total *int, trees ...[]treeEntry) ([]map[string]File, error) {
	blobs := map[string][]byte{}
	var ids strings.Builder
	for _, entries := range trees {
		for _, e := range entries {
			if _, ok := blobs[e.id]; !ok {
				blobs[e.id] = nil
				ids.WriteString(e.id + "\n")
			}
		}
	}
	out := make([]map[string]File, len(trees))
	for i := range out {
		out[i] = make(map[string]File, len(trees[i]))
	}
	if len(blobs) == 0 {
		return out, nil
	}
	cmd := g.command("cat-file", "--batch")
	cmd.Stdin = strings.NewReader(ids.String())
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	r := bufio.NewReader(pipe)
	for i, entries := range trees {
		for _, e := range entries {
			if blobs[e.id] == nil {
				content, err := readBlob(r, e.id, maxTotalBytes-*total)
				if err != nil {
					if g.ctx.Err() != nil {
						return nil, g.ctx.Err()
					}
					return nil, err
				}
				blobs[e.id] = content
			}
			content := blobs[e.id]
			if *total += len(content); *total > maxTotalBytes {
				return nil, fmt.Errorf("captured source exceeds 64 MiB")
			}
			out[i][e.path] = File{Mode: e.mode, Content: content}
		}
	}
	if _, err := r.ReadByte(); err != io.EOF {
		return nil, fmt.Errorf("unexpected git cat-file output")
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("git cat-file failed: %w", err)
	}
	return out, nil
}

// Git frames each batch result with an object header and a mandatory LF after the raw bytes.
func readBlob(r *bufio.Reader, id string, remaining int) ([]byte, error) {
	header, err := r.ReadSlice('\n')
	if err != nil {
		return nil, fmt.Errorf("missing git cat-file header")
	}
	size, ok := strings.CutPrefix(string(header[:len(header)-1]), id+" blob ")
	n, err := strconv.Atoi(size)
	if !ok || err != nil || n < 0 || n > maxFileBytes {
		return nil, fmt.Errorf("invalid or oversized committed blob")
	}
	if n > remaining {
		return nil, fmt.Errorf("captured source exceeds 64 MiB")
	}
	content := make([]byte, n)
	if _, err := io.ReadFull(r, content); err != nil {
		return nil, fmt.Errorf("incomplete committed blob")
	}
	if end, err := r.ReadByte(); err != nil || end != '\n' {
		return nil, fmt.Errorf("invalid git cat-file separator")
	}
	return content, nil
}

// diff returns one patch per name, using a single Git process for them all. It runs in the
// temporary directory to keep repository-local Git settings out of the patches, and numbers
// the files so that Git's path order matches names.
func (g gitReader) diff(before, after map[string]File, names []string) ([][]byte, error) {
	if len(names) == 0 {
		return nil, nil
	}
	for side, files := range map[string]map[string]File{"before": before, "after": after} {
		if err := os.Mkdir(filepath.Join(g.directory, side), 0700); err != nil {
			return nil, err
		}
		for i, name := range names {
			if err := os.WriteFile(filepath.Join(g.directory, side, fmt.Sprintf("%08d", i)), files[name].Content, 0600); err != nil {
				return nil, err
			}
		}
	}
	out, err := g.execute(len(names)*maxFileBytes, "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "--unified=3", "--", "before", "after")
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return nil, fmt.Errorf("captured diff failed: %w", err)
	}
	// Every source line in a patch has a prefix, so only a header can start with "diff".
	patches := make([][]byte, 0, len(names))
	for len(out) > 0 {
		end := len(out)
		if i := bytes.Index(out, []byte("\ndiff --git ")); i >= 0 {
			end = i + 1
		}
		if end > maxFileBytes {
			return nil, fmt.Errorf("captured diff failed: Git output exceeds capture limit")
		}
		patches = append(patches, out[:end])
		out = out[end:]
	}
	if len(patches) != len(names) {
		return nil, fmt.Errorf("captured diff failed: unexpected Git output")
	}
	return patches, nil
}

// Locate returns the repository root and full HEAD commit without reading source files.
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

// Branch returns the current branch only if HEAD still matches the captured commit.
func Branch(ctx context.Context, root, head string) string {
	git, err := exec.LookPath("git")
	if err != nil {
		return ""
	}
	g := gitReader{ctx: ctx, executable: git, directory: root, home: "/"}
	name, err := g.run(1024, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return ""
	}
	if tip, err := g.revision("HEAD"); err != nil || tip != head {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(string(name)), "refs/heads/")
}

// Descends checks local ancestry without fetching missing commits.
func Descends(ctx context.Context, root, head, previous string) bool {
	git, err := exec.LookPath("git")
	if err != nil || len(previous) != 40 && len(previous) != 64 || strings.Trim(previous, "0123456789abcdef") != "" {
		return false
	}
	g := gitReader{ctx: ctx, executable: git, directory: root, home: "/"}
	_, err = g.run(256, "merge-base", "--is-ancestor", previous, head)
	return err == nil
}

// AuthorHints reads only bounded trailer values and the local branch for a pinned range.
// These untrusted hints stay outside the provider request.
func AuthorHints(ctx context.Context, directory, base, head string) (branch string, trailers []string) {
	git, err := exec.LookPath("git")
	if err != nil {
		return "", nil
	}
	temp, err := os.MkdirTemp("", "diffuse-authors-")
	if err != nil {
		return "", nil
	}
	defer os.Remove(temp)
	g := gitReader{ctx: ctx, executable: git, directory: directory, home: temp}
	const format = "--format=%(trailers:key=Co-authored-by,key=Generated-by,key=AI-Lab,valueonly)"
	out, err := g.run(16<<10, "log", "--no-notes", "--no-show-signature", "--no-patch", "-64", format, "--end-of-options", base+".."+head, "--")
	if err != nil {
		return "", nil
	}
	if tip, err := g.revision("HEAD"); err == nil && tip == head {
		name, _ := g.run(1024, "symbolic-ref", "--quiet", "--short", "HEAD")
		branch = strings.TrimSpace(string(name))
	}
	return branch, strings.Split(string(out), "\n")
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
