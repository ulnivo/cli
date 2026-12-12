// Package progress formats sizes and times and draws the transfer progress line.
package progress

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

var byteUnits = []string{"B", "KiB", "MiB", "GiB", "TiB"}

// Bytes writes a size like "12.3 MiB".
func Bytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v, unit := float64(n), 0
	for v >= 1024 && unit < len(byteUnits)-1 {
		v /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", v, byteUnits[unit])
}

// Duration writes a short time like "5s", "1m05s" or "2h03m".
func Duration(d time.Duration) string {
	s := int64((d + 500*time.Millisecond) / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	default:
		return fmt.Sprintf("%dh%02dm", s/3600, s%3600/60)
	}
}

// Printable replaces control and direction-changing characters, so a file name written by someone else
// cannot move the cursor or hide text in the terminal.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '?'
		}
		return r
	}, s)
}

// Shorten cuts s to at most max characters, ending with "..." when it was longer.
func Shorten(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}
