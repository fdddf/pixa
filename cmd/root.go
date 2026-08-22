// Package cmd wires up the pixa command line.
package cmd

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdddf/pixa/internal/config"
	"github.com/fdddf/pixa/internal/pixabay"
	"github.com/fdddf/pixa/internal/preview"
)

// Version is set at build time by GoReleaser (-X).
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// global flags shared by every subcommand
var (
	flagKey      string
	flagCacheDir string
	flagNoCache  bool
	flagQuiet    bool
)

var cfg *config.Config

// Execute runs the root command.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	root := newRootCmd()
	if err := root.ExecuteContext(ctx); err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(os.Stderr, "interrupted")
			return 130
		}
		fmt.Fprintln(os.Stderr, "error: "+err.Error())
		return 1
	}
	return 0
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "pixa [query]",
		Short: "Search and download Pixabay images and videos from the terminal",
		Long: `pixa searches Pixabay and downloads images and videos — handy for
filling an app with realistic test assets.

Run it with no arguments for the interactive browser, or use ` + "`pixa get`" + `
for scripted, non-interactive downloads.

  pixa                              browse interactively
  pixa search "cat orientation:vertical"
  pixa get sunset --count 20 --min-width 1920 -o ./assets
  pixa get ocean --video --variant medium -o ./assets/video

Media is provided by Pixabay under the Pixabay Content License.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			var err error
			cfg, err = config.Load()
			return err
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSearch(cmd, args)
		},
	}

	pf := root.PersistentFlags()
	pf.StringVar(&flagKey, "key", "", "Pixabay API key (overrides $"+config.EnvKey+" and the config file)")
	pf.StringVar(&flagCacheDir, "cache-dir", "", "cache directory (default: "+pixabay.DefaultCacheDir()+")")
	pf.BoolVar(&flagNoCache, "no-cache", false, "bypass the local API response cache")
	pf.BoolVarP(&flagQuiet, "quiet", "Q", false, "only print errors")

	root.AddCommand(
		newSearchCmd(),
		newGetCmd(),
		newInfoCmd(),
		newPreviewCmd(),
		newCreditsCmd(),
		newConfigCmd(),
		newCacheCmd(),
		newVersionCmd(),
	)
	// The bare `pixa cat dog` form is `pixa search`, so it takes the same flags.
	addSearchFlags(root)
	addOutputFlags(root)
	root.Flags().StringVar(&flagPreview, "preview", "", "preview mode: "+joinModes())
	return root
}

func cacheDir() string {
	if flagCacheDir != "" {
		return flagCacheDir
	}
	return pixabay.DefaultCacheDir()
}

// newClient builds an API client, failing with actionable guidance when no
// key has been configured.
func newClient() (*pixabay.Client, error) {
	key, _ := cfg.ResolveKey(flagKey)
	if key == "" {
		return nil, pixabay.ErrNoAPIKey
	}
	var cache *pixabay.Cache
	if !flagNoCache {
		cache = pixabay.NewCache(cacheDir(), pixabay.CacheTTL)
	}
	return pixabay.New(key,
		pixabay.WithCache(cache),
		pixabay.WithUserAgent("pixa/"+Version+" (+https://github.com/fdddf/pixa)"),
		pixabay.WithHTTPClient(&http.Client{Timeout: 45 * time.Second}),
	), nil
}

func newFetcher() *preview.Fetcher {
	dir := cacheDir()
	if flagNoCache {
		dir = ""
	}
	return preview.NewFetcher(dir)
}

// expandPath resolves ~ and makes the path absolute.
func expandPath(p string) string {
	if p == "" {
		return "."
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintf(cmd.OutOrStdout(), "pixa %s (commit %s, built %s)\n", Version, Commit, Date)
			return nil
		},
	}
}
