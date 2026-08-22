package pixabay

import (
	"strings"
	"testing"
)

func TestApplyDSL(t *testing.T) {
	tests := []struct {
		name  string
		kind  Kind
		in    string
		check func(*testing.T, Query)
	}{
		{
			name: "free text only",
			in:   "yellow flower",
			check: func(t *testing.T, q Query) {
				if q.Q != "yellow flower" {
					t.Errorf("Q = %q, want %q", q.Q, "yellow flower")
				}
			},
		},
		{
			name: "filters are stripped from the search term",
			in:   "cat orientation:vertical w:1920 category:animals",
			check: func(t *testing.T, q Query) {
				if q.Q != "cat" {
					t.Errorf("Q = %q, want %q", q.Q, "cat")
				}
				if q.Orientation != "vertical" {
					t.Errorf("Orientation = %q", q.Orientation)
				}
				if q.MinWidth != 1920 {
					t.Errorf("MinWidth = %d", q.MinWidth)
				}
				if q.Category != "animals" {
					t.Errorf("Category = %q", q.Category)
				}
			},
		},
		{
			name: "-ai excludes generated media",
			in:   "sunset -ai",
			check: func(t *testing.T, q Query) {
				if q.Q != "sunset" || !q.ExcludeAI {
					t.Errorf("Q = %q, ExcludeAI = %v", q.Q, q.ExcludeAI)
				}
			},
		},
		{
			name: "unknown key:value stays part of the search term",
			in:   "ratio:16:9 beach",
			check: func(t *testing.T, q Query) {
				if q.Q != "ratio:16:9 beach" {
					t.Errorf("Q = %q, want the token kept verbatim", q.Q)
				}
			},
		},
		{
			name: "type applies to the video parameter for video searches",
			kind: KindVideo,
			in:   "waves type:animation maxs:20",
			check: func(t *testing.T, q Query) {
				if q.VideoType != "animation" {
					t.Errorf("VideoType = %q", q.VideoType)
				}
				if q.ImageType != "" {
					t.Errorf("ImageType = %q, want empty for a video query", q.ImageType)
				}
				if q.MaxSeconds != 20 {
					t.Errorf("MaxSeconds = %d", q.MaxSeconds)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := Query{Kind: tc.kind}
			q.ApplyDSL(tc.in)
			tc.check(t, q)
		})
	}
}

func TestQueryValidate(t *testing.T) {
	tests := []struct {
		name    string
		q       Query
		wantErr bool
	}{
		{"empty is fine", Query{}, false},
		{"good values", Query{Lang: "de", ImageType: "photo", Orientation: "vertical", Order: "latest", PerPage: 50}, false},
		{"bad language", Query{Lang: "klingon"}, true},
		{"bad orientation", Query{Orientation: "diagonal"}, true},
		{"bad category", Query{Category: "kittens"}, true},
		{"bad colour in a list", Query{Colors: "red,chartreuse"}, true},
		{"good colour list", Query{Colors: "red, blue"}, false},
		{"per_page below the minimum", Query{PerPage: 2}, true},
		{"per_page above the maximum", Query{PerPage: 201}, true},
		{"video type on a video query", Query{Kind: KindVideo, VideoType: "film"}, false},
		{"image type is not a video type", Query{Kind: KindVideo, VideoType: "photo"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.q.Validate()
			if (err != nil) != tc.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestQueryValues(t *testing.T) {
	q := Query{Kind: KindImage, Q: "cat dog", Orientation: "vertical", MinWidth: 1920, SafeSearch: true, Page: 3, PerPage: 50}
	v := q.Values()
	for k, want := range map[string]string{
		"q": "cat dog", "orientation": "vertical", "min_width": "1920",
		"safesearch": "true", "page": "3", "per_page": "50",
	} {
		if got := v.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if v.Has("editors_choice") {
		t.Error("editors_choice should be omitted when false")
	}
	if v.Has("key") {
		t.Error("Values must not carry the API key")
	}

	// Video queries must not send image-only parameters.
	vq := Query{Kind: KindVideo, Q: "sea", Orientation: "vertical", Colors: "blue", VideoType: "film"}
	vv := vq.Values()
	if vv.Has("orientation") || vv.Has("colors") || vv.Has("image_type") {
		t.Errorf("video query sent image-only params: %v", vv)
	}
	if vv.Get("video_type") != "film" {
		t.Errorf("video_type = %q", vv.Get("video_type"))
	}
}

func TestQueryKeep(t *testing.T) {
	ai := Item{Kind: KindImage, IsAIGenerated: true}
	real := Item{Kind: KindImage}
	if (Query{ExcludeAI: true}).Keep(ai) {
		t.Error("AI-generated item should be filtered out")
	}
	if !(Query{ExcludeAI: true}).Keep(real) {
		t.Error("non-AI item should be kept")
	}

	clip := Item{Kind: KindVideo, Duration: 12}
	if !(Query{MinSeconds: 10, MaxSeconds: 15}).Keep(clip) {
		t.Error("12s clip should pass a 10-15s filter")
	}
	if (Query{MinSeconds: 20}).Keep(clip) {
		t.Error("12s clip should fail a 20s minimum")
	}
	if (Query{MaxSeconds: 5}).Keep(clip) {
		t.Error("12s clip should fail a 5s maximum")
	}
}

func TestSummary(t *testing.T) {
	tests := []struct {
		name string
		q    Query
		want []string
		omit []string
	}{
		{
			name: "width only does not imply a height",
			q:    Query{MinWidth: 1200},
			want: []string{"min-w:1200"},
			omit: []string{"min-h", "x0"},
		},
		{
			name: "height only",
			q:    Query{MinHeight: 800},
			want: []string{"min-h:800"},
			omit: []string{"min-w"},
		},
		{
			name: "both",
			q:    Query{MinWidth: 1200, MinHeight: 800},
			want: []string{"min-w:1200", "min-h:800"},
		},
		{
			name: `"all" is the default and is not worth showing`,
			q:    Query{ImageType: "all", Orientation: "all", Order: "popular"},
			want: []string{"order:popular"},
			omit: []string{"all"},
		},
		{
			name: "video filters",
			q:    Query{Kind: KindVideo, VideoType: "film", MinSeconds: 5, MaxSeconds: 30, ExcludeAI: true},
			want: []string{"type:film", "dur:5-30s", "no-ai"},
		},
		{
			name: "no filters",
			q:    Query{},
			want: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.q.Summary()
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("Summary() = %q, want it to contain %q", got, w)
				}
			}
			for _, o := range tc.omit {
				if strings.Contains(got, o) {
					t.Errorf("Summary() = %q, want it to omit %q", got, o)
				}
			}
			if len(tc.want) == 0 && got != "" {
				t.Errorf("Summary() = %q, want empty", got)
			}
		})
	}
}
