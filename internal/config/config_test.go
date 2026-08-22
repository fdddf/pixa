package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveKeyPrecedence(t *testing.T) {
	t.Setenv(EnvKey, "from-env")
	c := &Config{APIKey: "from-file"}

	key, src := c.ResolveKey("from-flag")
	if key != "from-flag" || src != "--key flag" {
		t.Errorf("flag should win: %q from %q", key, src)
	}

	key, src = c.ResolveKey("")
	if key != "from-env" || src != "$"+EnvKey {
		t.Errorf("env should beat the file: %q from %q", key, src)
	}

	t.Setenv(EnvKey, "")
	key, _ = c.ResolveKey("")
	if key != "from-file" {
		t.Errorf("file key not used: %q", key)
	}

	empty := &Config{}
	if key, src := empty.ResolveKey(""); key != "" || src != "" {
		t.Errorf("expected no key, got %q from %q", key, src)
	}
}

func TestResolveKeyTrimsWhitespace(t *testing.T) {
	t.Setenv(EnvKey, "  spaced-key\n")
	if key, _ := (&Config{}).ResolveKey(""); key != "spaced-key" {
		t.Errorf("key = %q, want it trimmed", key)
	}
}

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PIXA_CONFIG_DIR", dir)

	on := true
	c := &Config{APIKey: "abc123", OutputDir: "~/assets", Variant: "large", SafeSearch: &on}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	// The file holds a credential and must not be world-readable. Windows
	// does not implement Unix permission bits, so it always reports 0666.
	info, err := os.Stat(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("config mode = %o, want 600", perm)
		}
	}

	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.APIKey != "abc123" || got.OutputDir != "~/assets" || got.Variant != "large" {
		t.Errorf("round trip lost data: %+v", got)
	}
	if got.SafeSearch == nil || !*got.SafeSearch {
		t.Errorf("SafeSearch = %v", got.SafeSearch)
	}
}

func TestLoadMissingFileIsNotAnError(t *testing.T) {
	t.Setenv("PIXA_CONFIG_DIR", filepath.Join(t.TempDir(), "nothing-here"))
	c, err := Load()
	if err != nil {
		t.Fatalf("Load() on a missing file returned %v", err)
	}
	if c.APIKey != "" {
		t.Errorf("unexpected key %q", c.APIKey)
	}
}

func TestLoadCorruptFileReportsThePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PIXA_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	if err == nil {
		t.Fatal("expected an error for a corrupt config")
	}
	if got := err.Error(); !strings.Contains(got, dir) {
		t.Errorf("error does not name the offending file: %v", err)
	}
}

// fakeKey has the shape of a Pixabay key without being one.
const fakeKey = "01234567-89abcdef0123456789abcdef0"

func TestMask(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "(unset)"},
		{"short", "*****"},
		{fakeKey, "0123" + strings.Repeat("*", 26) + "def0"},
	} {
		if got := Mask(tc.in); got != tc.want {
			t.Errorf("Mask(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := Mask(fakeKey); strings.Contains(got, "89abcdef") {
		t.Errorf("Mask leaked the middle of the key: %q", got)
	}
}
