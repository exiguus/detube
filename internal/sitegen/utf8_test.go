package sitegen_test

import (
	"testing"
	"unicode/utf8"

	"github.com/exiguus/detube/internal/sitegen"
)

func TestShortDatePreservesUTF8(t *testing.T) {
	t.Parallel()
	got := sitegen.ShortDate("123456789éX")
	if got != "123456789é" {
		t.Fatalf("ShortDate = %q, want %q", got, "123456789é")
	}
	if !utf8.ValidString(got) {
		t.Fatalf("ShortDate returned invalid UTF-8: %q", got)
	}
}
