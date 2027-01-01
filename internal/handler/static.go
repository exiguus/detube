package handler

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

const indexFileName = "index.html"

const placeholderPage = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>detube</title>
</head>
<body>
<h1>detube</h1>
<p>No static website has been generated yet.</p>
<p>Run <code>detube sitegen</code> (or the full <code>detube run</code>
pipeline) to generate it from the markdown data files.</p>
</body>
</html>
`

// RegisterStatic serves the generated site from siteDir at the root path,
// returning a placeholder page when no site has been generated yet.
func RegisterStatic(mux *http.ServeMux, siteDir string) {
	fileServer := http.FileServer(http.Dir(siteDir))
	mux.HandleFunc("/", func(writer http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/" {
			if _, err := os.Stat(filepath.Join(siteDir, indexFileName)); err != nil {
				writePlaceholder(writer)
				return
			}
		}
		fileServer.ServeHTTP(writer, req)
	})
}

func writePlaceholder(writer http.ResponseWriter) {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(writer, placeholderPage)
}
