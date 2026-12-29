package main

import (
	"iter"
	"strconv"
	"strings"

	"pocketcastsctl/internal/pocketcasts"
)

// A page skips matches, not queue positions. A nil predicate lets us
// slice directly without walking the skipped rows.
type queuePage struct {
	total, offset, size int
	match               func(int) bool
}

func newQueuePage(n, offset, limit int, match func(int) bool) queuePage {
	offset = min(n, offset)
	return queuePage{total: n, offset: offset, size: limitedCount(n-offset, limit), match: match}
}

func (p queuePage) indices() iter.Seq[int] {
	return func(yield func(int) bool) {
		start, skip, left := 0, p.offset, p.size
		if p.match == nil {
			start, skip = p.offset, 0
		}
		if left == 0 {
			return
		}
		for i := start; i < p.total; i++ {
			if p.match != nil && !p.match(i) {
				continue
			}
			if skip > 0 {
				skip--
				continue
			}
			left--
			if !yield(i) || left == 0 {
				return
			}
		}
	}
}

func (p queuePage) capacity() int {
	if p.match == nil {
		return p.size
	}
	return min(p.size, 32)
}

// Borrow contiguous pages. Return a non-nil empty slice so JSON listings
// can encode [] even when the source snapshot has no episode slice.
func pageValues[T any](items []T, p queuePage) []T {
	if p.match == nil && items != nil {
		return items[p.offset : p.offset+p.size]
	}
	matches := make([]T, 0, p.capacity())
	for i := range p.indices() {
		matches = append(matches, items[i])
	}
	return matches
}

func (cli commandHost) printPageCount(command string, p queuePage) int {
	count := p.size
	if p.match != nil {
		count = 0
		for range p.indices() {
			count++
		}
	}
	return cli.outputStatus(command, cli.writeLine(strconv.Itoa(count)))
}

func episodeFilter(snapshot pocketcasts.UpNextSnapshot, search, show string, unplayed, inProgress bool) func(int) bool {
	title := foldTitle(strings.TrimSpace(search))
	show = strings.ToLower(strings.TrimSpace(show))
	if len(snapshot.Progress) == 0 {
		if inProgress {
			return func(int) bool { return false }
		}
		unplayed = false
	}
	if title == "" && show == "" && !inProgress && !unplayed {
		return nil
	}
	return func(i int) bool {
		ep := &snapshot.Episodes[i]
		if show != "" && ep.PodcastKey() != show {
			return false
		}
		if (unplayed || inProgress) && !matchesProgress(snapshot.Progress[ep.EpisodeKey()].State, unplayed, inProgress) {
			return false
		}
		return title == "" || containsTitle(ep.Title, title)
	}
}

func matchesProgress(state pocketcasts.ProgressState, unplayed, inProgress bool) bool {
	return (!unplayed || state == pocketcasts.ProgressMissing) && (!inProgress || state == pocketcasts.ProgressSaved)
}
