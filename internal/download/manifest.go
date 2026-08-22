// Package download fetches media files, skipping anything already on disk.
package download

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/fdddf/pixa/internal/pixabay"
)

// ManifestName is the per-directory record of what pixa has downloaded.
const ManifestName = ".pixa-manifest.json"

// Entry records one downloaded file, and doubles as the attribution record.
type Entry struct {
	ID           int          `json:"id"`
	Kind         pixabay.Kind `json:"kind"`
	Variant      string       `json:"variant"`
	File         string       `json:"file"` // relative to the manifest directory
	URL          string       `json:"url"`
	PageURL      string       `json:"page_url"`
	User         string       `json:"user"`
	UserURL      string       `json:"user_url,omitempty"`
	Tags         []string     `json:"tags,omitempty"`
	Width        int          `json:"width,omitempty"`
	Height       int          `json:"height,omitempty"`
	Duration     int          `json:"duration,omitempty"`
	Bytes        int64        `json:"bytes"`
	SHA256       string       `json:"sha256,omitempty"`
	DownloadedAt time.Time    `json:"downloaded_at"`
}

func entryKey(id int, kind pixabay.Kind, variant string) string {
	return string(kind) + "/" + variant + "/" + strconv.Itoa(id)
}

// Manifest is the set of files already downloaded into one directory. It is
// safe for concurrent use.
type Manifest struct {
	mu      sync.Mutex
	dir     string
	entries map[string]Entry
	dirty   bool
}

type manifestFile struct {
	Version int       `json:"version"`
	Updated time.Time `json:"updated"`
	Entries []Entry   `json:"entries"`
}

// LoadManifest reads dir's manifest, returning an empty one if absent or
// unreadable — a corrupt manifest should cost re-downloads, not a crash.
func LoadManifest(dir string) *Manifest {
	m := &Manifest{dir: dir, entries: map[string]Entry{}}
	raw, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		return m
	}
	var mf manifestFile
	if json.Unmarshal(raw, &mf) != nil {
		return m
	}
	for _, e := range mf.Entries {
		m.entries[entryKey(e.ID, e.Kind, e.Variant)] = e
	}
	return m
}

// Lookup returns the recorded entry for an id/kind/variant, if the file it
// names still exists at the recorded size.
func (m *Manifest) Lookup(id int, kind pixabay.Kind, variant string) (Entry, bool) {
	m.mu.Lock()
	e, ok := m.entries[entryKey(id, kind, variant)]
	m.mu.Unlock()
	if !ok {
		return Entry{}, false
	}
	info, err := os.Stat(filepath.Join(m.dir, e.File))
	if err != nil || (e.Bytes > 0 && info.Size() != e.Bytes) {
		return Entry{}, false
	}
	return e, true
}

// Add records a completed download.
func (m *Manifest) Add(e Entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[entryKey(e.ID, e.Kind, e.Variant)] = e
	m.dirty = true
}

// Entries returns every record, sorted by id then variant.
func (m *Manifest) Entries() []Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Entry, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Variant < out[j].Variant
	})
	return out
}

// Len is the number of recorded files.
func (m *Manifest) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

// Save writes the manifest back, doing nothing if no entry was added.
func (m *Manifest) Save() error {
	m.mu.Lock()
	dirty := m.dirty
	m.mu.Unlock()
	if !dirty {
		return nil
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(manifestFile{Version: 1, Updated: time.Now(), Entries: m.Entries()}, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(m.dir, ManifestName)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	m.mu.Lock()
	m.dirty = false
	m.mu.Unlock()
	return nil
}

// ManifestExists reports whether dir has a manifest.
func ManifestExists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ManifestName))
	return err == nil
}
