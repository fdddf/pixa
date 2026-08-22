package cmd

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdddf/pixa/internal/pixabay"
)

// searchFlags holds every filter that maps onto the Pixabay query parameters,
// so `pixa search`, `pixa get` and the bare root command stay identical.
type searchFlags struct {
	video       bool
	lang        string
	imageType   string
	orientation string
	category    string
	colors      string
	order       string
	minWidth    int
	minHeight   int
	editors     bool
	safe        bool
	noAI        bool
	minSecs     int
	maxSecs     int
	perPage     int
	page        int
}

var sf searchFlags

func addSearchFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.BoolVar(&sf.video, "video", false, "search videos instead of images")
	f.StringVar(&sf.lang, "lang", "", "language for the search terms ("+strings.Join(pixabay.Languages[:8], ", ")+", …)")
	f.StringVar(&sf.imageType, "type", "", "image type: "+strings.Join(pixabay.ImageTypes, ", ")+" (with --video: "+strings.Join(pixabay.VideoTypes, ", ")+")")
	f.StringVar(&sf.orientation, "orientation", "", "image orientation: "+strings.Join(pixabay.Orientation, ", "))
	f.StringVar(&sf.category, "category", "", "category: "+strings.Join(pixabay.Categories[:6], ", ")+", …")
	f.StringVar(&sf.colors, "colors", "", "comma-separated colours: "+strings.Join(pixabay.Colors[:6], ", ")+", …")
	f.StringVar(&sf.order, "order", "", "result order: "+strings.Join(pixabay.Orders, ", "))
	f.IntVar(&sf.minWidth, "min-width", 0, "minimum width in pixels")
	f.IntVar(&sf.minHeight, "min-height", 0, "minimum height in pixels")
	f.BoolVar(&sf.editors, "editors-choice", false, "only Editor's Choice media")
	f.BoolVar(&sf.safe, "safesearch", false, "only media suitable for all ages")
	f.BoolVar(&sf.noAI, "no-ai", false, "skip AI-generated media")
	f.IntVar(&sf.minSecs, "min-duration", 0, "minimum video length in seconds")
	f.IntVar(&sf.maxSecs, "max-duration", 0, "maximum video length in seconds")
	f.IntVar(&sf.perPage, "per-page", 0, "results per API request (3-200)")
	f.IntVar(&sf.page, "page", 1, "page of results to start from")
}

// buildQuery turns positional args plus flags into a Query. Positional args
// also accept the inline `key:value` filter syntax; explicit flags win.
func buildQuery(cmd *cobra.Command, args []string) (pixabay.Query, error) {
	q := pixabay.Query{Kind: pixabay.KindImage}
	if sf.video {
		q.Kind = pixabay.KindVideo
	}
	q.ApplyDSL(strings.Join(args, " "))

	f := cmd.Flags()
	changed := func(name string) bool { return f.Changed(name) }

	if sf.lang != "" {
		q.Lang = sf.lang
	} else if q.Lang == "" && cfg != nil {
		q.Lang = cfg.Lang
	}
	if sf.imageType != "" {
		if q.Kind == pixabay.KindVideo {
			q.VideoType = sf.imageType
		} else {
			q.ImageType = sf.imageType
		}
	}
	if sf.orientation != "" {
		q.Orientation = sf.orientation
	}
	if sf.category != "" {
		q.Category = sf.category
	}
	if sf.colors != "" {
		q.Colors = sf.colors
	}
	if sf.order != "" {
		q.Order = sf.order
	}
	if sf.minWidth > 0 {
		q.MinWidth = sf.minWidth
	}
	if sf.minHeight > 0 {
		q.MinHeight = sf.minHeight
	}
	if sf.editors {
		q.EditorsChoice = true
	}
	if sf.safe {
		q.SafeSearch = true
	} else if !changed("safesearch") && cfg != nil && cfg.SafeSearch != nil && *cfg.SafeSearch {
		q.SafeSearch = true
	}
	if sf.noAI {
		q.ExcludeAI = true
	}
	if sf.minSecs > 0 {
		q.MinSeconds = sf.minSecs
	}
	if sf.maxSecs > 0 {
		q.MaxSeconds = sf.maxSecs
	}
	if sf.perPage > 0 {
		q.PerPage = sf.perPage
	}
	if changed("page") && sf.page > 0 {
		q.Page = sf.page
	}
	if q.Page < 1 {
		q.Page = 1
	}

	return q, q.Validate()
}
