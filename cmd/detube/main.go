// Command detube is the executable entrypoint of the detube archiver: a
// personal YouTube archiver that downloads channels and single videos with
// yt-dlp and generates a static website to watch them locally.
package main

import (
	"os"

	"github.com/exiguus/detube/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
