package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/fdddf/pixa/internal/pixabay"
)

// Status is the outcome of one download.
type Status string

const (
	StatusOK      Status = "downloaded"
	StatusSkipped Status = "skipped" // already present per the manifest
	StatusFailed  Status = "failed"
	StatusDryRun  Status = "planned"
)

// Result reports what happened to one item.
type Result struct {
	Item    pixabay.Item
	Variant pixabay.Variant
	Path    string
	Bytes   int64
	Status  Status
	Err     error
}

// Progress is called as bytes arrive. done may exceed total when the server
// reports no Content-Length (total is then 0).
type Progress func(item pixabay.Item, done, total int64)

// Downloader writes media into a directory, recording each file in a manifest
// so repeat runs skip what is already there.
type Downloader struct {
	Dir         string
	Client      *http.Client
	Concurrency int
	Variant     string // variant name, or "best"/"worst"
	Overwrite   bool   // re-download even if the manifest has the file
	DryRun      bool
	Template    string // filename template; see FormatName
	Progress    Progress
	OnResult    func(Result)

	manifest *Manifest
	once     sync.Once
}

// New returns a Downloader writing into dir.
func New(dir string) *Downloader {
	return &Downloader{
		Dir:         dir,
		Client:      &http.Client{Timeout: 10 * time.Minute},
		Concurrency: 4,
		Variant:     "best",
	}
}

func (d *Downloader) init() {
	d.once.Do(func() {
		if d.Client == nil {
			d.Client = &http.Client{Timeout: 10 * time.Minute}
		}
		if d.Concurrency <= 0 {
			d.Concurrency = 4
		}
		if d.Variant == "" {
			d.Variant = "best"
		}
		d.manifest = LoadManifest(d.Dir)
	})
}

// Manifest exposes the directory's manifest, loading it on first use.
func (d *Downloader) Manifest() *Manifest {
	d.init()
	return d.manifest
}

// slugTags builds a short, filesystem-safe slug from an item's tags.
// Apostrophes are dropped rather than turned into separators, so "cat's eyes"
// becomes "cats-eyes" and not "cat-s-eyes".
func slugTags(tags []string, maxLen int) string {
	var parts []string
	total := 0
	for _, t := range tags {
		var word strings.Builder
		lastDash := true
		for _, r := range strings.ToLower(t) {
			switch {
			case unicode.IsLetter(r) || unicode.IsDigit(r):
				word.WriteRune(r)
				lastDash = false
			case r == '\'' || r == '\u2019':
				// elide
			case !lastDash:
				word.WriteByte('-')
				lastDash = true
			}
		}
		w := strings.Trim(word.String(), "-")
		if w == "" {
			continue
		}
		parts = append(parts, w)
		total += len(w) + 1
		if total >= maxLen {
			break
		}
	}
	s := strings.Join(parts, "-")
	if len(s) > maxLen {
		s = strings.Trim(s[:maxLen], "-")
	}
	if s == "" {
		s = "untitled"
	}
	return s
}

// extFor picks a file extension from the URL path, falling back per media kind.
func extFor(rawURL string, kind pixabay.Kind) string {
	if u, err := url.Parse(rawURL); err == nil {
		if e := strings.ToLower(path.Ext(u.Path)); len(e) >= 2 && len(e) <= 5 {
			return e
		}
	}
	if kind == pixabay.KindVideo {
		return ".mp4"
	}
	return ".jpg"
}

// DefaultTemplate names files so they sort by id and read at a glance.
const DefaultTemplate = "{id}-{tags}-{width}x{height}{ext}"

// FormatName renders a filename from a template. Supported placeholders:
// {id} {tags} {user} {kind} {type} {variant} {width} {height} {ext} {duration}.
func FormatName(tmpl string, it pixabay.Item, v pixabay.Variant) string {
	if tmpl == "" {
		tmpl = DefaultTemplate
	}
	w, h := v.Width, v.Height
	rep := strings.NewReplacer(
		"{id}", strconv.Itoa(it.ID),
		"{tags}", slugTags(it.Tags, 48),
		"{user}", slugTags([]string{it.User}, 24),
		"{kind}", string(it.Kind),
		"{type}", it.Type,
		"{variant}", v.Name,
		"{width}", strconv.Itoa(w),
		"{height}", strconv.Itoa(h),
		"{duration}", strconv.Itoa(it.Duration),
		"{ext}", extFor(v.URL, it.Kind),
	)
	name := rep.Replace(tmpl)
	// A zero-sized variant leaves "-0x0" in the name; drop it rather than
	// making every template author guard for it.
	name = strings.ReplaceAll(name, "-0x0", "")
	name = strings.ReplaceAll(name, "--", "-")
	return filepath.Base(strings.TrimSpace(name))
}

// Run downloads every item, at most Concurrency at a time. It returns results
// in input order. A per-item failure does not abort the run.
func (d *Downloader) Run(ctx context.Context, items []pixabay.Item) ([]Result, error) {
	d.init()
	if !d.DryRun {
		if err := os.MkdirAll(d.Dir, 0o755); err != nil {
			return nil, fmt.Errorf("creating %s: %w", d.Dir, err)
		}
	}

	results := make([]Result, len(items))
	sem := make(chan struct{}, d.Concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex // serialises OnResult callbacks

	for i, it := range items {
		wg.Add(1)
		go func(i int, it pixabay.Item) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = Result{Item: it, Status: StatusFailed, Err: ctx.Err()}
				return
			}
			defer func() { <-sem }()

			r := d.one(ctx, it)
			results[i] = r
			if d.OnResult != nil {
				mu.Lock()
				d.OnResult(r)
				mu.Unlock()
			}
		}(i, it)
	}
	wg.Wait()

	if !d.DryRun {
		if err := d.manifest.Save(); err != nil {
			return results, fmt.Errorf("writing manifest: %w", err)
		}
	}
	return results, ctx.Err()
}

func (d *Downloader) one(ctx context.Context, it pixabay.Item) Result {
	v, ok := it.Variant(d.Variant)
	if !ok {
		// Asking for "original" with a standard API key is the common case;
		// fall back rather than failing the whole run.
		if v, ok = it.Best(); !ok {
			return Result{Item: it, Status: StatusFailed, Err: fmt.Errorf("item %d has no downloadable file", it.ID)}
		}
	}
	name := FormatName(d.Template, it, v)
	dest := filepath.Join(d.Dir, name)

	if !d.Overwrite {
		if e, found := d.manifest.Lookup(it.ID, it.Kind, v.Name); found {
			return Result{Item: it, Variant: v, Path: filepath.Join(d.Dir, e.File), Bytes: e.Bytes, Status: StatusSkipped}
		}
	}
	if d.DryRun {
		return Result{Item: it, Variant: v, Path: dest, Bytes: v.Size, Status: StatusDryRun}
	}

	n, sum, err := d.fetch(ctx, it, v, dest)
	if err != nil {
		return Result{Item: it, Variant: v, Path: dest, Status: StatusFailed, Err: err}
	}
	d.manifest.Add(Entry{
		ID: it.ID, Kind: it.Kind, Variant: v.Name, File: name, URL: v.URL,
		PageURL: it.PageURL, User: it.User, UserURL: it.UserURL, Tags: it.Tags,
		Width: v.Width, Height: v.Height, Duration: it.Duration,
		Bytes: n, SHA256: sum, DownloadedAt: time.Now(),
	})
	return Result{Item: it, Variant: v, Path: dest, Bytes: n, Status: StatusOK}
}

// fetch streams one URL to dest via a temp file, so an interrupted download
// never leaves a truncated asset behind.
func (d *Downloader) fetch(ctx context.Context, it pixabay.Item, v pixabay.Variant, dest string) (int64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.URL, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", "pixa")

	resp, err := d.Client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, "", fmt.Errorf("GET %s: %s", v.URL, resp.Status)
	}

	tmp, err := os.CreateTemp(d.Dir, ".pixa-*.part")
	if err != nil {
		return 0, "", err
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpName) // no-op once renamed
	}()

	total := resp.ContentLength
	if total <= 0 {
		total = v.Size
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 128<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				return 0, "", werr
			}
			h.Write(buf[:n])
			done += int64(n)
			if d.Progress != nil {
				d.Progress(it, done, total)
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return 0, "", rerr
		}
	}
	if err := tmp.Close(); err != nil {
		return 0, "", err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return 0, "", err
	}
	return done, hex.EncodeToString(h.Sum(nil)), nil
}
