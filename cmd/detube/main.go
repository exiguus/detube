// Command detube is the executable entrypoint of the detube archiver.
package main

import (
	"os"

	"github.com/exiguus/detube/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
