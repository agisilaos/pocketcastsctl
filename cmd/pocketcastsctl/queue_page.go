package main

import (
	"flag"
	"fmt"
	"iter"
	"strconv"
	"strings"
	"time"

	"pocketcastsctl/internal/pocketcasts"
)

type listingFilters struct {
	since, before                  *time.Time
	occurrence, publication, audio string
	search, show                   string
	limit, offset                  int
	unplayed, inProgress           bool
}

func (f *listingFilters) register(fs *flag.FlagSet) {
	date := func(name, usage string, dest **time.Time) {
		fs.Func(name, usage, func(raw string) error {
			day, err := time.Parse(time.DateOnly, raw)
			if err != nil {
				return fmt.Errorf("use a UTC date in YYYY-MM-DD format")
			}
			*dest = &day
			return nil
		})
	}
	date("since", "include episodes published on or after this UTC date (YYYY-MM-DD)", &f.since)
	date("before", "include episodes published before this UTC date (YYYY-MM-DD)", &f.before)
	registerChoice(fs, "occurrence", &f.occurrence, occurrenceChoices, "filter using the full queue")
	registerChoice(fs, "publication", &f.publication, publicationChoices, "filter by publication date quality")
	registerChoice(fs, "audio", &f.audio, audioChoices, "filter by audio URL presence without fetching it")
	fs.IntVar(&f.offset, "offset", 0, "skip this many matches before applying the limit")
	fs.Func("show-id", "match the full podcast UUID, ignoring case", func(value string) error {
		f.show = strings.TrimSpace(value)
		if f.show == "" {
			return fmt.Errorf("provide a nonempty podcast UUID")
		}
		return nil
	})
	fs.BoolVar(&f.unplayed, "unplayed", false, "only episodes without saved progress")
	fs.BoolVar(&f.inProgress, "in-progress", false, "only episodes with saved progress")
	fs.IntVar(&f.limit, "limit", 0, "limit matches after filtering (zero or negative means unlimited)")
	fs.StringVar(&f.search, "search", "", "match a title substring, keeping original Up Next positions in numbered output")
}

func (f listingFilters) validate() error {
	if f.since != nil && f.before != nil && !f.since.Before(*f.before) {
		return fmt.Errorf("--since must be earlier than --before")
	}
	if (f.since != nil || f.before != nil) && f.publication != "" && f.publication != "dated" {
		return fmt.Errorf("date bounds require dated episodes, omit --publication %s", f.publication)
	}
	if f.offset < 0 {
		return fmt.Errorf("--offset must be nonnegative")
	}
	if f.unplayed && f.inProgress {
		return fmt.Errorf("choose either --unplayed or --in-progress")
	}
	return nil
}

func (f listingFilters) page(snapshot pocketcasts.UpNextSnapshot) queuePage {
	base := episodeFilter(snapshot, f.search, f.show, f.unplayed, f.inProgress)
	if !f.hasMetadataFilters() {
		return newQueuePage(len(snapshot.Episodes), f.offset, f.limit, base)
	}
	var spans map[string]occurrenceSpan
	if f.occurrence != "" {
		spans, _ = queueFrequencies(snapshot.Episodes, []string{"occurrences"})
	}
	return newQueuePage(len(snapshot.Episodes), f.offset, f.limit, func(i int) bool {
		if base != nil && !base(i) {
			return false
		}
		ep := &snapshot.Episodes[i]
		if f.audio != "" && (strings.TrimSpace(ep.URL) != "") != (f.audio == "present") {
			return false
		}
		if spans != nil && !spans[ep.EpisodeKey()].matches(i+1, f.occurrence) {
			return false
		}
		if f.since == nil && f.before == nil && f.publication == "" {
			return true
		}
		date, state, _ := publicationDate(ep.Published)
		if f.publication != "" && f.publication != state {
			return false
		}
		if state != "dated" {
			return f.since == nil && f.before == nil
		}
		return (f.since == nil || !date.Before(*f.since)) && (f.before == nil || date.Before(*f.before))
	})
}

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
