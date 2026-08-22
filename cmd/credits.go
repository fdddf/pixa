package cmd

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdddf/pixa/internal/download"
)

func newCreditsCmd() *cobra.Command {
	var format, outFile string
	cmd := &cobra.Command{
		Use:   "credits [dir]",
		Short: "Generate an attribution list for downloaded media",
		Long: `Reads the manifest pixa writes alongside downloads and produces a credits
list. Pixabay's terms ask you to show users where media came from; shipping
this file with your test assets is the easy way to do that.

  pixa credits ./assets
  pixa credits ./assets --format markdown -o ./assets/CREDITS.md
  pixa credits ./assets --format csv`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := defaultOutDir()
			if len(args) == 1 {
				dir = expandPath(args[0])
			}
			if !download.ManifestExists(dir) {
				return fmt.Errorf("no %s in %s — nothing downloaded there yet", download.ManifestName, dir)
			}
			entries := download.LoadManifest(dir).Entries()
			if len(entries) == 0 {
				return fmt.Errorf("%s in %s is empty", download.ManifestName, dir)
			}

			w := cmd.OutOrStdout()
			if outFile != "" {
				f, err := os.Create(expandPath(outFile))
				if err != nil {
					return err
				}
				defer f.Close()
				w = f
			}
			switch strings.ToLower(format) {
			case "markdown", "md":
				writeCreditsMarkdown(w, dir, entries)
			case "csv":
				writeCreditsCSV(w, entries)
			case "text", "txt", "":
				writeCreditsText(w, entries)
			default:
				return fmt.Errorf("unknown format %q (try: text, markdown, csv)", format)
			}
			if outFile != "" && !flagQuiet {
				fmt.Fprintf(cmd.OutOrStdout(), "wrote %d credit(s) to %s\n", len(entries), expandPath(outFile))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&format, "format", "f", "text", "output format: text, markdown, csv")
	cmd.Flags().StringVarP(&outFile, "out", "o", "", "write to a file instead of stdout")
	return cmd
}

func writeCreditsText(w io.Writer, entries []download.Entry) {
	fmt.Fprintln(w, "Media from Pixabay (https://pixabay.com) under the Pixabay Content License.")
	fmt.Fprintln(w)
	for _, e := range entries {
		fmt.Fprintf(w, "%s\n  by %s\n  %s\n", e.File, e.User, e.PageURL)
	}
	fmt.Fprintf(w, "\n%d file(s), %d contributor(s).\n", len(entries), countUsers(entries))
}

func writeCreditsMarkdown(w io.Writer, dir string, entries []download.Entry) {
	fmt.Fprintf(w, "# Credits\n\nMedia in `%s` comes from [Pixabay](https://pixabay.com) and is used under the [Pixabay Content License](https://pixabay.com/service/license-summary/).\n\n", shortName(dir))
	fmt.Fprintln(w, "| File | Contributor | Source |")
	fmt.Fprintln(w, "| --- | --- | --- |")
	for _, e := range entries {
		user := e.User
		if e.UserURL != "" {
			user = fmt.Sprintf("[%s](%s)", e.User, e.UserURL)
		}
		fmt.Fprintf(w, "| `%s` | %s | [%d](%s) |\n", e.File, user, e.ID, e.PageURL)
	}
	fmt.Fprintf(w, "\n%d file(s) from %d contributor(s).\n", len(entries), countUsers(entries))
}

func writeCreditsCSV(w io.Writer, entries []download.Entry) {
	fmt.Fprintln(w, "file,id,kind,variant,user,user_url,page_url,tags")
	for _, e := range entries {
		fmt.Fprintf(w, "%s,%d,%s,%s,%s,%s,%s,%s\n",
			csvField(e.File), e.ID, e.Kind, e.Variant,
			csvField(e.User), csvField(e.UserURL), csvField(e.PageURL),
			csvField(strings.Join(e.Tags, "; ")))
	}
}

func csvField(s string) string {
	if strings.ContainsAny(s, `,"`+"\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

func countUsers(entries []download.Entry) int {
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.User] = true
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return len(names)
}
