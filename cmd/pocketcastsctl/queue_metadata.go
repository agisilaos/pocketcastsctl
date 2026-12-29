package main

import (
	"flag"
	"fmt"
	"slices"
	"strings"
	"time"
)

var occurrenceChoices = []string{"unique", "duplicate", "first", "repeat", "last"}
var publicationChoices = []string{"dated", "missing", "invalid"}
var audioChoices = []string{"present", "missing"}

func queueChoice(fs *flag.FlagSet, name string, dst *string, choices []string, usage string) {
	options := strings.Join(choices, ", ")
	fs.Func(name, usage+" ("+options+")", func(v string) error {
		if !slices.Contains(choices, v) {
			return fmt.Errorf("choose %s from %s", name, options)
		}
		*dst = v
		return nil
	})
}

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

func publicationDate(raw string) (time.Time, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, "missing"
	}
	layout := time.RFC3339
	if len(raw) == len(time.DateOnly) {
		layout = time.DateOnly
	}
	t, err := time.Parse(layout, raw)
	if err != nil {
		return time.Time{}, "invalid"
	}
	return t.UTC(), "dated"
}
