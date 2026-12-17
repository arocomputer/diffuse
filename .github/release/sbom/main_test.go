package main

import "testing"

func TestDependenciesListThirdPartyModulesOnly(t *testing.T) {
	components, err := dependencies("../../..")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, c := range components {
		names[c.Name] = true
		if c.Version == "" || c.PURL == "" {
			t.Errorf("incomplete component %+v", c)
		}
	}
	// The CLI links no database driver: PostgreSQL belongs to the future server.
	if !names["@arocomputer/ai"] || !names["github.com/BurntSushi/toml"] || names["github.com/jackc/pgx/v5"] || names["github.com/arocomputer/diffuse"] {
		t.Fatalf("unexpected component set: %v", names)
	}
}
