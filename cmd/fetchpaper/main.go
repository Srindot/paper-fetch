// Command fetchpaper files research papers into the project you are working on.
package main

import (
	"os"

	"github.com/srindot/paper-fetch/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
