package service

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestServiceDefinitionPreservesPathsWithoutShellExpansion(t *testing.T) {
	s := service{base: "/home/O'Neil/100% & more", marker: "# Managed"}
	exe := "/home/100% tools/diffuse"
	t.Setenv("GH_TOKEN", "ephemeral-token")
	data, err := s.definition(exe, "/bin:/tools")
	if err != nil || !strings.Contains(data, `ExecStart="/home/100%% tools/diffuse" start --foreground`) || strings.Contains(data, "ephemeral-token") {
		t.Fatalf("unit: %v", err)
	}
	if _, err := s.definition(exe+"\n[Service]", "/bin"); err == nil {
		t.Fatal("accepted multiline command")
	}
	s.mac = true
	s.marker = xml.Header + "<!-- Managed -->"
	data, err = s.definition(exe, "/bin:/tools")
	var config struct {
		Args []string `xml:"dict>array>string"`
		Env  []string `xml:"dict>dict>string"`
	}
	if err != nil || xml.Unmarshal([]byte(data), &config) != nil || !slices.Equal(config.Args, []string{exe, "start", "--foreground"}) || !slices.Equal(config.Env, []string{"/bin:/tools", s.base}) {
		t.Fatalf("plist: %v, %v", config, err)
	}
}

func TestRefusesForeignService(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(user, "config"))
	s, err := locate(filepath.Join(user, "first"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"unrelated", s.marker + "\n"} {
		if err := os.WriteFile(s.path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Stop(filepath.Join(user, "second")); err == nil {
			t.Fatal("modified a foreign service")
		}
		if got, err := os.ReadFile(s.path); err != nil || string(got) != body {
			t.Fatal("foreign service changed")
		}
	}
}
