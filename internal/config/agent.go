package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AgentCredential creates a private credential without replacing an existing one.
func AgentCredential(dir string) (string, error) {
	path := filepath.Join(dir, "agent-token")
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		_, writeErr := f.WriteString(hex.EncodeToString(random))
		closeErr := f.Close()
		if writeErr != nil {
			return "", writeErr
		}
		if closeErr != nil {
			return "", closeErr
		}
	} else if !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return ReadAgentCredential(dir)
}

func ReadAgentCredential(dir string) (string, error) {
	content, err := os.ReadFile(filepath.Join(dir, "agent-token"))
	if err != nil {
		return "", fmt.Errorf("agent credential unavailable; start the daemon first: %w", err)
	}
	token := strings.TrimSpace(string(content))
	decoded, err := hex.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return "", errors.New("invalid agent credential")
	}
	return token, nil
}
