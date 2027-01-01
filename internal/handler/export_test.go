package handler

// This file exposes internals to the external test package only.

func ContentTypeFor(path string) string {
	return contentTypeFor(path)
}
