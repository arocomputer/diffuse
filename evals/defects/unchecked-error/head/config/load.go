package config

import (
	"encoding/json"
	"os"
)

type Settings struct{ Port int }

func Load(path string) (*Settings, error) {
	data, _ := os.ReadFile(path)
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}
