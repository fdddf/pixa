package pixabay

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheRoundTrip(t *testing.T) {
	c := NewCache(t.TempDir(), CacheTTL)
	key := "https://pixabay.com/api/?q=cat"

	if _, ok := c.Get(key); ok {
		t.Fatal("empty cache returned a hit")
	}
	if err := c.Put(key, []byte(`{"total":1}`)); err != nil {
		t.Fatal(err)
	}
	got, ok := c.Get(key)
	if !ok || string(got) != `{"total":1}` {
		t.Fatalf("Get = %q, %v", got, ok)
	}
}

func TestCacheExpires(t *testing.T) {
	c := NewCache(t.TempDir(), time.Nanosecond)
	key := "k"
	if err := c.Put(key, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, ok := c.Get(key); ok {
		t.Error("expired entry was served")
	}
}

// The API terms require caching responses for 24 hours rather than repeating
// identical requests, so a second identical search must not hit the network.
func TestSearchServesRepeatFromCache(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(imageJSON))
	}))
	t.Cleanup(srv.Close)

	c := New("test-key", WithCache(NewCache(t.TempDir(), CacheTTL)), WithHTTPClient(srv.Client()))
	c.imageURL = srv.URL + "/api/"

	q := Query{Kind: KindImage, Q: "cat"}
	first, err := c.Search(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if first.Cached {
		t.Error("first search should not be marked cached")
	}
	second, err := c.Search(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Cached {
		t.Error("second identical search should come from the cache")
	}
	if calls.Load() != 1 {
		t.Errorf("made %d requests, want 1", calls.Load())
	}
	if len(second.Items) != len(first.Items) {
		t.Errorf("cached result has %d items, want %d", len(second.Items), len(first.Items))
	}

	// A different query must still go out.
	if _, err := c.Search(t.Context(), Query{Kind: KindImage, Q: "dog"}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("made %d requests after a new query, want 2", calls.Load())
	}
}

func TestCachePurge(t *testing.T) {
	dir := t.TempDir()
	c := NewCache(dir, CacheTTL)
	for _, k := range []string{"a", "b", "c"} {
		if err := c.Put(k, []byte(`{"x":1}`)); err != nil {
			t.Fatal(err)
		}
	}
	n, bytes, err := c.Purge()
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 || bytes == 0 {
		t.Errorf("Purge() = %d files, %d bytes", n, bytes)
	}
	if _, ok := c.Get("a"); ok {
		t.Error("entry survived Purge")
	}
}
