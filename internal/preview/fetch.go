package preview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Fetcher downloads and decodes thumbnails, caching the bytes on disk and the
// decoded images in memory so scrolling a result list stays instant.
type Fetcher struct {
	Dir    string // disk cache directory; empty disables it
	Client *http.Client

	mu     sync.Mutex
	memo   map[string]image.Image
	failed map[string]error
}

// NewFetcher returns a Fetcher caching into dir.
func NewFetcher(dir string) *Fetcher {
	return &Fetcher{
		Dir:    dir,
		Client: &http.Client{Timeout: 20 * time.Second},
		memo:   map[string]image.Image{},
		failed: map[string]error{},
	}
}

// Cached returns an already-decoded image without touching the network.
func (f *Fetcher) Cached(url string) (image.Image, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	img, ok := f.memo[url]
	return img, ok
}

// Failed reports a previously recorded fetch error, so callers can show it
// instead of retrying in a redraw loop.
func (f *Fetcher) Failed(url string) (error, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	err, ok := f.failed[url]
	return err, ok
}

func (f *Fetcher) diskPath(url string) string {
	if f.Dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(url))
	h := hex.EncodeToString(sum[:])
	return filepath.Join(f.Dir, "thumbs", h[:2], h)
}

// Get returns the decoded thumbnail for url, fetching it if necessary.
func (f *Fetcher) Get(ctx context.Context, url string) (image.Image, error) {
	if url == "" {
		return nil, fmt.Errorf("no thumbnail available")
	}
	if img, ok := f.Cached(url); ok {
		return img, nil
	}
	if err, ok := f.Failed(url); ok {
		return nil, err
	}

	img, err := f.load(ctx, url)
	f.mu.Lock()
	if err != nil {
		f.failed[url] = err
	} else {
		f.memo[url] = img
	}
	f.mu.Unlock()
	return img, err
}

func (f *Fetcher) load(ctx context.Context, url string) (image.Image, error) {
	if p := f.diskPath(url); p != "" {
		if file, err := os.Open(p); err == nil {
			defer file.Close()
			if img, err := Decode(file); err == nil {
				return img, nil
			}
			// A corrupt cache entry should be replaced, not returned.
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pixa")
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("thumbnail %s: %s", url, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}

	if p := f.diskPath(url); p != "" {
		if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
			_ = os.WriteFile(p, raw, 0o644)
		}
	}
	return Decode(bytes.NewReader(raw))
}
