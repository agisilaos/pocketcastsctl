package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const shortIDLength = 8

// Reordering uses only positions and IDs. A stale ID must never become
// a title search or silently select the first of several different IDs.
func selectEpisode(rows []queueOccurrence, selector string) (queueOccurrence, error) {
	row, found, err := resolveReference(rows, rows, strings.TrimSpace(selector))
	if err == nil && !found {
		err = fmt.Errorf("no episode matches %q", selector)
	}
	return row, err
}

func (row queueOccurrence) queueNumber() int { return row.QueueIndex + 1 }

type numberedRow interface{ queueNumber() int }

func queuePosition[T numberedRow](rows []T, n int) (T, bool) {
	for _, row := range rows {
		if row.queueNumber() == n {
			return row, true
		}
	}
	var zero T
	return zero, false
}

func resolveReference(queue, rows []queueOccurrence, sel string) (queueOccurrence, bool, error) {
	var zero queueOccurrence
	if index, ok := strings.CutPrefix(sel, "index:"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(index))
		if err == nil && n > 0 {
			if row, ok := queuePosition(rows, n); ok {
				return row, true, nil
			}
		}
		return zero, false, fmt.Errorf("no matching queue position %q", index)
	}
	value, byID := strings.CutPrefix(sel, "id:")
	value = strings.TrimSpace(value)
	if value == "" {
		return zero, false, errors.New("empty selector")
	}
	// Short numbers are legacy result positions. An eight-digit displayed
	// prefix must never become a position if its episode leaves the queue.
	var n int
	var numeric, digits bool
	if !byID && (value[0] >= '0' && value[0] <= '9' || value[0] == '+' || value[0] == '-') {
		var err error
		n, err = strconv.Atoi(value)
		numeric = err == nil
		digits = strings.Trim(value, "0123456789") == ""
	}
	numericID := digits && len(value) >= shortIDLength
	validIndex := numeric && n > 0 && n <= len(rows)
	if !byID && !numericID && (digits || numeric) {
		if !validIndex {
			return zero, false, fmt.Errorf("index out of range: %s (1..%d)", value, len(rows))
		}
		// Filtered listings print original positions. A bare result number
		// is unsafe when it also labels a different matching occurrence.
		result := rows[n-1]
		if len(rows) != len(queue) && result.QueueIndex+1 != n {
			if _, displayed := queuePosition(rows, n); displayed {
				return zero, false, fmt.Errorf("ambiguous selector %q: choose between queue positions index:%d (displayed) and index:%d (search result %d)", value, n, result.QueueIndex+1, n)
			}
		}
		return result, true, nil
	}

	// A title filter may hide a collision or the intended episode itself.
	match, found, err := matchID(queue, value)
	if err != nil {
		return zero, false, err
	}
	if found {
		if len(rows) != len(queue) {
			match, found, err = matchID(rows, strings.TrimSpace(match.Episode.UUID))
			if err != nil {
				return zero, false, err
			}
			if !found {
				return zero, false, fmt.Errorf("episode ID %q is outside the search results", value)
			}
		}
		if !byID && validIndex && match.QueueIndex != rows[n-1].QueueIndex {
			return zero, false, fmt.Errorf("ambiguous selector %q: use index:%d or id:%s", value, rows[n-1].QueueIndex+1, value)
		}
		return match, true, nil
	}
	if byID || numericID {
		return zero, false, fmt.Errorf("no episode matches ID %q", value)
	}
	return zero, false, nil
}

func matchID(rows []queueOccurrence, value string) (queueOccurrence, bool, error) {
	var match queueOccurrence
	prefix := strings.ToLower(value)
	found, ambiguous := false, false
	for _, row := range rows {
		id := strings.TrimSpace(row.Episode.UUID)
		if strings.EqualFold(id, value) {
			return row, true, nil
		}
		if ambiguous || !strings.HasPrefix(strings.ToLower(id), prefix) {
			continue
		}
		if !found {
			match, found = row, true
		} else if !strings.EqualFold(strings.TrimSpace(match.Episode.UUID), id) {
			ambiguous = true
		}
	}
	if ambiguous {
		return queueOccurrence{}, false, fmt.Errorf("ambiguous episode ID %q: use a longer ID or a queue position", value)
	}
	return match, found, nil
}

// Preserve the meaning of ID-shaped input even after a queue change.
func looksLikeID(s string) bool {
	const hex = "0123456789abcdefABCDEF"
	// UUID prefixes shorter than the first group cannot include a dash.
	if len(s) < shortIDLength {
		return strings.Trim(s, hex) == ""
	}
	return strings.Trim(s, hex+"-") == ""
}

// The second result reports whether we prompted, so Web Player
// commands can start a fresh operation deadline after the prompt.
func (cli commandHost) selectPlayback(queue, rows []queueOccurrence, selector string, dryRun bool) (queueOccurrence, bool, error) {
	sel := strings.TrimSpace(selector)
	title, explicit := strings.CutPrefix(sel, "title:")
	if !explicit {
		row, found, err := resolveReference(queue, rows, sel)
		if err != nil || found {
			return row, false, err
		}
		if looksLikeID(sel) {
			return queueOccurrence{}, false, fmt.Errorf("no episode matches ID %q; use title:%s to search titles", sel, sel)
		}
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return queueOccurrence{}, false, errors.New("empty title")
	}
	var matches []queueOccurrence
	for _, row := range rows {
		if strings.EqualFold(strings.TrimSpace(row.Episode.Title), title) {
			matches = append(matches, row)
		}
	}
	if len(matches) == 0 {
		matches = filterQueueOccurrences(rows, title)
	}
	switch len(matches) {
	case 0:
		return queueOccurrence{}, false, fmt.Errorf("no episode matches %q", title)
	case 1:
		return matches[0], false, nil
	}
	if !dryRun && cli.playbackTerminal() {
		chosen, err := promptTitle(matches, cli.stdin, cli.stderr)
		return chosen, true, err
	}
	positions := make([]string, min(len(matches), 8))
	for i := range positions {
		positions[i] = strconv.Itoa(matches[i].queueNumber())
	}
	if len(matches) > 8 {
		positions = append(positions, "...")
	}
	return queueOccurrence{}, false, fmt.Errorf("ambiguous title %q (queue positions %s): use a more specific title or full UUID", title, strings.Join(positions, ", "))
}

func promptTitle(matches []queueOccurrence, in io.Reader, dst io.Writer) (queueOccurrence, error) {
	out := &checkedWriter{dst: dst}
	for _, row := range matches {
		fmt.Fprintf(out, "%d. %q (%q)\n", row.QueueIndex+1, row.Episode.Title, row.Episode.UUID)
	}
	fmt.Fprint(out, "Queue position (blank to cancel): ")
	if out.err != nil {
		return queueOccurrence{}, fmt.Errorf("write title selection: %w", out.err)
	}
	return readQueuePosition(matches, bufio.NewReader(in))
}

var errInvalidPosition = errors.New("choose one of the displayed queue positions")

func readQueuePosition[T numberedRow](matches []T, in *bufio.Reader) (T, error) {
	var zero T
	line, err := in.ReadString('\n')
	if err == io.EOF || (err == nil && strings.TrimSpace(line) == "") {
		return zero, errPickerCanceled
	}
	if err != nil {
		return zero, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err == nil {
		if row, ok := queuePosition(matches, n); ok {
			return row, nil
		}
	}
	return zero, errInvalidPosition
}
