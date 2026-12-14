package pixabay

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Kind distinguishes the two Pixabay endpoints.
type Kind string

const (
	KindImage Kind = "image"
	KindVideo Kind = "video"
)

// ImageHit mirrors an object in the `hits` array of https://pixabay.com/api/.
// Fields marked "full API access" are empty for standard keys.
type ImageHit struct {
	ID              int    `json:"id"`
	PageURL         string `json:"pageURL"`
	Type            string `json:"type"`
	Tags            string `json:"tags"`
	PreviewURL      string `json:"previewURL"`
	PreviewWidth    int    `json:"previewWidth"`
	PreviewHeight   int    `json:"previewHeight"`
	WebformatURL    string `json:"webformatURL"`
	WebformatWidth  int    `json:"webformatWidth"`
	WebformatHeight int    `json:"webformatHeight"`
	LargeImageURL   string `json:"largeImageURL"`
	FullHDURL       string `json:"fullHDURL"` // full API access only
	ImageURL        string `json:"imageURL"`  // full API access only
	VectorURL       string `json:"vectorURL"` // full API access only
	ImageWidth      int    `json:"imageWidth"`
	ImageHeight     int    `json:"imageHeight"`
	ImageSize       int64  `json:"imageSize"`
	Views           int    `json:"views"`
	Downloads       int    `json:"downloads"`
	Collections     int    `json:"collections"`
	Likes           int    `json:"likes"`
	Comments        int    `json:"comments"`
	UserID          int    `json:"user_id"`
	User            string `json:"user"`
	UserImageURL    string `json:"userImageURL"`
	UserURL         string `json:"userURL"`
	NoAITraining    bool   `json:"noAiTraining"`
	IsAIGenerated   bool   `json:"isAiGenerated"`
	IsGRated        bool   `json:"isGRated"`
	IsLowQuality    bool   `json:"isLowQuality"`
}

// VideoFile is one resolution variant inside a video hit's `videos` object.
type VideoFile struct {
	URL       string `json:"url"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Size      int64  `json:"size"`
	Thumbnail string `json:"thumbnail"`
}

// VideoHit mirrors an object in the `hits` array of https://pixabay.com/api/videos/.
type VideoHit struct {
	ID            int                  `json:"id"`
	PageURL       string               `json:"pageURL"`
	Type          string               `json:"type"`
	Tags          string               `json:"tags"`
	Duration      int                  `json:"duration"`
	Videos        map[string]VideoFile `json:"videos"`
	Views         int                  `json:"views"`
	Downloads     int                  `json:"downloads"`
	Likes         int                  `json:"likes"`
	Comments      int                  `json:"comments"`
	UserID        int                  `json:"user_id"`
	User          string               `json:"user"`
	UserImageURL  string               `json:"userImageURL"`
	UserURL       string               `json:"userURL"`
	NoAITraining  bool                 `json:"noAiTraining"`
	IsAIGenerated bool                 `json:"isAiGenerated"`
	IsGRated      bool                 `json:"isGRated"`
	IsLowQuality  bool                 `json:"isLowQuality"`
}

type imageResponse struct {
	Total     int        `json:"total"`
	TotalHits int        `json:"totalHits"`
	Hits      []ImageHit `json:"hits"`
}

type videoResponse struct {
	Total     int        `json:"total"`
	TotalHits int        `json:"totalHits"`
	Hits      []VideoHit `json:"hits"`
}

// Variant is one downloadable rendition of an Item, ordered best-first.
type Variant struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Size   int64  `json:"size,omitempty"` // bytes; 0 when the API does not report it
}

// Label renders a variant for menus: "large 1920x1080 (3.2 MB)".
func (v Variant) Label() string {
	dim := "?"
	if v.Width > 0 {
		dim = fmt.Sprintf("%dx%d", v.Width, v.Height)
	}
	if v.Size > 0 {
		return fmt.Sprintf("%s %s (%s)", v.Name, dim, HumanSize(v.Size))
	}
	return fmt.Sprintf("%s %s", v.Name, dim)
}

// Item is the unified view of an image or video hit used by the TUI,
// the downloader and the JSON output, so those never branch on Kind.
type Item struct {
	Kind      Kind     `json:"kind"`
	ID        int      `json:"id"`
	PageURL   string   `json:"page_url"`
	Type      string   `json:"type"`
	Tags      []string `json:"tags"`
	User      string   `json:"user"`
	UserID    int      `json:"user_id"`
	UserURL   string   `json:"user_url"`
	Views     int      `json:"views"`
	Downloads int      `json:"downloads"`
	Likes     int      `json:"likes"`
	Comments  int      `json:"comments"`
	Duration  int      `json:"duration,omitempty"` // seconds, videos only
	ThumbURL  string   `json:"thumb_url"`
	// PreviewURL is a sharper preview (~640px) for terminals that draw real
	// pixels; ThumbURL (150px for images) is enough for half-blocks.
	PreviewURL    string    `json:"preview_url,omitempty"`
	Variants      []Variant `json:"variants"`
	IsAIGenerated bool      `json:"is_ai_generated"`
	NoAITraining  bool      `json:"no_ai_training"`
}

// PreviewFor returns the preview URL that suits mode: the sharper one for
// pixel-based graphics protocols, the small thumbnail otherwise.
func (it Item) PreviewFor(hiRes bool) string {
	if hiRes && it.PreviewURL != "" {
		return it.PreviewURL
	}
	return it.ThumbURL
}

// TagString joins tags the way Pixabay presents them.
func (it Item) TagString() string { return strings.Join(it.Tags, ", ") }

// Best returns the highest-quality variant available.
func (it Item) Best() (Variant, bool) {
	if len(it.Variants) == 0 {
		return Variant{}, false
	}
	return it.Variants[0], true
}

// Variant resolves a variant by name, or by the aliases "best"/"worst".
func (it Item) Variant(name string) (Variant, bool) {
	switch strings.ToLower(name) {
	case "", "best":
		return it.Best()
	case "worst", "smallest":
		if len(it.Variants) == 0 {
			return Variant{}, false
		}
		return it.Variants[len(it.Variants)-1], true
	}
	for _, v := range it.Variants {
		if strings.EqualFold(v.Name, name) {
			return v, true
		}
	}
	return Variant{}, false
}

// VariantNames lists the available variant names, best-first.
func (it Item) VariantNames() []string {
	names := make([]string, 0, len(it.Variants))
	for _, v := range it.Variants {
		names = append(names, v.Name)
	}
	return names
}

// splitTags parses Pixabay's comma-separated tag string. Pixabay repeats tags
// in that field, so duplicates are dropped while keeping the original order.
func splitTags(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[strings.ToLower(p)] {
			continue
		}
		seen[strings.ToLower(p)] = true
		out = append(out, p)
	}
	return out
}

// Item converts an image hit, ordering variants largest-first. Variants the
// key has no access to (fullHDURL, imageURL, vectorURL) are simply absent.
func (h ImageHit) Item() Item {
	var vs []Variant
	add := func(name, url string, w, h int, size int64) {
		if url != "" {
			vs = append(vs, Variant{Name: name, URL: url, Width: w, Height: h, Size: size})
		}
	}
	// Pixabay does not report the dimensions of the scaled renditions, but
	// it caps their long edge at a known size, so they can be derived from
	// the original.
	fhdW, fhdH := scaleToLongEdge(h.ImageWidth, h.ImageHeight, 1920)
	lgW, lgH := scaleToLongEdge(h.ImageWidth, h.ImageHeight, 1280)

	add("original", h.ImageURL, h.ImageWidth, h.ImageHeight, h.ImageSize)
	add("vector", h.VectorURL, 0, 0, 0)
	add("fullhd", h.FullHDURL, fhdW, fhdH, 0)
	add("large", h.LargeImageURL, lgW, lgH, 0)
	add("webformat", h.WebformatURL, h.WebformatWidth, h.WebformatHeight, 0)
	add("preview", h.PreviewURL, h.PreviewWidth, h.PreviewHeight, 0)
	return Item{
		Kind: KindImage, ID: h.ID, PageURL: h.PageURL, Type: h.Type,
		Tags: splitTags(h.Tags), User: h.User, UserID: h.UserID, UserURL: h.UserURL,
		Views: h.Views, Downloads: h.Downloads, Likes: h.Likes, Comments: h.Comments,
		ThumbURL: h.PreviewURL, PreviewURL: h.WebformatURL, Variants: vs,
		IsAIGenerated: h.IsAIGenerated, NoAITraining: h.NoAITraining,
	}
}

// scaleToLongEdge returns the size of an image scaled so its longest edge is
// at most cap, preserving aspect ratio. It returns 0,0 when the original
// dimensions are unknown.
func scaleToLongEdge(w, h, cap int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	long := max(w, h)
	if long <= cap {
		return w, h
	}
	ratio := float64(cap) / float64(long)
	return max(int(math.Round(float64(w)*ratio)), 1), max(int(math.Round(float64(h)*ratio)), 1)
}

// videoOrder is the documented resolution ladder, largest first. Any variant
// Pixabay adds later that is not listed here is appended after these.
var videoOrder = []string{"large", "medium", "small", "tiny"}

// Item converts a video hit, ordering variants largest-first.
func (h VideoHit) Item() Item {
	seen := map[string]bool{}
	var vs []Variant
	appendVariant := func(name string) {
		f, ok := h.Videos[name]
		if !ok || f.URL == "" || seen[name] {
			return
		}
		seen[name] = true
		vs = append(vs, Variant{Name: name, URL: f.URL, Width: f.Width, Height: f.Height, Size: f.Size})
	}
	for _, name := range videoOrder {
		appendVariant(name)
	}
	extra := make([]string, 0, len(h.Videos))
	for name := range h.Videos {
		if !seen[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		appendVariant(name)
	}

	thumb := ""
	for _, name := range append(append([]string{}, videoOrder...), extra...) {
		if f, ok := h.Videos[name]; ok && f.Thumbnail != "" {
			thumb = f.Thumbnail
			break
		}
	}
	return Item{
		Kind: KindVideo, ID: h.ID, PageURL: h.PageURL, Type: h.Type,
		Tags: splitTags(h.Tags), User: h.User, UserID: h.UserID, UserURL: h.UserURL,
		Views: h.Views, Downloads: h.Downloads, Likes: h.Likes, Comments: h.Comments,
		Duration: h.Duration, ThumbURL: thumb, PreviewURL: thumb, Variants: vs,
		IsAIGenerated: h.IsAIGenerated, NoAITraining: h.NoAITraining,
	}
}

// Result is the unified search response.
type Result struct {
	Kind      Kind   `json:"kind"`
	Total     int    `json:"total"`      // total matches on Pixabay
	TotalHits int    `json:"total_hits"` // reachable through the API (capped at 500)
	Page      int    `json:"page"`
	PerPage   int    `json:"per_page"`
	Items     []Item `json:"items"`
	RawCount  int    `json:"raw_count"` // hits returned before client-side filters
	Cached    bool   `json:"cached"`
}

// Pages is the number of pages reachable for this query.
func (r Result) Pages() int {
	if r.PerPage <= 0 {
		return 1
	}
	n := (r.TotalHits + r.PerPage - 1) / r.PerPage
	if n < 1 {
		n = 1
	}
	return n
}

// HumanSize formats a byte count for display.
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
