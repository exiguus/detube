// Package humanize formats technical values for display.
package humanize

import (
	"fmt"
	"strings"
)

const (
	// unitStep is the factor between two size units (1024).
	unitStep = 1024
	// sizeLargeThreshold and sizeMediumThreshold select the decimal places
	// used by Bytes.
	sizeLargeThreshold  = 100
	sizeMediumThreshold = 10
)

// Bytes formats a byte count with the largest unit where the value is at
// least 1 (B, KiB, MiB, GiB, TiB), with trailing zeros trimmed: 107 yields
// "107 B", 777564088 yields "742 MiB", 6979176953 yields "6.5 GiB".
func Bytes(bytes float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	value := bytes
	unit := 0
	for value >= unitStep && unit < len(units)-1 {
		value /= unitStep
		unit++
	}
	var text string
	switch {
	case value >= sizeLargeThreshold:
		text = fmt.Sprintf("%.0f", value)
	case value >= sizeMediumThreshold:
		text = fmt.Sprintf("%.1f", value)
	default:
		text = fmt.Sprintf("%.2f", value)
	}
	// Trim trailing zeros only behind a decimal point: "6.50" -> "6.5",
	// but "150" must stay "150".
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text + " " + units[unit]
}
