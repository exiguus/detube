package api_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/api"
)

func TestStatusResponseJSON(t *testing.T) {
	t.Parallel()
	data, err := json.Marshal(api.StatusResponse{
		Status:    "ok",
		Service:   "detube",
		Version:   "0.1",
		Timestamp: "2026-12-31T12:00:00Z",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, want := range []string{`"status":"ok"`, `"service":"detube"`, `"version":"0.1"`, `"timestamp"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("json missing %s: %s", want, data)
		}
	}
}

func TestErrorResponseJSON(t *testing.T) {
	t.Parallel()
	data, err := json.Marshal(api.ErrorResponse{
		Status:    404,
		Error:     "not found",
		Timestamp: "2026-12-31T12:00:00Z",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"error":"not found"`) {
		t.Errorf("json = %s", data)
	}
}
