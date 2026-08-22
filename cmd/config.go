package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdddf/pixa/internal/config"
	"github.com/fdddf/pixa/internal/pixabay"
	"github.com/fdddf/pixa/internal/preview"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage the API key and defaults",
		Long: `pixa reads its API key from, in order: the --key flag, $` + config.EnvKey + `,
then the config file. Get a free key at https://pixabay.com/api/docs/.`,
	}
	cmd.AddCommand(newConfigSetKeyCmd(), newConfigShowCmd(), newConfigPathCmd(), newConfigSetCmd())
	return cmd
}

func newConfigSetKeyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set-key [key]",
		Short: "Store a Pixabay API key",
		Long: `Stores the key in the config file with owner-only permissions.

Omit the key to be prompted, which keeps it out of your shell history.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := ""
			if len(args) == 1 {
				key = strings.TrimSpace(args[0])
			} else {
				fmt.Fprint(cmd.ErrOrStderr(), "Pixabay API key (from https://pixabay.com/api/docs/): ")
				line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
				if err != nil && line == "" {
					return err
				}
				key = strings.TrimSpace(line)
			}
			if key == "" {
				return fmt.Errorf("no key given")
			}

			// Verify before saving, so a typo surfaces now rather than on the
			// user's next search.
			probe := pixabay.New(key, pixabay.WithCache(nil), pixabay.WithUserAgent("pixa/"+Version))
			if _, err := probe.Search(cmd.Context(), pixabay.Query{Kind: pixabay.KindImage, Q: "test", PerPage: 3}); err != nil {
				return fmt.Errorf("that key did not work: %w", err)
			}

			cfg.APIKey = key
			if err := cfg.Save(); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "key verified and saved to %s\n", config.Path())
			return nil
		},
	}
}

func newConfigShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show the effective configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w := cmd.OutOrStdout()
			key, source := cfg.ResolveKey(flagKey)
			if source == "" {
				source = "not set"
			}
			fmt.Fprintf(w, "config file  %s\n", config.Path())
			fmt.Fprintf(w, "api key      %s  (from %s)\n", config.Mask(key), source)
			fmt.Fprintf(w, "output dir   %s\n", defaultOutDir())
			fmt.Fprintf(w, "variant      %s\n", defaultVariant())
			mode, _ := resolvePreviewMode()
			if mode == preview.ModeAuto {
				fmt.Fprintf(w, "preview      auto → %s\n", preview.Detect())
			} else {
				fmt.Fprintf(w, "preview      %s\n", mode)
			}
			fmt.Fprintf(w, "cache dir    %s  (responses kept %s, as the API terms require)\n", cacheDir(), pixabay.CacheTTL)
			if cfg.Lang != "" {
				fmt.Fprintf(w, "lang         %s\n", cfg.Lang)
			}
			if cfg.SafeSearch != nil {
				fmt.Fprintf(w, "safesearch   %v\n", *cfg.SafeSearch)
			}
			return nil
		},
	}
}

func newConfigPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Print the config file path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), config.Path())
			return nil
		},
	}
}

func newConfigSetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set <field> <value>",
		Short: "Set a default: output_dir, variant, preview, lang, safesearch",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			field, value := strings.ToLower(args[0]), args[1]
			switch field {
			case "output_dir", "out":
				cfg.OutputDir = value
			case "variant":
				cfg.Variant = value
			case "preview":
				if _, err := preview.ParseMode(value); err != nil {
					return err
				}
				cfg.Preview = value
			case "lang":
				q := pixabay.Query{Lang: value}
				if err := q.Validate(); err != nil {
					return err
				}
				cfg.Lang = value
			case "safesearch", "safe":
				on := value == "true" || value == "1" || value == "yes"
				cfg.SafeSearch = &on
			default:
				return fmt.Errorf("unknown field %q (try: output_dir, variant, preview, lang, safesearch)", field)
			}
			if err := cfg.Save(); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s = %s  (%s)\n", field, value, config.Path())
			return nil
		},
	}
}

func newCacheCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache",
		Short: "Inspect or clear the local cache",
		Long: `pixa caches API responses for ` + pixabay.CacheTTL.String() + `, which the Pixabay API terms
require, along with the thumbnails used for previews.`,
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "path",
			Short: "Print the cache directory",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				fmt.Fprintln(cmd.OutOrStdout(), cacheDir())
				return nil
			},
		},
		&cobra.Command{
			Use:   "clear",
			Short: "Delete every cached response and thumbnail",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				dir := cacheDir()
				if _, err := os.Stat(dir); err != nil {
					fmt.Fprintln(cmd.OutOrStdout(), "cache is already empty")
					return nil
				}
				n, bytes, err := pixabay.NewCache(dir, pixabay.CacheTTL).Purge()
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "removed %d file(s), %s\n", n, pixabay.HumanSize(bytes))
				return nil
			},
		},
	)
	return cmd
}
