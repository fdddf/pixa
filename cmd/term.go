package cmd

import "github.com/charmbracelet/x/term"

// terminalSize reports the terminal dimensions for the given file descriptor.
func terminalSize(fd int) (width, height int, err error) {
	return term.GetSize(uintptr(fd))
}
