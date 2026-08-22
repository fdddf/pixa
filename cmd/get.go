package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/fdddf/pixa/internal/download"
	"github.com/fdddf/pixa/internal/pixabay"
)

var (
	flagCount  int
	flagDryRun bool
	flagJSON   bool
	flagIDs    []int
)

func newGetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get [query]",
		Short: "Download matching media without the interactive UI",
		Long: `Non-interactive download, for scripts and CI.

  pixa get sunset --count 20 --min-width 1920 -o ./assets
  pixa get ocean --video --max-duration 15 --variant medium -o ./assets/video
  pixa get --id 1045782 --id 2536662 -o ./assets
  pixa get cat --count 5 --dry-run --json

Files already recorded in the destination's manifest are skipped, so re-running
a command only fetches what is new.`,
		Args:    cobra.ArbitraryArgs,
		Aliases: []string{"download", "dl"},
		RunE:    runGet,
	}
	addSearchFlags(cmd)
	addOutputFlags(cmd)
	f := cmd.Flags()
	f.IntVarP(&flagCount, "count", "c", 10, "how many items to download")
	f.IntSliceVar(&flagIDs, "id", nil, "download specific Pixabay IDs (repeatable); ignores the search query")
	f.BoolVar(&flagDryRun, "dry-run", false, "list what would be downloaded without writing anything")
	f.BoolVar(&flagJSON, "json", false, "emit machine-readable JSON on stdout")
	return cmd
}

// getOutput is the --json payload.
type getOutput struct {
	Query   string       `json:"query"`
	Kind    pixabay.Kind `json:"kind"`
	Dir     string       `json:"dir"`
	Total   int          `json:"total_available"`
	Files   []fileOut    `json:"files"`
	OK      int          `json:"downloaded"`
	Skipped int          `json:"skipped"`
	Failed  int          `json:"failed"`
	DryRun  bool         `json:"dry_run"`
}

type fileOut struct {
	ID       int      `json:"id"`
	Status   string   `json:"status"`
	Path     string   `json:"path"`
	URL      string   `json:"url"`
	PageURL  string   `json:"page_url"`
	User     string   `json:"user"`
	Variant  string   `json:"variant"`
	Width    int      `json:"width,omitempty"`
	Height   int      `json:"height,omitempty"`
	Duration int      `json:"duration,omitempty"`
	Bytes    int64    `json:"bytes"`
	Tags     []string `json:"tags,omitempty"`
	Error    string   `json:"error,omitempty"`
}

func runGet(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	out := cmd.OutOrStdout()

	client, err := newClient()
	if err != nil {
		return err
	}
	q, err := buildQuery(cmd, args)
	if err != nil {
		return err
	}

	var items []pixabay.Item
	if len(flagIDs) > 0 {
		for _, id := range flagIDs {
			it, err := client.Lookup(ctx, q.Kind, id)
			if err != nil {
				return err
			}
			items = append(items, it)
		}
	} else {
		if flagCount <= 0 {
			return fmt.Errorf("--count must be at least 1")
		}
		res, err := client.SearchN(ctx, q, flagCount)
		if err != nil {
			return err
		}
		items = res.Items
		if len(items) == 0 {
			return fmt.Errorf("no results for %q — try broader terms or fewer filters", q.Q)
		}
		if len(items) < flagCount && !flagQuiet && !flagJSON {
			fmt.Fprintf(os.Stderr, "note: only %d of the requested %d items matched\n", len(items), flagCount)
		}
	}

	if !flagQuiet && !flagJSON {
		warnResolutionCeiling(items, q, defaultVariant())
	}

	dir := defaultOutDir()
	d := download.New(dir)
	d.Concurrency = flagConcurrency
	d.Variant = defaultVariant()
	d.Template = flagTemplate
	d.Overwrite = flagOverwrite
	d.DryRun = flagDryRun

	// Progress goes to stderr so --json stdout stays clean and pipeable, and
	// is only drawn on a terminal, where the carriage returns make sense.
	interactive := !flagQuiet && !flagJSON && isatty.IsTerminal(os.Stderr.Fd())
	// clearLine erases an in-progress percentage so a finished-file line does
	// not land on top of it.
	clearLine := ""
	if interactive {
		clearLine = "\r\033[K"
	}

	var mu sync.Mutex
	seen := 0
	if !flagQuiet && !flagJSON {
		d.OnResult = func(r download.Result) {
			mu.Lock()
			defer mu.Unlock()
			seen++
			fmt.Fprintf(os.Stderr, "%s%s\n", clearLine, formatResultLine(seen, len(items), r))
		}
	}
	if interactive {
		var last time.Time
		d.Progress = func(it pixabay.Item, done, total int64) {
			mu.Lock()
			defer mu.Unlock()
			if time.Since(last) < 120*time.Millisecond {
				return
			}
			last = time.Now()
			if total > 0 {
				fmt.Fprintf(os.Stderr, "\r  %d … %3.0f%%\033[K", it.ID, 100*float64(done)/float64(total))
			}
		}
	}

	results, runErr := d.Run(ctx, items)
	fmt.Fprint(os.Stderr, clearLine)

	if flagJSON {
		return writeJSON(out, q, dir, items, results)
	}
	if !flagQuiet {
		printSummary(out, results, dir)
	}
	if n := countStatus(results, download.StatusFailed); n > 0 {
		for _, r := range results {
			if r.Status == download.StatusFailed {
				return fmt.Errorf("%d of %d downloads failed (first: %v)", n, len(results), r.Err)
			}
		}
	}
	return runErr
}

func formatResultLine(n, total int, r download.Result) string {
	switch r.Status {
	case download.StatusOK:
		return fmt.Sprintf("[%d/%d] ✓ %s  %s", n, total, shortName(r.Path), pixabay.HumanSize(r.Bytes))
	case download.StatusSkipped:
		return fmt.Sprintf("[%d/%d] · %s  already there", n, total, shortName(r.Path))
	case download.StatusDryRun:
		size := ""
		if r.Bytes > 0 {
			size = "  " + pixabay.HumanSize(r.Bytes)
		}
		return fmt.Sprintf("[%d/%d] → %s%s", n, total, shortName(r.Path), size)
	default:
		return fmt.Sprintf("[%d/%d] ✗ %d  %v", n, total, r.Item.ID, r.Err)
	}
}

func shortName(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[i+1:]
		}
	}
	return p
}

func countStatus(rs []download.Result, s download.Status) int {
	n := 0
	for _, r := range rs {
		if r.Status == s {
			n++
		}
	}
	return n
}

func printSummary(w io.Writer, results []download.Result, dir string) {
	if len(results) == 0 {
		return
	}
	ok := countStatus(results, download.StatusOK)
	skipped := countStatus(results, download.StatusSkipped)
	failed := countStatus(results, download.StatusFailed)
	planned := countStatus(results, download.StatusDryRun)

	var bytes int64
	for _, r := range results {
		if r.Status == download.StatusOK {
			bytes += r.Bytes
		}
	}

	if planned > 0 {
		fmt.Fprintf(w, "\n%d file(s) would be downloaded to %s (dry run)\n", planned, dir)
		return
	}
	fmt.Fprintf(w, "\n%d downloaded (%s) → %s\n", ok, pixabay.HumanSize(bytes), dir)
	if skipped > 0 {
		fmt.Fprintf(w, "%d already present\n", skipped)
	}
	if failed > 0 {
		fmt.Fprintf(w, "%d failed\n", failed)
	}
	if ok > 0 {
		fmt.Fprintf(w, "Media from Pixabay — run `pixa credits %s` for an attribution list.\n", dir)
	}
}

func writeJSON(w io.Writer, q pixabay.Query, dir string, items []pixabay.Item, results []download.Result) error {
	o := getOutput{
		Query: q.Q, Kind: q.Kind, Dir: dir, Total: len(items), DryRun: flagDryRun,
		OK:      countStatus(results, download.StatusOK),
		Skipped: countStatus(results, download.StatusSkipped),
		Failed:  countStatus(results, download.StatusFailed),
	}
	for _, r := range results {
		f := fileOut{
			ID: r.Item.ID, Status: string(r.Status), Path: r.Path, URL: r.Variant.URL,
			PageURL: r.Item.PageURL, User: r.Item.User, Variant: r.Variant.Name,
			Width: r.Variant.Width, Height: r.Variant.Height, Duration: r.Item.Duration,
			Bytes: r.Bytes, Tags: r.Item.Tags,
		}
		if r.Err != nil {
			f.Error = r.Err.Error()
		}
		o.Files = append(o.Files, f)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(o)
}

// warnResolutionCeiling flags the common surprise that a standard API key
// filters on original dimensions but only hands out the 1280px rendition, so
// `--min-width 1920` still yields 1280px files.
func warnResolutionCeiling(items []pixabay.Item, q pixabay.Query, variant string) {
	want := max(q.MinWidth, q.MinHeight)
	if want == 0 || len(items) == 0 {
		return
	}
	best := 0
	for _, it := range items {
		v, ok := it.Variant(variant)
		if !ok {
			continue
		}
		best = max(best, max(v.Width, v.Height))
	}
	if best == 0 || best >= want {
		return
	}
	fmt.Fprintf(os.Stderr,
		"note: filtered for %dpx but the largest rendition this API key can download is %dpx.\n"+
			"      Pixabay filters on the original size; full-resolution files need full API access.\n", want, best)
}
