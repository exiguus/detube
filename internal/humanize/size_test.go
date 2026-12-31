package humanize_test

import (
	"testing"

	"github.com/exiguus/detube/internal/humanize"
)

func TestBytes(t *testing.T) {
	t.Parallel()
	const gib = 1024 * 1024 * 1024
	tests := []struct {
		input float64
		want  string
	}{
		{input: 0, want: "0 B"},
		{input: 107, want: "107 B"},
		{input: 777564088, want: "742 MiB"},
		{input: 6979176953, want: "6.5 GiB"},
		{input: 150 * gib, want: "150 GiB"},
		{input: 0.0000001 * gib, want: "107 B"},
	}
	for _, test := range tests {
		if got := humanize.Bytes(test.input); got != test.want {
			t.Errorf("Bytes(%f) = %q, want %q", test.input, got, test.want)
		}
	}
}
