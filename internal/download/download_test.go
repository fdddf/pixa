package download

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fdddf/pixa/internal/pixabay"
)

func testItem(id int, url string) pixabay.Item {
	return pixabay.Item{
		Kind: pixabay.KindImage, ID: id,
		PageURL: "https://pixabay.com/photos/cat-1/",
		Tags:    []string{"cat", "animal"},
		User:    "somebody", UserURL: "https://pixabay.com/users/1/",
		Variants: []pixabay.Variant{
			{Name: "large", URL: url, Width: 1280, Height: 853},
			{Name: "preview", URL: url + "?p=1", Width: 150, Height: 100},
		},
	}
}

// fileServer serves a fixed body and counts requests.
func fileServer(t *testing.T, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestFormatName(t *testing.T) {
	it := testItem(1045782, "https://cdn.pixabay.com/photo/cat_1280.jpg")
	v := it.Variants[0]

	tests := []struct {
		tmpl string
		want string
	}{
		{"", "1045782-cat-animal-1280x853.jpg"},
		{"{id}{ext}", "1045782.jpg"},
		{"{kind}-{id}-{variant}{ext}", "image-1045782-large.jpg"},
		{"{user}-{id}{ext}", "somebody-1045782.jpg"},
	}
	for _, tc := range tests {
		if got := FormatName(tc.tmpl, it, v); got != tc.want {
			t.Errorf("FormatName(%q) = %q, want %q", tc.tmpl, got, tc.want)
		}
	}

	// A variant with no reported dimensions must not leave "-0x0" behind.
	noDims := pixabay.Variant{Name: "large", URL: "https://x/y_1280.jpg"}
	if got := FormatName("", it, noDims); strings.Contains(got, "0x0") {
		t.Errorf("FormatName left placeholder dimensions: %q", got)
	}

	// A template must never be able to escape the output directory.
	esc := FormatName("../../{id}{ext}", it, v)
	if strings.Contains(esc, "..") || strings.ContainsRune(esc, filepath.Separator) {
		t.Errorf("template escaped the directory: %q", esc)
	}
}

func TestRunDownloadsAndRecordsManifest(t *testing.T) {
	srv, hits := fileServer(t, "PNGDATA-abc")
	dir := t.TempDir()

	d := New(dir)
	d.Client = srv.Client()
	items := []pixabay.Item{testItem(1, srv.URL+"/a_1280.jpg"), testItem(2, srv.URL+"/b_1280.jpg")}

	results, err := d.Run(t.Context(), items)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results", len(results))
	}
	for _, r := range results {
		if r.Status != StatusOK {
			t.Fatalf("item %d: %s %v", r.Item.ID, r.Status, r.Err)
		}
		if r.Bytes != int64(len("PNGDATA-abc")) {
			t.Errorf("item %d wrote %d bytes", r.Item.ID, r.Bytes)
		}
		if _, err := os.Stat(r.Path); err != nil {
			t.Errorf("item %d: %v", r.Item.ID, err)
		}
	}
	if hits.Load() != 2 {
		t.Errorf("made %d requests, want 2", hits.Load())
	}

	// The manifest must survive as the record of what is on disk.
	m := LoadManifest(dir)
	if m.Len() != 2 {
		t.Fatalf("manifest has %d entries, want 2", m.Len())
	}
	e, ok := m.Lookup(1, pixabay.KindImage, "large")
	if !ok {
		t.Fatal("item 1 missing from the manifest")
	}
	if e.User != "somebody" || e.PageURL == "" || len(e.Tags) != 2 {
		t.Errorf("attribution not recorded: %+v", e)
	}
	if e.SHA256 == "" {
		t.Error("checksum not recorded")
	}

	// No stray temp files.
	entries, _ := os.ReadDir(dir)
	for _, de := range entries {
		if strings.HasSuffix(de.Name(), ".part") {
			t.Errorf("left a temp file behind: %s", de.Name())
		}
	}
}

func TestRunSkipsAlreadyDownloaded(t *testing.T) {
	srv, hits := fileServer(t, "DATA")
	dir := t.TempDir()
	items := []pixabay.Item{testItem(1, srv.URL+"/a_1280.jpg")}

	first := New(dir)
	first.Client = srv.Client()
	if _, err := first.Run(t.Context(), items); err != nil {
		t.Fatal(err)
	}

	second := New(dir)
	second.Client = srv.Client()
	results, err := second.Run(t.Context(), items)
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Status != StatusSkipped {
		t.Errorf("status = %s, want %s", results[0].Status, StatusSkipped)
	}
	if hits.Load() != 1 {
		t.Errorf("made %d requests, want 1 — the second run should not refetch", hits.Load())
	}

	// --overwrite must go back to the network.
	third := New(dir)
	third.Client = srv.Client()
	third.Overwrite = true
	if _, err := third.Run(t.Context(), items); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Errorf("made %d requests with --overwrite, want 2", hits.Load())
	}
}

// A file deleted behind pixa's back should be fetched again even though the
// manifest still lists it.
func TestRunRefetchesWhenFileIsMissing(t *testing.T) {
	srv, hits := fileServer(t, "DATA")
	dir := t.TempDir()
	items := []pixabay.Item{testItem(1, srv.URL+"/a_1280.jpg")}

	d := New(dir)
	d.Client = srv.Client()
	res, err := d.Run(t.Context(), items)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(res[0].Path); err != nil {
		t.Fatal(err)
	}

	again := New(dir)
	again.Client = srv.Client()
	res2, err := again.Run(t.Context(), items)
	if err != nil {
		t.Fatal(err)
	}
	if res2[0].Status != StatusOK {
		t.Errorf("status = %s, want a re-download", res2[0].Status)
	}
	if hits.Load() != 2 {
		t.Errorf("made %d requests, want 2", hits.Load())
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	srv, hits := fileServer(t, "DATA")
	dir := filepath.Join(t.TempDir(), "not-created")

	d := New(dir)
	d.Client = srv.Client()
	d.DryRun = true
	results, err := d.Run(t.Context(), []pixabay.Item{testItem(1, srv.URL+"/a_1280.jpg")})
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Status != StatusDryRun {
		t.Errorf("status = %s", results[0].Status)
	}
	if hits.Load() != 0 {
		t.Errorf("dry run made %d requests", hits.Load())
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("dry run created the output directory")
	}
}

func TestVariantSelection(t *testing.T) {
	srv, _ := fileServer(t, "DATA")
	dir := t.TempDir()

	d := New(dir)
	d.Client = srv.Client()
	d.Variant = "preview"
	results, err := d.Run(t.Context(), []pixabay.Item{testItem(1, srv.URL+"/a_1280.jpg")})
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Variant.Name != "preview" {
		t.Errorf("variant = %s, want preview", results[0].Variant.Name)
	}

	// Asking for a variant the key has no access to must fall back to the
	// best available rather than failing the run.
	d2 := New(t.TempDir())
	d2.Client = srv.Client()
	d2.Variant = "original"
	res2, err := d2.Run(t.Context(), []pixabay.Item{testItem(1, srv.URL+"/a_1280.jpg")})
	if err != nil {
		t.Fatal(err)
	}
	if res2[0].Status != StatusOK || res2[0].Variant.Name != "large" {
		t.Errorf("fallback failed: %s %s", res2[0].Status, res2[0].Variant.Name)
	}
}

func TestFailureIsPerItem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "missing") {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("DATA"))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()

	d := New(dir)
	d.Client = srv.Client()
	results, err := d.Run(t.Context(), []pixabay.Item{
		testItem(1, srv.URL+"/missing_1280.jpg"),
		testItem(2, srv.URL+"/ok_1280.jpg"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Status != StatusFailed || results[0].Err == nil {
		t.Errorf("expected item 1 to fail, got %+v", results[0])
	}
	if results[1].Status != StatusOK {
		t.Errorf("a sibling failure took down item 2: %+v", results[1])
	}
	// The failure must not leave a zero-byte file where an asset should be.
	if _, err := os.Stat(results[0].Path); err == nil {
		t.Error("failed download left a file behind")
	}
	if m := LoadManifest(dir); m.Len() != 1 {
		t.Errorf("manifest recorded %d entries, want only the successful one", m.Len())
	}
}

func TestSlugTags(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"cat", "cat"},
		{"cat's eyes", "cats-eyes"},
		{"Hello World", "hello-world"},
		{"", "untitled"},
	} {
		if got := slugTags([]string{tc.in}, 48); got != tc.want {
			t.Errorf("slugTags(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
