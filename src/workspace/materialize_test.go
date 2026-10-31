package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMaterializationDetectsTamperingAndCleansUp(t *testing.T) {
	for _, change := range []string{"content", "missing", "extra", "symlink", "mode", "directory"} {
		t.Run(change, func(t *testing.T) {
			snapshot := Snapshot{Files: map[string]File{"dir/a": {Mode: "100755", Content: []byte("captured")}}}
			m, err := Materialize(t.TempDir(), snapshot)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := m.Close(); err != nil {
					t.Error(err)
				}
			})
			name := filepath.Join(m.Directory(), "head/dir/a")
			var changeErr error
			switch change {
			case "content":
				if err := os.Chmod(name, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte("modified"), 0600); err != nil {
					t.Fatal(err)
				}
				changeErr = os.Chmod(name, 0400)
			case "missing":
				changeErr = os.Remove(name)
			case "extra":
				changeErr = os.WriteFile(filepath.Join(m.Directory(), "head/extra"), nil, 0400)
			case "directory":
				changeErr = os.Mkdir(filepath.Join(m.Directory(), "extra"), 0700)
			case "mode":
				changeErr = os.Chmod(name, 0500)
			case "symlink":
				if err := os.Remove(name); err != nil {
					t.Fatal(err)
				}
				changeErr = os.Symlink("absent", name)
			}
			if changeErr != nil {
				t.Fatal(changeErr)
			}
			if err := m.Verify(snapshot); err == nil {
				t.Fatal("accepted modified artifact")
			}
			root := m.Directory()
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(root); !os.IsNotExist(err) {
				t.Fatal("artifact not removed", err)
			}
		})
	}
}

func TestMaterializationRejectsTraversal(t *testing.T) {
	parent := t.TempDir()
	for _, name := range []string{"../escape", ".git/config", "/absolute"} {
		if m, err := Materialize(parent, Snapshot{Files: map[string]File{name: {Mode: "100644"}}}); err == nil {
			m.Close()
			t.Fatal("accepted unsafe path")
		}
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatal("failed preparation left an artifact", err)
	}
}
