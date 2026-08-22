// Command pixa searches Pixabay and downloads images and videos, either
// through an interactive browser or non-interactively for scripts.
package main

import (
	"os"

	"github.com/fdddf/pixa/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
