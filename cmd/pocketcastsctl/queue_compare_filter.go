package main

import (
	"cmp"
	"slices"
)

var comparisonKinds = []string{"all", "added", "removed", "retained", "new-episode", "lost-episode", "extra-copy", "lost-copy", "earlier", "later", "stationary", "reordered", "displaced", "changed", "unchanged", "metadata", "title", "audio-url", "show", "published", "audio-gained", "audio-lost", "date-fixed", "date-lost"}
var comparisonSorts = []string{"current", "baseline", "shift", "rank", "copies"}

type comparisonFilter struct {
	kind, sortBy, show      string
	minShift, offset, limit int
}

func magnitude(value *int) int {
	if value == nil {
		return -1
	}
	return max(*value, -*value)
}

func (f comparisonFilter) matches(r occurrenceChange, a, b *exportEntry) bool {
	if f.show != "" && (a == nil || a.episode.PodcastKey() != f.show) && (b == nil || b.episode.PodcastKey() != f.show) {
		return false
	}
	if f.minShift > 0 && magnitude(r.Shift) < f.minShift {
		return false
	}
	switch f.kind {
	case "all":
		return true
	case "added", "removed", "retained":
		return r.State == f.kind
	case "new-episode":
		return r.OldCopies == 0
	case "lost-episode":
		return r.NewCopies == 0
	case "extra-copy":
		return r.State == "added" && r.Copy > 1
	case "lost-copy":
		return r.State == "removed" && r.Copy > 1
	case "changed", "unchanged":
		changed := r.State != "retained" || *r.Shift != 0 || *r.RankShift != 0 || len(r.Changes) > 0
		return changed == (f.kind == "changed")
	}
	if r.State != "retained" {
		return false
	}
	switch f.kind {
	case "earlier":
		return *r.Shift < 0
	case "later":
		return *r.Shift > 0
	case "stationary":
		return *r.Shift == 0
	case "reordered":
		return *r.RankShift != 0
	case "displaced":
		return *r.Shift != 0 && *r.RankShift == 0
	case "metadata":
		return len(r.Changes) > 0
	case "audio-gained":
		return !*r.OldAudio && *r.NewAudio
	case "audio-lost":
		return *r.OldAudio && !*r.NewAudio
	case "date-fixed":
		return r.OldPublication != "dated" && r.NewPublication == "dated"
	case "date-lost":
		return r.OldPublication == "dated" && r.NewPublication != "dated"
	default:
		return slices.Contains(r.Changes, f.kind)
	}
}

func (f comparisonFilter) sortRows(rows []occurrenceChange) {
	if f.sortBy == "current" {
		return
	}
	slices.SortStableFunc(rows, func(a, b occurrenceChange) int {
		switch f.sortBy {
		case "baseline":
			if a.OldPosition == nil {
				if b.OldPosition == nil {
					return 0
				}
				return 1
			}
			if b.OldPosition == nil {
				return -1
			}
			return cmp.Compare(*a.OldPosition, *b.OldPosition)
		case "shift":
			return cmp.Compare(magnitude(b.Shift), magnitude(a.Shift))
		case "rank":
			return cmp.Compare(magnitude(b.RankShift), magnitude(a.RankShift))
		case "copies":
			return cmp.Compare(magnitude(&b.CopyDelta), magnitude(&a.CopyDelta))
		default:
			return 0
		}
	})
}
