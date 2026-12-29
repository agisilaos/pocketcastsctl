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
		shows[i] = cmp.Or(names[ep.PodcastKey()], "Unknown podcast")
		showWidth = max(showWidth, uniseg.StringWidth(shows[i]))
		if !wide {
			continue
		}
		size := uniseg.StringWidth(row.id)
		if strings.TrimSpace(ep.Published) != "" {
			size += 12
		}
		metaWidth = max(metaWidth, size)
	}
	if wide {
		// Leave at least 60% of the shared text area for episode titles.
		showWidth = min(showWidth, (room-metaWidth-4)*2/5)
	}
	for i, row := range rows {
		ep := row.Episode
		prefix := fmt.Sprintf("%*d. ", indexWidth, row.QueueIndex+1)
		title := queueText(ep.Title, "(untitled)")
		show := shows[i]
		short := row.id
		meta := short
		if date := queueText(ep.Published, ""); date != "" {
			meta += "  " + queueFit(queueDate(date), 10)
		}
		if wide {
			fmt.Fprintln(cli.stdout, prefix+queueColumn(show, showWidth)+"  "+queueColumn(title, room-showWidth-4-metaWidth)+"  "+meta)
			continue
		}
		fmt.Fprintln(cli.stdout, prefix+queueFit(title, room))
		metaCells := uniseg.StringWidth(meta)
		if room < metaCells+10 {
			meta = short
			metaCells = uniseg.StringWidth(short)
		}
		var line string
		if meta == "" || room < metaCells+10 {
			line = queueFit(show, room)
		} else {
			line = queueColumn(show, min(showWidth, room-2-metaCells)) + "  " + meta
		}
		fmt.Fprintln(cli.stdout, strings.Repeat(" ", len(prefix))+line)
	}
}

func queueText(s, fallback string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
	if s == "" {
		return fallback
	}
	return s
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
