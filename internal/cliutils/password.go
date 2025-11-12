package cliutils

import (
	"fmt"
	"os"
	"strings"
)

// ResolvePassword determines the password to use based on explicit flags, password files, or env vars.
func ResolvePassword(password, passwordFile string, allowEmpty bool) (string, error) {
	if passwordFile != "" {
		data, err := os.ReadFile(passwordFile)
		if err != nil {
			return "", fmt.Errorf("failed to read password file: %w", err)
		}
		password = string(data)
	}

	if password == "" {
		if env := os.Getenv("KEYSTORE_PASSWORD"); env != "" {
			password = env
		}
	}

	trimmed := strings.TrimSpace(password)
	if trimmed == "" && !allowEmpty {
		return "", fmt.Errorf("password not provided; use --password, --password-file, or KEYSTORE_PASSWORD env var")
	}

	return trimmed, nil
}
