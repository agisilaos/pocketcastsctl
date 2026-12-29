package main

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/rivo/uniseg"
)

type terminalQueueRow struct {
	queueOccurrence
	id string
}

func (cli commandHost) printTerminalQueue(rows []terminalQueueRow, names map[string]string, width int) {
	// Size columns from the visible list so filtered-out shows cannot take space.
	indexWidth := max(2, len(strconv.Itoa(rows[len(rows)-1].QueueIndex+1)))
	room := width - indexWidth - 2
	showWidth, metaWidth := 16, 0
	wide := width >= 90
	shows := make([]string, len(rows))
	for i, row := range rows {
		ep := row.Episode
		if len(names) > 0 {
			shows[i] = names[ep.PodcastKey()]
		}
		shows[i] = cmp.Or(shows[i], "Unknown podcast")
		if i == 0 || shows[i] != shows[i-1] {
			showWidth = max(showWidth, queueWidth(shows[i]))
		}
		if !wide {
			continue
		}
		size := queueWidth(row.id)
		if strings.TrimSpace(ep.Published) != "" {
			size += 12
		}
		metaWidth = max(metaWidth, size)
	}
	if wide {
		// Leave at least 60% of the shared text area for episode titles.
		showWidth = min(showWidth, (room-metaWidth-4)*2/5)
	}
	indent := strings.Repeat(" ", indexWidth+2)
	for i, row := range rows {
		ep := row.Episode
		number := strconv.Itoa(row.queueNumber())
		prefix := indent[:max(0, indexWidth-len(number))] + number + ". "
		title := queueText(ep.Title, "(untitled)")
		show := shows[i]
		short := row.id
		if !wide {
			fmt.Fprintln(cli.stdout, prefix+queueFit(title, room))
			if room < 10 {
				fmt.Fprintln(cli.stdout, indent+queueFit(show, room))
				continue
			}
		}
		meta := short
		if date := queueText(ep.Published, ""); date != "" {
			meta += "  " + queueFit(queueDate(date), 10)
		}
		if wide {
			fmt.Fprintln(cli.stdout, prefix+queueColumn(show, showWidth)+"  "+queueColumn(title, room-showWidth-4-metaWidth)+"  "+meta)
			continue
		}
		metaCells := queueWidth(meta)
		if meta != short && room < metaCells+10 {
			meta = short
			metaCells = queueWidth(short)
		}
		var line string
		if meta == "" || room < metaCells+10 {
			line = queueFit(show, room)
		} else {
			line = queueColumn(show, min(showWidth, room-2-metaCells)) + "  " + meta
		}
		fmt.Fprintln(cli.stdout, indent+line)
	}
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

func queueWidth(s string) int {
	if printableASCII(s) {
		return len(s)
	}
	return uniseg.StringWidth(s)
}

func queueColumn(s string, width int) string {
	text, cells := fitQueueCells(s, width)
	return text + strings.Repeat(" ", max(0, width-cells))
}

func queueFit(s string, width int) string {
	text, _ := fitQueueCells(s, width)
	return text
}

// Track the last complete cluster that leaves room for an ellipsis.
// An exact fit needs no ellipsis, even with trailing zero-width clusters.
func fitQueueCells(s string, width int) (string, int) {
	if width <= 0 {
		return "", 0
	}
	// Inspect at most one extra byte. If the next character is not
	// ordinary ASCII it might extend the preceding grapheme.
	if len(s) <= width {
		if printableASCII(s) {
			return s, len(s)
		}
	} else if printableASCII(s[:width+1]) {
		return s[:width-1] + "…", width
	}
	end, kept, cells := 0, 0, 0
	rest, state := s, -1
	for len(rest) > 0 {
		var size int
		_, rest, size, state = uniseg.FirstGraphemeClusterInString(rest, state)
		cells += size
		if cells > width {
			return s[:end] + "…", kept + 1
		}
		if cells < width {
			end, kept = len(s)-len(rest), cells
		}
	}
	return s, cells
}
