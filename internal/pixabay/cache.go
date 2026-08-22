package pixabay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// CacheTTL is fixed at 24 hours: the Pixabay API terms require that responses
// be cached for 24 hours rather than re-requested.
const CacheTTL = 24 * time.Hour

type cacheEntry struct {
	FetchedAt time.Time       `json:"fetched_at"`
	URL       string          `json:"url"`
	Body      json.RawMessage `json:"body"`
}

// Cache is a small on-disk store of API responses keyed by request URL.
type Cache struct {
	dir string
	ttl time.Duration
}

// NewCache returns a cache rooted at dir. A blank dir disables caching, which
// should only be done for tests.
func NewCache(dir string, ttl time.Duration) *Cache {
	if ttl <= 0 {
		ttl = CacheTTL
	}
	return &Cache{dir: dir, ttl: ttl}
}

// DefaultCacheDir is <user cache dir>/pixa.
func DefaultCacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "pixa")
	}
	return filepath.Join(base, "pixa")
}

func (c *Cache) path(key string) string {
	sum := sha256.Sum256([]byte(key))
	h := hex.EncodeToString(sum[:])
	return filepath.Join(c.dir, "api", h[:2], h+".json")
}

// Get returns a cached body if one exists and is younger than the TTL.
func (c *Cache) Get(key string) ([]byte, bool) {
	if c == nil || c.dir == "" {
		return nil, false
	}
	raw, err := os.ReadFile(c.path(key))
	if err != nil {
		return nil, false
	}
	var e cacheEntry
	if json.Unmarshal(raw, &e) != nil {
		return nil, false
	}
	if time.Since(e.FetchedAt) > c.ttl {
		return nil, false
	}
	return e.Body, true
}

// Put stores a response body. Cache write failures are not fatal to a search,
// so the error is returned but callers may ignore it.
func (c *Cache) Put(key string, body []byte) error {
	if c == nil || c.dir == "" {
		return nil
	}
	p := c.path(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	e := cacheEntry{FetchedAt: time.Now(), URL: key, Body: body}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Purge deletes every cached response and thumbnail, returning the count and
// the bytes reclaimed.
func (c *Cache) Purge() (files int, bytes int64, err error) {
	if c == nil || c.dir == "" {
		return 0, 0, nil
	}
	err = filepath.WalkDir(c.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			bytes += info.Size()
		}
		if os.Remove(p) == nil {
			files++
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return files, bytes, err
}
