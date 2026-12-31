// Package api contains the wire types for the detube HTTP API.
package api

// StatusResponse is returned by the GET /api/v1/status endpoint.
type StatusResponse struct {
	Status    string `json:"status"`
	Service   string `json:"service"`
	Version   string `json:"version"`
	Timestamp string `json:"timestamp"`
}

// ErrorResponse is returned for failed requests.
type ErrorResponse struct {
	Status    int    `json:"status"`
	Error     string `json:"error"`
	Timestamp string `json:"timestamp"`
}
