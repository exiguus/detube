package handler

import (
	"net/http"
	"path/filepath"
	"strings"
)

// RegisterMedia serves the downloaded media files (videos, thumbnails,
// subtitles) below /media/ from the data directory. Range requests (video
// seeking) are supported by the file server. Content types are set
// explicitly: the runtime image may not ship /etc/mime.types, and browser
// video playback requires correct types.
func RegisterMedia(mux *http.ServeMux, mediaDir string) {
	fileServer := http.FileServer(http.Dir(mediaDir))
	mux.Handle("/media/", http.StripPrefix("/media/", http.HandlerFunc(
		func(writer http.ResponseWriter, req *http.Request) {
			if contentType := contentTypeFor(req.URL.Path); contentType != "" {
				// http.ServeContent keeps a pre-set Content-Type.
				writer.Header().Set("Content-Type", contentType)
			}
			fileServer.ServeHTTP(writer, req)
		},
	)))
}

// contentTypeFor returns the explicit Content-Type for the extension of
// path, or "" when the extension is unknown (the file server falls back to
// its own detection then).
func contentTypeFor(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".opus":
		return "audio/opus"
	case ".ogg", ".oga":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".flac":
		return "audio/flac"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".avif":
		return "image/avif"
	case ".vtt":
		return "text/vtt"
	case ".json":
		return "application/json"
	case ".txt", ".srt", ".description":
		return "text/plain; charset=utf-8"
	default:
		return ""
	}
}
