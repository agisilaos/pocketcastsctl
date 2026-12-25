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

func printTerminalQueue(rows []terminalQueueRow, names map[string]string, width int) {
	// Size columns from the visible list so filtered-out shows cannot take space.
	indexWidth := max(2, len(strconv.Itoa(rows[len(rows)-1].QueueIndex+1)))
	room := width - indexWidth - 2
	showWidth, metaWidth := 16, 0
	shows := make([]string, len(rows))
	for i, row := range rows {
		ep := row.Episode
		shows[i] = cmp.Or(names[ep.PodcastKey()], "Unknown podcast")
		showWidth = max(showWidth, uniseg.StringWidth(shows[i]))
		size := uniseg.StringWidth(row.id)
		if strings.TrimSpace(ep.Published) != "" {
			size += 12
		}
		metaWidth = max(metaWidth, size)
	}
	wide := width >= 90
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
			runes := []rune(date)
			meta += "  " + queueFit(string(runes[:min(10, len(runes))]), 10)
		}
		if wide {
			fmt.Println(prefix + queueColumn(show, showWidth) + "  " + queueColumn(title, room-showWidth-4-metaWidth) + "  " + meta)
			continue
		}
		fmt.Println(prefix + queueFit(title, room))
		if room < uniseg.StringWidth(meta)+10 {
			meta = short
		}
		if room < uniseg.StringWidth(short)+10 {
			meta = ""
		}
		line := queueFit(show, room)
		if meta != "" {
			line = queueColumn(show, min(showWidth, room-2-uniseg.StringWidth(meta))) + "  " + meta
		}
		fmt.Println(strings.Repeat(" ", len(prefix)) + line)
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
	s = queueFit(s, width)
	return s + strings.Repeat(" ", max(0, width-uniseg.StringWidth(s)))
}

func queueFit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if uniseg.StringWidth(s) <= width {
		return s
	}
	g := uniseg.NewGraphemes(s)
	end := 0
	for g.Next() {
		width -= g.Width()
		if width < 1 {
			break
		}
		_, end = g.Positions()
	}
	return s[:end] + "…"
}
