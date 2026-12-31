package main

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rivo/uniseg"

	"pocketcastsctl/internal/pocketcasts"
)

func queueHeading(shown, total, width int) string {
	count := strconv.Itoa(total)
	if shown < total {
		count = strconv.Itoa(shown) + " of " + count
	}
	label := "episodes"
	if total == 1 {
		label = "episode"
	}
	heading := "Up Next · " + count
	if uniseg.StringWidth(heading)+1+len(label) <= width {
		return heading + " " + label
	}
	return queueFit(heading, width)
}

func (cli commandHost) printTerminalQueue(episodes []pocketcasts.UpNextEpisode, positions []int, names map[string]string, width int) {
	style := cli.terminalStyle()
	now := time.Now()
	indexWidth := max(2, len(strconv.Itoa(positions[len(positions)-1]+1)))
	indent := strings.Repeat(" ", indexWidth+2)
	room := width - len(indent)
	for i, pos := range positions {
		ep := &episodes[pos]
		title := queueFit(queueText(ep.Title, "(untitled)"), room)
		show := cmp.Or(names[ep.PodcastKey()], "Unknown podcast")
		date := terminalPublicationDate(ep.Published, now)
		var meta string
		if available := room - len(date) - 3; date != "" && available >= 8 {
			meta = queueFit(show, available) + " · " + date
		} else {
			meta = queueFit(show, room)
		}
		if i > 0 {
			if _, err := fmt.Fprintln(cli.stdout); err != nil {
				return
			}
		}
		line := fmt.Sprintf("%*d. %s", indexWidth, pos+1, title)
		if _, err := fmt.Fprintf(cli.stdout, "%s\n%s%s\n", style.bold(line), indent, style.dim(meta)); err != nil {
			return
		}
	}
}

// Compare calendar days, including across daylight saving and year boundaries.
func terminalPublicationDate(raw string, now time.Time) string {
	date, state, dateOnly := publicationDate(raw)
	if state != "dated" {
		return ""
	}
	if !dateOnly {
		date = date.In(now.Location())
	}
	year, month, day := now.Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	y, m, d := date.Date()
	days := int(today.Sub(time.Date(y, m, d, 0, 0, 0, 0, time.UTC)) / (24 * time.Hour))
	switch days {
	case 0:
		return "Today"
	case 1:
		return "Yesterday"
	case 2, 3, 4, 5, 6:
		return strconv.Itoa(days) + " days ago"
	}
	if y == year {
		return date.Format("Jan 2")
	}
	return date.Format("Jan 2, 2006")
}

func queueText(s, fallback string) string {
	s = collapseFields(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) })
	if s == "" {
		return fallback
	}
	return s
}

func printableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// Track the last complete cluster that leaves room for an ellipsis.
// An exact fit needs no ellipsis, even with trailing zero-width clusters.
func queueFit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	// Inspect at most one extra byte. If the next character is not
	// ordinary ASCII it might extend the preceding grapheme.
	if len(s) <= width {
		if printableASCII(s) {
			return s
		}
	} else if printableASCII(s[:width+1]) {
		return s[:width-1] + "…"
	}
	end, cells := 0, 0
	rest, state := s, -1
	for len(rest) > 0 {
		var size int
		_, rest, size, state = uniseg.FirstGraphemeClusterInString(rest, state)
		cells += size
		if cells > width {
			return s[:end] + "…"
		}
		if cells < width {
			end = len(s) - len(rest)
		}
	}
	return s
}
