package workspace

import (
	"fmt"
	"strings"
)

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
