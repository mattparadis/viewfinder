// Package format holds the human-readable formatting shared by the page and the CLI.
package format

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Size formats bytes with decimal units, e.g. "1.4 GB".
func Size(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	if v >= 100 {
		return fmt.Sprintf("%.0f %cB", v, "kMGTP"[exp])
	}
	return fmt.Sprintf("%.1f %cB", v, "kMGTP"[exp])
}

// SizeIEC formats a limit with binary units, e.g. "1 GiB", matching how limits are given.
func SizeIEC(n int64) string {
	for _, u := range []struct {
		div  int64
		name string
	}{{1 << 30, "GiB"}, {1 << 20, "MiB"}, {1 << 10, "KiB"}} {
		if n >= u.div {
			v := float64(n) / float64(u.div)
			if n%u.div == 0 {
				return fmt.Sprintf("%d %s", n/u.div, u.name)
			}
			return fmt.Sprintf("%.1f %s", v, u.name)
		}
	}
	return fmt.Sprintf("%d B", n)
}

var sizeUnits = map[string]int64{
	"": 1, "b": 1,
	"k": 1 << 10, "kib": 1 << 10, "kb": 1000,
	"m": 1 << 20, "mib": 1 << 20, "mb": 1000 * 1000,
	"g": 1 << 30, "gib": 1 << 30, "gb": 1000 * 1000 * 1000,
}

// ParseSize reads sizes like "1GiB", "500MB", "1G" (K, M, G and KiB... are binary; KB, MB, GB decimal).
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	i := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	num, unit := s, ""
	if i >= 0 {
		num, unit = s[:i], strings.ToLower(strings.TrimSpace(s[i:]))
	}
	mult, ok := sizeUnits[unit]
	if !ok || num == "" {
		return 0, fmt.Errorf("dimensione non valida: %q (es. 1GiB, 500MB)", s)
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("dimensione non valida: %q", s)
	}
	return int64(v * float64(mult)), nil
}

// Ago formats how long ago t was, relative to now: "ora", "5 min fa", "3 h fa", "ieri", "4 g fa".
func Ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < 45*time.Second:
		return "ora"
	case d < time.Hour:
		return fmt.Sprintf("%d min fa", int(d.Round(time.Minute)/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h fa", int(d/time.Hour))
	case d < 48*time.Hour:
		return "ieri"
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d g fa", int(d/(24*time.Hour)))
	}
	return t.Local().Format("02/01/2006")
}

var (
	weekdays = [...]string{"dom", "lun", "mar", "mer", "gio", "ven", "sab"}
	months   = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}
)

// Day names the calendar day of t, in local time, for grouping a list:
// "oggi", "ieri", "lun 14 dic", or "14 dic 2025" for another year.
func Day(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	y, m, d := t.Date()
	ny, nm, nd := now.Date()
	today := time.Date(ny, nm, nd, 0, 0, 0, 0, time.Local)
	day := time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	switch {
	case day.Equal(today):
		return "oggi"
	case day.Equal(today.AddDate(0, 0, -1)):
		return "ieri"
	case y == ny:
		return fmt.Sprintf("%s %d %s", weekdays[t.Weekday()], d, months[m-1])
	}
	return fmt.Sprintf("%d %s %d", d, months[m-1], y)
}

// Clock formats a time in local time, e.g. "15/12/2026 14:32".
func Clock(t time.Time) string { return t.Local().Format("02/01/2006 15:04") }

// Duration formats a retention period: whole days as "7 giorni", otherwise Go's notation.
func Duration(d time.Duration) string {
	if d <= 0 {
		return "disattivata"
	}
	if d%(24*time.Hour) == 0 {
		days := int(d / (24 * time.Hour))
		if days == 1 {
			return "1 giorno"
		}
		return fmt.Sprintf("%d giorni", days)
	}
	return d.String()
}
