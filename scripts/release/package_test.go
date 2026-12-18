package release

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestArchive verifies the actual release archive when DIFFUSE_PACKAGE_DIR is set;
// otherwise it exercises the same packager with a native build, entirely offline.
func TestArchive(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	version := os.Getenv("VERSION")
	if version == "" {
		version = "v0.0.0"
	}
	native := runtime.GOOS + "_" + runtime.GOARCH
	platform := os.Getenv("DIFFUSE_PACKAGE_PLATFORM")
	if platform == "" {
		platform = native
	}
	stem := "diffuse_" + version + "_" + platform
	out := os.Getenv("DIFFUSE_PACKAGE_DIR")
	if out == "" {
		out = t.TempDir()
		// Reusing an output directory must never ship a leftover file.
		if err := os.Mkdir(filepath.Join(out, stem), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, stem, "stale.txt"), []byte("old build"), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(filepath.Join(root, "scripts/release/package.sh"), out)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "VERSION="+version, "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("package: %v\n%s", err, output)
		}
	} else if !filepath.IsAbs(out) {
		out = filepath.Join(root, out)
	}
	file, err := os.Open(filepath.Join(out, stem+".tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	archive := tar.NewReader(gz)
	want := map[string]bool{"diffuse": true, "LICENSE": true, "NOTICE": true, "TRADEMARKS.md": true}
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == stem+"/" && header.Typeflag == tar.TypeDir {
			continue
		}
		name, ok := strings.CutPrefix(header.Name, stem+"/")
		if !ok || !want[name] || header.Typeflag != tar.TypeReg {
			t.Fatalf("unexpected archive member: %s", header.Name)
		}
		delete(want, name)
		data, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		if name != "diffuse" {
			expected, err := os.ReadFile(filepath.Join(root, name))
			if err != nil || string(data) != string(expected) {
				t.Fatalf("%s does not match the source notice: %v", name, err)
			}
			continue
		}
		if header.Mode&0111 == 0 {
			t.Fatal("packaged binary is not executable")
		}
		if platform == native {
			binary := filepath.Join(t.TempDir(), "diffuse")
			if err := os.WriteFile(binary, data, 0755); err != nil {
				t.Fatal(err)
			}
			output, err := exec.Command(binary, "version").CombinedOutput()
			if err != nil || strings.TrimSpace(string(output)) != "diffuse "+version {
				t.Fatalf("version: %v, %s", err, output)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("archive is missing: %v", want)
	}
}
