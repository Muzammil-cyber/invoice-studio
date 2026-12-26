package backup

import (
	"fmt"
	"strings"
	"time"

	"github.com/riverqueue/river"
)

// ParseSchedule turns BACKUP_SCHEDULE into a schedule. It returns nil for "off".
// Accepted: off, hourly, daily (02:00 UTC), weekly (Sunday 02:00 UTC), or a Go
// duration of at least a minute such as 12h.
func ParseSchedule(s string) (river.PeriodicSchedule, error) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case "", "off", "never", "none":
		return nil, nil
	case "hourly", "daily", "weekly":
		return calendar(v), nil
	default:
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Minute {
			return nil, fmt.Errorf("BACKUP_SCHEDULE %q: use off, hourly, daily, weekly or a duration of at least 1m such as 12h", s)
		}
		return river.PeriodicInterval(d), nil
	}
}

type calendar string

// Next returns the first scheduled time after t.
func (c calendar) Next(t time.Time) time.Time {
	t = t.UTC()
	if c == "hourly" {
		return t.Truncate(time.Hour).Add(time.Hour)
	}
	n := time.Date(t.Year(), t.Month(), t.Day(), 2, 0, 0, 0, time.UTC)
	for !n.After(t) || (c == "weekly" && n.Weekday() != time.Sunday) {
		n = n.AddDate(0, 0, 1)
	}
	return n
}
