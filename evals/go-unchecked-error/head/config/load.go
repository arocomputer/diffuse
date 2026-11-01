package config

import (
	"encoding/json"
	"os"
)

type Settings struct{ Port int }

func Load(path string) (*Settings, error) {
	data, _ := os.ReadFile(path)
	var s Settings
	json.Unmarshal(data, &s)
	return &s, nil
}
