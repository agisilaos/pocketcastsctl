package main

import (
	"fmt"

	"strings"
	"time"
)

var occurrenceChoices = []string{"unique", "duplicate", "first", "repeat", "last"}
var publicationChoices = []string{"dated", "missing", "invalid"}
var audioChoices = []string{"present", "missing"}

func (f listingFilters) hasMetadataFilters() bool {
	return f.since != nil || f.before != nil || f.occurrence != "" || f.publication != "" || f.audio != ""
}

func (s occurrenceSpan) matches(position int, choice string) bool {
	switch choice {
	case "unique":
		return s.count == 1
	case "duplicate":
		return s.count > 1
	case "first":
		return position == s.first
	case "repeat":
		return position > s.first
	case "last":
		return position == s.last
	}
	return false
}

func publicationDate(raw string) (time.Time, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, "missing", false
	}
	layout := time.RFC3339
	if len(raw) == len(time.DateOnly) {
		layout = time.DateOnly
	}
	t, err := time.Parse(layout, raw)
	if err != nil {
		return time.Time{}, "invalid", false
	}
	// time.Parse also accepts a one-digit hour, a comma before fractional
	// seconds and offsets with hour 24 or minute 60.
	if layout == time.RFC3339 {
		if raw[12] == ':' || strings.Contains(raw, ",") {
			return time.Time{}, "invalid", false
		}
		if !strings.HasSuffix(raw, "Z") {
			zone := raw[len(raw)-6:]
			if zone[1:3] > "23" || zone[4:] > "59" {
				return time.Time{}, "invalid", false
			}
		}
	}
	return t.UTC(), "dated", layout == time.DateOnly
}

var periodChoices = []string{"month", "year", "quarter", "week", "day", "weekday", "hour"}

func publicationPeriod(date time.Time, period string, dateOnly bool) string {
	switch period {
	case "year":
		return date.Format("2006")
	case "quarter":
		return fmt.Sprintf("%04d-Q%d", date.Year(), (date.Month()-1)/3+1)
	case "month":
		return date.Format("2006-01")
	case "week":
		year, week := date.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week)
	case "day":
		return date.Format(time.DateOnly)
	case "weekday":
		return date.Weekday().String()
	case "hour":
		if !dateOnly {
			return date.Format("15")
		}
	}
	return ""
}
