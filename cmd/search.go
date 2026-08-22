package cmd

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/fdddf/pixa/internal/download"
	"github.com/fdddf/pixa/internal/preview"
	"github.com/fdddf/pixa/internal/tui"
)

var (
	flagOut         string
	flagVariant     string
	flagTemplate    string
	flagConcurrency int
	flagPreview     string
	flagOverwrite   bool
)

func addOutputFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVarP(&flagOut, "out", "o", "", "directory to download into (default: ./pixabay, or output_dir from the config)")
	f.StringVar(&flagVariant, "variant", "", "which rendition to download: best, worst, or a name like large/webformat/medium/tiny")
	f.StringVar(&flagTemplate, "name", download.DefaultTemplate, "filename template: {id} {tags} {user} {kind} {type} {variant} {width} {height} {duration} {ext}")
	f.IntVarP(&flagConcurrency, "concurrency", "j", 4, "parallel downloads")
	f.BoolVar(&flagOverwrite, "overwrite", false, "re-download files already listed in the manifest")
}

func defaultOutDir() string {
	if flagOut != "" {
		return expandPath(flagOut)
	}
	if cfg != nil && cfg.OutputDir != "" {
		return expandPath(cfg.OutputDir)
	}
	return expandPath("pixabay")
}

func defaultVariant() string {
	if flagVariant != "" {
		return flagVariant
	}
	if cfg != nil && cfg.Variant != "" {
		return cfg.Variant
	}
	return "best"
}

func resolvePreviewMode() (preview.Mode, error) {
	s := flagPreview
	if s == "" && cfg != nil {
		s = cfg.Preview
	}
	return preview.ParseMode(s)
}

func newSearchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search [query]",
		Short: "Browse results interactively and download what you pick",
		Long: `Opens the interactive browser. The search box accepts free text plus
inline filters, so you can refine without leaving the TUI:

  cat orientation:vertical w:1920 -ai

Press ? inside for the full key and filter reference.`,
		Args:    cobra.ArbitraryArgs,
		Aliases: []string{"browse", "tui"},
		RunE:    runSearch,
	}
	addSearchFlags(cmd)
	addOutputFlags(cmd)
	cmd.Flags().StringVar(&flagPreview, "preview", "", "preview mode: "+joinModes())
	return cmd
}

func joinModes() string {
	s := ""
	for i, m := range preview.Modes {
		if i > 0 {
			s += ", "
		}
		s += m
	}
	return s
}

func runSearch(cmd *cobra.Command, args []string) error {
	if !isatty.IsTerminal(os.Stdout.Fd()) && !isatty.IsCygwinTerminal(os.Stdout.Fd()) {
		return fmt.Errorf("the interactive browser needs a terminal; use `pixa get` for scripted downloads")
	}
	q, err := buildQuery(cmd, args)
	if err != nil {
		return err
	}
	client, err := newClient()
	if err != nil {
		return err
	}
	mode, err := resolvePreviewMode()
	if err != nil {
		return err
	}
	if mode == preview.ModeAuto {
		mode = preview.Detect()
	}

	m := tui.New(tui.Options{
		Client:      client,
		Fetcher:     newFetcher(),
		Query:       q,
		OutputDir:   defaultOutDir(),
		Variant:     defaultVariant(),
		Template:    flagTemplate,
		Concurrency: flagConcurrency,
		PreviewMode: mode,
		Overwrite:   flagOverwrite,
	})

	final, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(cmd.Context())).Run()
	if err != nil {
		return err
	}
	if fm, ok := final.(tui.Model); ok && !flagQuiet {
		printSummary(cmd.OutOrStdout(), fm.Downloaded, defaultOutDir())
	}
	return nil
}
