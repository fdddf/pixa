// Package config resolves the Pixabay API key and user defaults.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// EnvKey is the environment variable checked for an API key.
const EnvKey = "PIXABAY_API_KEY"

// Config is the on-disk user configuration.
type Config struct {
	APIKey     string `json:"api_key,omitempty"`
	OutputDir  string `json:"output_dir,omitempty"`
	Variant    string `json:"variant,omitempty"`
	Preview    string `json:"preview,omitempty"`
	SafeSearch *bool  `json:"safesearch,omitempty"`
	Lang       string `json:"lang,omitempty"`
}

// Dir is <user config dir>/pixa, overridable with PIXA_CONFIG_DIR.
func Dir() string {
	if d := os.Getenv("PIXA_CONFIG_DIR"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".config", "pixa")
	}
	return filepath.Join(base, "pixa")
}

// Path is the config file location.
func Path() string { return filepath.Join(Dir(), "config.json") }

// Load reads the config file. A missing file is not an error.
func Load() (*Config, error) {
	raw, err := os.ReadFile(Path())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &Config{}, nil
		}
		return &Config{}, err
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return &Config{}, fmt.Errorf("parsing %s: %w", Path(), err)
	}
	return &c, nil
}

// Save writes the config file with owner-only permissions, since it holds a
// credential.
func (c *Config) Save() error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(Path(), append(raw, '\n'), 0o600)
}

// ResolveKey picks the API key from, in order: an explicit flag, $PIXABAY_API_KEY,
// then the config file. The second return value names the source, for `pixa config show`.
func (c *Config) ResolveKey(flagKey string) (key, source string) {
	if k := strings.TrimSpace(flagKey); k != "" {
		return k, "--key flag"
	}
	if k := strings.TrimSpace(os.Getenv(EnvKey)); k != "" {
		return k, "$" + EnvKey
	}
	if k := strings.TrimSpace(c.APIKey); k != "" {
		return k, Path()
	}
	return "", ""
}

// Mask renders a key for display without exposing it in full.
func Mask(key string) string {
	if key == "" {
		return "(unset)"
	}
	if len(key) <= 8 {
		return strings.Repeat("*", len(key))
	}
	return key[:4] + strings.Repeat("*", len(key)-8) + key[len(key)-4:]
}
