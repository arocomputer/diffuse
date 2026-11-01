package manage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathsShowsWhereThingsLiveAndHowBig(t *testing.T) {
	directory := seed(t)
	os.RemoveAll(filepath.Join(directory, "reviews"))
	code, out, _ := invoke(t, "paths")
	for _, want := range []string{directory, "agents", "3 MB", "not created yet", "config.toml"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("paths lacks %q (exit %d): %s", want, code, out)
		}
	}
	if code, _, _ := invoke(t, "paths", "extra"); code != 2 {
		t.Fatalf("paths takes no arguments, exit %d", code)
	}
}
