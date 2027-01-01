package config

import (
	"os"
	"path/filepath"
)

const Address = "127.0.0.1:7890"

func DataDir() (string, error) {
	if override := os.Getenv("DEMI_HOME"); override != "" {
		return filepath.Abs(override)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".demiurge"), nil
}
