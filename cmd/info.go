package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdddf/pixa/internal/pixabay"
	"github.com/fdddf/pixa/internal/preview"
)

func newInfoCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "info <id> [id...]",
		Short: "Show everything Pixabay knows about specific media",
		Long:  "Look up media by ID and print its sizes, tags and attribution details.",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			kind := pixabay.KindImage
			if sf.video {
				kind = pixabay.KindVideo
			}
			var items []pixabay.Item
			for _, a := range args {
				id, err := parseID(a)
				if err != nil {
					return err
				}
				it, err := client.Lookup(cmd.Context(), kind, id)
				if err != nil {
					return err
				}
				items = append(items, it)
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(items)
			}
			for i, it := range items {
				if i > 0 {
					fmt.Fprintln(cmd.OutOrStdout())
				}
				fmt.Fprint(cmd.OutOrStdout(), formatItem(it))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&sf.video, "video", false, "look the IDs up in the video API")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit JSON")
	return cmd
}

// parseID accepts a bare ID or a Pixabay page URL ending in one.
func parseID(s string) (int, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if n, err := strconv.Atoi(s); err == nil {
		return n, nil
	}
	if i := strings.LastIndexByte(s, '-'); i >= 0 {
		if n, err := strconv.Atoi(s[i+1:]); err == nil {
			return n, nil
		}
	}
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		if n, err := strconv.Atoi(s[i+1:]); err == nil {
			return n, nil
		}
	}
	return 0, fmt.Errorf("could not read a Pixabay ID from %q", s)
}

func formatItem(it pixabay.Item) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d  (%s)\n", it.ID, it.Kind)
	fmt.Fprintf(&b, "  page      %s\n", it.PageURL)
	fmt.Fprintf(&b, "  by        %s", it.User)
	if it.UserURL != "" {
		fmt.Fprintf(&b, "  %s", it.UserURL)
	}
	b.WriteByte('\n')
	fmt.Fprintf(&b, "  type      %s\n", it.Type)
	if it.Kind == pixabay.KindVideo {
		fmt.Fprintf(&b, "  duration  %ds\n", it.Duration)
	}
	fmt.Fprintf(&b, "  tags      %s\n", it.TagString())
	fmt.Fprintf(&b, "  stats     %d views · %d downloads · %d likes\n", it.Views, it.Downloads, it.Likes)
	if it.IsAIGenerated {
		fmt.Fprintf(&b, "  note      AI generated\n")
	}
	b.WriteString("  sizes\n")
	for _, v := range it.Variants {
		fmt.Fprintf(&b, "    %-10s %s\n", v.Name, v.Label())
	}
	return b.String()
}

func newPreviewCmd() *cobra.Command {
	var height int
	cmd := &cobra.Command{
		Use:   "preview <id> [id...]",
		Short: "Render media previews directly in the terminal",
		Long: `Draws the preview image for each ID in the terminal.

Uses the iTerm2 or Kitty graphics protocol when the terminal supports one,
and falls back to half-block characters otherwise. Force a specific renderer
with --preview.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			if mode == preview.ModeNone {
				return fmt.Errorf("preview mode is 'none'; pass --preview blocks to render anyway")
			}
			kind := pixabay.KindImage
			if sf.video {
				kind = pixabay.KindVideo
			}
			cols := termWidth()
			f := newFetcher()
			w := cmd.OutOrStdout()

			for _, a := range args {
				id, err := parseID(a)
				if err != nil {
					return err
				}
				it, err := client.Lookup(cmd.Context(), kind, id)
				if err != nil {
					return err
				}
				img, err := f.Get(cmd.Context(), it.PreviewFor(preview.HiRes(mode)))
				if err != nil {
					return fmt.Errorf("fetching preview for %d: %w", id, err)
				}
				fmt.Fprintln(w, preview.Render(img, mode, min(cols, 100), height))
				fmt.Fprintf(w, "%d  %s\n  by %s · %s\n\n", it.ID, truncateRunes(it.TagString(), cols-4), it.User, it.PageURL)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&sf.video, "video", false, "look the IDs up in the video API")
	cmd.Flags().StringVar(&flagPreview, "preview", "", "preview mode: "+joinModes())
	cmd.Flags().IntVar(&height, "height", 20, "preview height in terminal rows")
	return cmd
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if n < 1 || len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func termWidth() int {
	if w, _, err := terminalSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w
	}
	return 80
}
