package pixabay

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const imageJSON = `{
  "total": 30393, "totalHits": 500,
  "hits": [{
    "id": 1045782,
    "pageURL": "https://pixabay.com/photos/cat-1045782/",
    "type": "photo",
    "tags": "cat, animal, cat, pet",
    "previewURL": "https://cdn.pixabay.com/photo/cat-1045782_150.jpg",
    "previewWidth": 150, "previewHeight": 102,
    "webformatURL": "https://pixabay.com/get/abc_640.jpg",
    "webformatWidth": 640, "webformatHeight": 437,
    "largeImageURL": "https://pixabay.com/get/def_1280.jpg",
    "imageWidth": 2064, "imageHeight": 1410, "imageSize": 1268850,
    "views": 1000538, "downloads": 663704, "likes": 2201, "comments": 349,
    "user_id": 127419, "user": "cocoparisienne",
    "isAiGenerated": false, "noAiTraining": true
  }, {
    "id": 999999, "pageURL": "https://pixabay.com/photos/x-999999/", "type": "photo",
    "tags": "robot", "previewURL": "https://cdn.pixabay.com/photo/x_150.jpg",
    "largeImageURL": "https://pixabay.com/get/x_1280.jpg",
    "imageWidth": 4000, "imageHeight": 3000,
    "user": "someone", "isAiGenerated": true
  }]
}`

const videoJSON = `{
  "total": 1041, "totalHits": 500,
  "hits": [{
    "id": 39009, "pageURL": "https://pixabay.com/videos/id-39009/", "type": "film",
    "tags": "cat, sleep", "duration": 11,
    "videos": {
      "tiny":   {"url": "https://cdn.pixabay.com/video/t.mp4", "width": 640,  "height": 360,  "size": 452910,  "thumbnail": "https://cdn.pixabay.com/video/t.jpg"},
      "large":  {"url": "https://cdn.pixabay.com/video/l.mp4", "width": 1920, "height": 1080, "size": 3312764, "thumbnail": "https://cdn.pixabay.com/video/l.jpg"},
      "small":  {"url": "https://cdn.pixabay.com/video/s.mp4", "width": 960,  "height": 540,  "size": 939674,  "thumbnail": "https://cdn.pixabay.com/video/s.jpg"},
      "medium": {"url": "https://cdn.pixabay.com/video/m.mp4", "width": 1280, "height": 720,  "size": 1307622, "thumbnail": "https://cdn.pixabay.com/video/m.jpg"}
    },
    "views": 225881, "downloads": 68190, "user": "yeracastelan"
  }]
}`

// newTestClient returns a client pointed at a stub server, with caching off
// so each test sees its own responses.
func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New("test-key", WithCache(nil), WithHTTPClient(srv.Client()))
	c.imageURL = srv.URL + "/api/"
	c.videoURL = srv.URL + "/api/videos/"
	return c
}

func TestSearchImagesDecodesHits(t *testing.T) {
	var gotQuery string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("X-RateLimit-Limit", "100")
		w.Header().Set("X-RateLimit-Remaining", "97")
		w.Header().Set("X-RateLimit-Reset", "42")
		w.Write([]byte(imageJSON))
	})

	res, err := c.Search(context.Background(), Query{Kind: KindImage, Q: "cat", MinWidth: 1920})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "key=test-key") {
		t.Errorf("API key not sent: %s", gotQuery)
	}
	if !strings.Contains(gotQuery, "min_width=1920") {
		t.Errorf("min_width not sent: %s", gotQuery)
	}
	if res.Total != 30393 || res.TotalHits != 500 {
		t.Errorf("Total = %d, TotalHits = %d", res.Total, res.TotalHits)
	}
	if len(res.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(res.Items))
	}

	it := res.Items[0]
	if it.ID != 1045782 || it.User != "cocoparisienne" {
		t.Errorf("unexpected item: %+v", it)
	}
	// "cat" appears twice in the tag string and must be deduplicated.
	if got := it.TagString(); got != "cat, animal, pet" {
		t.Errorf("tags = %q, want %q", got, "cat, animal, pet")
	}
	// A standard key has no original/fullHD, so large is the best rendition,
	// with its size derived from the original's aspect ratio.
	best, _ := it.Best()
	if best.Name != "large" || best.Width != 1280 || best.Height != 874 {
		t.Errorf("best = %+v, want large 1280x874", best)
	}
	if names := it.VariantNames(); strings.Join(names, ",") != "large,webformat,preview" {
		t.Errorf("variants = %v", names)
	}

	if rl := c.RateLimit(); rl.Limit != 100 || rl.Remaining != 97 || rl.Reset != 42*time.Second {
		t.Errorf("rate limit not recorded: %+v", rl)
	}
}

func TestSearchFiltersAIClientSide(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(imageJSON))
	})
	res, err := c.Search(context.Background(), Query{Kind: KindImage, Q: "cat", ExcludeAI: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != 1045782 {
		t.Errorf("AI-generated hit was not filtered: %+v", res.Items)
	}
	if res.RawCount != 2 {
		t.Errorf("RawCount = %d, want 2 (pre-filter count drives pagination)", res.RawCount)
	}
}

func TestSearchVideosOrdersVariantsLargestFirst(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/videos/") {
			t.Errorf("video search hit %s", r.URL.Path)
		}
		w.Write([]byte(videoJSON))
	})
	res, err := c.Search(context.Background(), Query{Kind: KindVideo, Q: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	it := res.Items[0]
	if got := strings.Join(it.VariantNames(), ","); got != "large,medium,small,tiny" {
		t.Errorf("variant order = %s", got)
	}
	if v, _ := it.Variant("best"); v.Width != 1920 {
		t.Errorf("best = %+v, want the 1920px rendition", v)
	}
	if v, _ := it.Variant("worst"); v.Width != 640 {
		t.Errorf("worst = %+v, want the 640px rendition", v)
	}
	if it.Duration != 11 {
		t.Errorf("Duration = %d", it.Duration)
	}
	if it.ThumbURL == "" {
		t.Error("video item has no thumbnail")
	}
}

func TestAPIErrorMessagesAreActionable(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "[ERROR 400] Invalid API key", http.StatusBadRequest)
	})
	_, err := c.Search(context.Background(), Query{Kind: KindImage, Q: "cat"})
	if err == nil {
		t.Fatal("expected an error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("got %T, want *APIError", err)
	}
	if apiErr.StatusCode != 400 || !strings.Contains(err.Error(), "Invalid API key") {
		t.Errorf("unhelpful error: %v", err)
	}
}

func TestRetriesOnServerError(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		w.Write([]byte(imageJSON))
	})
	res, err := c.Search(context.Background(), Query{Kind: KindImage, Q: "cat"})
	if err != nil {
		t.Fatalf("retry did not recover: %v", err)
	}
	if calls.Load() != 2 {
		t.Errorf("made %d calls, want 2", calls.Load())
	}
	if len(res.Items) != 2 {
		t.Errorf("got %d items after retry", len(res.Items))
	}
}

func TestNoAPIKey(t *testing.T) {
	c := New("", WithCache(nil))
	if _, err := c.Search(context.Background(), Query{Q: "cat"}); err != ErrNoAPIKey {
		t.Errorf("got %v, want ErrNoAPIKey", err)
	}
}

func TestResultPages(t *testing.T) {
	for _, tc := range []struct{ hits, perPage, want int }{
		{500, 20, 25}, {500, 200, 3}, {7, 20, 1}, {0, 20, 1}, {41, 20, 3},
	} {
		r := Result{TotalHits: tc.hits, PerPage: tc.perPage}
		if got := r.Pages(); got != tc.want {
			t.Errorf("Pages(hits=%d, perPage=%d) = %d, want %d", tc.hits, tc.perPage, got, tc.want)
		}
	}
}
