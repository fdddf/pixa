package pixabay

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Allowed values, straight from https://pixabay.com/api/docs/.
var (
	Languages   = []string{"cs", "da", "de", "en", "es", "fr", "id", "it", "hu", "nl", "no", "pl", "pt", "ro", "sk", "fi", "sv", "tr", "vi", "th", "bg", "ru", "el", "ja", "ko", "zh"}
	ImageTypes  = []string{"all", "photo", "illustration", "vector"}
	Orientation = []string{"all", "horizontal", "vertical"}
	Categories  = []string{"backgrounds", "fashion", "nature", "science", "education", "feelings", "health", "people", "religion", "places", "animals", "industry", "computer", "food", "sports", "transportation", "travel", "buildings", "business", "music"}
	Colors      = []string{"grayscale", "transparent", "red", "orange", "yellow", "green", "turquoise", "blue", "lilac", "pink", "white", "gray", "black", "brown"}
	Orders      = []string{"popular", "latest"}
	VideoTypes  = []string{"all", "film", "animation"}
)

// MaxTotalHits is the hard ceiling Pixabay puts on results per query.
const MaxTotalHits = 500

// Query is one search request. The same struct backs `pixa get` flags, the
// TUI, and the inline `key:value` DSL, so all three accept the same filters.
type Query struct {
	Kind Kind

	Q             string
	Lang          string
	ID            string
	ImageType     string
	Orientation   string
	Category      string
	MinWidth      int
	MinHeight     int
	Colors        string
	EditorsChoice bool
	SafeSearch    bool
	Order         string
	Page          int
	PerPage       int
	VideoType     string

	// Client-side filters; Pixabay has no parameters for these.
	ExcludeAI  bool
	MaxSeconds int
	MinSeconds int
}

// Values renders the query as API parameters, omitting anything left at its
// documented default so cache keys stay stable.
func (q Query) Values() url.Values {
	v := url.Values{}
	set := func(k, val string) {
		if val != "" {
			v.Set(k, val)
		}
	}
	set("q", q.Q)
	set("lang", q.Lang)
	set("id", q.ID)
	set("category", q.Category)
	set("order", q.Order)
	if q.MinWidth > 0 {
		v.Set("min_width", strconv.Itoa(q.MinWidth))
	}
	if q.MinHeight > 0 {
		v.Set("min_height", strconv.Itoa(q.MinHeight))
	}
	if q.EditorsChoice {
		v.Set("editors_choice", "true")
	}
	if q.SafeSearch {
		v.Set("safesearch", "true")
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	if q.PerPage > 0 {
		v.Set("per_page", strconv.Itoa(q.PerPage))
	}
	if q.Kind == KindVideo {
		set("video_type", q.VideoType)
	} else {
		set("image_type", q.ImageType)
		set("orientation", q.Orientation)
		set("colors", q.Colors)
	}
	return v
}

func oneOf(field, val string, allowed []string) error {
	if val == "" {
		return nil
	}
	for _, a := range allowed {
		if val == a {
			return nil
		}
	}
	return fmt.Errorf("invalid %s %q (allowed: %s)", field, val, strings.Join(allowed, ", "))
}

// Validate rejects bad values before spending a request, with a message that
// lists what would have been accepted.
func (q *Query) Validate() error {
	if len([]rune(q.Q)) > 100 {
		return fmt.Errorf("search term is %d characters; Pixabay allows at most 100", len([]rune(q.Q)))
	}
	if err := oneOf("lang", q.Lang, Languages); err != nil {
		return err
	}
	if err := oneOf("category", q.Category, Categories); err != nil {
		return err
	}
	if err := oneOf("order", q.Order, Orders); err != nil {
		return err
	}
	if q.Kind == KindVideo {
		if err := oneOf("video-type", q.VideoType, VideoTypes); err != nil {
			return err
		}
	} else {
		if err := oneOf("image-type", q.ImageType, ImageTypes); err != nil {
			return err
		}
		if err := oneOf("orientation", q.Orientation, Orientation); err != nil {
			return err
		}
		for _, c := range strings.Split(q.Colors, ",") {
			if c = strings.TrimSpace(c); c != "" {
				if err := oneOf("color", c, Colors); err != nil {
					return err
				}
			}
		}
	}
	if q.PerPage != 0 && (q.PerPage < 3 || q.PerPage > 200) {
		return fmt.Errorf("per-page must be between 3 and 200, got %d", q.PerPage)
	}
	if q.Page < 0 {
		return fmt.Errorf("page must be >= 1, got %d", q.Page)
	}
	return nil
}

// Keep returns false for items excluded by filters Pixabay cannot apply.
func (q Query) Keep(it Item) bool {
	if q.ExcludeAI && it.IsAIGenerated {
		return false
	}
	if it.Kind == KindVideo {
		if q.MinSeconds > 0 && it.Duration < q.MinSeconds {
			return false
		}
		if q.MaxSeconds > 0 && it.Duration > q.MaxSeconds {
			return false
		}
	}
	return true
}

// dslFields maps `key:value` tokens to setters. Aliases exist because nobody
// wants to type min_width in an interactive prompt.
var dslFields = map[string]string{
	"lang": "lang", "l": "lang",
	"type": "type", "image_type": "type", "imagetype": "type", "video_type": "type", "videotype": "type", "t": "type",
	"orientation": "orientation", "o": "orientation",
	"category": "category", "cat": "category", "c": "category",
	"min_width": "min_width", "minwidth": "min_width", "mw": "min_width", "w": "min_width",
	"min_height": "min_height", "minheight": "min_height", "mh": "min_height", "h": "min_height",
	"colors": "colors", "color": "colors",
	"order": "order", "sort": "order",
	"editors": "editors", "editors_choice": "editors", "ec": "editors",
	"safesearch": "safesearch", "safe": "safesearch",
	"per_page": "per_page", "perpage": "per_page", "n": "per_page",
	"page": "page", "p": "page",
	"id":       "id",
	"ai":       "ai",
	"min_secs": "min_secs", "minsecs": "min_secs", "mins": "min_secs",
	"max_secs": "max_secs", "maxsecs": "max_secs", "maxs": "max_secs",
	"kind": "kind", "media": "kind", "m": "kind",
}

func parseBool(s string) bool {
	switch strings.ToLower(s) {
	case "", "1", "true", "yes", "y", "on":
		return true
	}
	return false
}

// ApplyDSL parses a query string that mixes free text with `key:value`
// filters, e.g. `cat orientation:vertical w:1920 -ai`. Free words become q;
// unknown `key:value` tokens are treated as free text rather than rejected,
// because search terms legitimately contain colons.
func (q *Query) ApplyDSL(s string) {
	var words []string
	for _, tok := range strings.Fields(s) {
		if tok == "-ai" || tok == "--no-ai" {
			q.ExcludeAI = true
			continue
		}
		k, v, ok := strings.Cut(tok, ":")
		field, known := dslFields[strings.ToLower(k)]
		if !ok || !known {
			words = append(words, tok)
			continue
		}
		n, _ := strconv.Atoi(v)
		switch field {
		case "lang":
			q.Lang = strings.ToLower(v)
		case "type":
			if q.Kind == KindVideo {
				q.VideoType = strings.ToLower(v)
			} else {
				q.ImageType = strings.ToLower(v)
			}
		case "orientation":
			q.Orientation = strings.ToLower(v)
		case "category":
			q.Category = strings.ToLower(v)
		case "min_width":
			q.MinWidth = n
		case "min_height":
			q.MinHeight = n
		case "colors":
			q.Colors = strings.ToLower(v)
		case "order":
			q.Order = strings.ToLower(v)
		case "editors":
			q.EditorsChoice = parseBool(v)
		case "safesearch":
			q.SafeSearch = parseBool(v)
		case "per_page":
			q.PerPage = n
		case "page":
			q.Page = n
		case "id":
			q.ID = v
		case "ai":
			q.ExcludeAI = !parseBool(v)
		case "min_secs":
			q.MinSeconds = n
		case "max_secs":
			q.MaxSeconds = n
		case "kind":
			if strings.HasPrefix(strings.ToLower(v), "v") {
				q.Kind = KindVideo
			} else {
				q.Kind = KindImage
			}
		}
	}
	q.Q = strings.Join(words, " ")
}

// Summary is a one-line description of the active filters, for the TUI header.
func (q Query) Summary() string {
	var parts []string
	add := func(k, v string) {
		if v != "" && v != "all" {
			parts = append(parts, k+":"+v)
		}
	}
	if q.Kind == KindVideo {
		add("type", q.VideoType)
	} else {
		add("type", q.ImageType)
	}
	add("orientation", q.Orientation)
	add("category", q.Category)
	add("colors", q.Colors)
	add("lang", q.Lang)
	add("order", q.Order)
	// Reported separately: "min:1200x0" reads like a height of zero was asked
	// for, when only a width was.
	if q.MinWidth > 0 {
		parts = append(parts, fmt.Sprintf("min-w:%d", q.MinWidth))
	}
	if q.MinHeight > 0 {
		parts = append(parts, fmt.Sprintf("min-h:%d", q.MinHeight))
	}
	if q.EditorsChoice {
		parts = append(parts, "editors")
	}
	if q.SafeSearch {
		parts = append(parts, "safe")
	}
	if q.ExcludeAI {
		parts = append(parts, "no-ai")
	}
	if q.MinSeconds > 0 || q.MaxSeconds > 0 {
		parts = append(parts, fmt.Sprintf("dur:%d-%ds", q.MinSeconds, q.MaxSeconds))
	}
	return strings.Join(parts, "  ")
}
