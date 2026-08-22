package cmd

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

// Build metadata. GoReleaser sets these with -X; a `go install` binary has
// none of them, so buildInfo() recovers what it can from the embedded module
// and VCS data instead.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// buildInfo returns the version, commit and build date to report, preferring
// the linker-set values and falling back to what the toolchain embedded.
func buildInfo() (version, commit, date string) {
	version, commit, date = Version, Commit, Date

	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version, commit, date
	}
	// `go install module@v1.2.3` records the version here; a build from a
	// local directory records "(devel)", which tells us nothing.
	if version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	var revision, vcsTime string
	dirty := false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.time":
			vcsTime = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	// Only describe the working tree when the commit came from VCS data; a
	// commit supplied by the linker is authoritative and must not be edited.
	if commit == "none" && revision != "" {
		commit = revision
		if len(commit) > 12 {
			commit = commit[:12]
		}
		if dirty {
			commit += "-dirty"
		}
	}
	if date == "unknown" && vcsTime != "" {
		date = vcsTime
	}
	return version, commit, date
}

// UserAgent identifies pixa to the Pixabay API.
func UserAgent() string {
	v, _, _ := buildInfo()
	return "pixa/" + v + " (+https://github.com/fdddf/pixa)"
}

func newVersionCmd() *cobra.Command {
	var short bool
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			v, c, d := buildInfo()
			if short {
				fmt.Fprintln(cmd.OutOrStdout(), v)
				return nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "pixa %s\n", v)
			fmt.Fprintf(&b, "  commit  %s\n", c)
			fmt.Fprintf(&b, "  built   %s\n", d)
			fmt.Fprintf(&b, "  go      %s %s/%s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
			fmt.Fprint(cmd.OutOrStdout(), b.String())
			return nil
		},
	}
	cmd.Flags().BoolVar(&short, "short", false, "print just the version number")
	return cmd
}
