package main

import (
	"strings"
	"testing"
	"uuid"
)

func TestCycloneDXAttestation(t *testing.T) {
	doc := document("v0.1.0", nil)
	serial, _ := doc["serialNumber"].(string)
	spec, _ := doc["specVersion"].(string)
	id, ok := strings.CutPrefix(serial, "urn:uuid:")
	if _, err := uuid.Parse(id); !ok || err != nil || doc["bomFormat"] != "CycloneDX" || spec == "" {
		t.Fatalf("missing CycloneDX attestation fields: %v", doc)
	}
}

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
	if !names["aro.computer/ai"] || !names["github.com/BurntSushi/toml"] || names["github.com/arocomputer/diffuse"] {
		t.Fatalf("unexpected component set: %v", names)
	}
}
