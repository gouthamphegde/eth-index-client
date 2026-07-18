package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// DefaultEnvFile is the local env file loaded by the indexer at startup.
const DefaultEnvFile = ".env"

// EnvFileEnv points the indexer at an explicit env file path. When set, this
// file is loaded instead of DefaultEnvFile.
const EnvFileEnv = "ETH_INDEX_ENV_FILE"

// LoadStartupEnv loads the env file the binary should use for this process.
// ETH_INDEX_ENV_FILE is useful on servers; otherwise local development gets a
// best-effort .env load from the working directory.
func LoadStartupEnv() error {
	path := strings.TrimSpace(os.Getenv(EnvFileEnv))
	if path != "" {
		return LoadEnvFile(path)
	}
	return LoadEnvFileIfExists(DefaultEnvFile)
}

// LoadEnvFileIfExists loads environment variables from path when the file is
// present. Missing files are ignored so production can rely on its process
// manager, while local development can use .env without shell exports.
func LoadEnvFileIfExists(path string) error {
	if err := LoadEnvFile(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return nil
}

// LoadEnvFile loads KEY=value pairs from path into the process environment.
// Existing environment variables are left unchanged, so shell, CI, and systemd
// configuration always take precedence over file defaults.
func LoadEnvFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("config: open env file %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))

		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("config: %s:%d: expected KEY=value", path, lineNo)
		}

		key = strings.TrimSpace(key)
		if !validEnvKey(key) {
			return fmt.Errorf("config: %s:%d: invalid env key %q", path, lineNo, key)
		}

		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, unquoteEnvValue(strings.TrimSpace(value))); err != nil {
			return fmt.Errorf("config: %s:%d: set %s: %w", path, lineNo, key, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("config: read env file %s: %w", path, err)
	}
	return nil
}

func validEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
		if r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

func unquoteEnvValue(value string) string {
	if len(value) < 2 {
		return value
	}

	first := value[0]
	last := value[len(value)-1]
	if first == last && (first == '\'' || first == '"') {
		return value[1 : len(value)-1]
	}
	return value
}
