package pocketcasts

import (
	"fmt"
	"math"
)

// SavedProgress contains the saved position and optional duration in seconds.
type SavedProgress struct {
	Offset   float64
	Duration float64
}

// HasDuration treats an omitted or zero sync duration as unknown.
func (p SavedProgress) HasDuration() bool { return p.Duration > 0 }

// WholeSeconds preserves the playback and compact output contracts.
func (p SavedProgress) WholeSeconds() int { return int(p.Offset) }

// ProgressError identifies a queue entry without exposing its metadata.
type ProgressError struct {
	position int
	reason   string
}

func (e *ProgressError) Error() string {
	return fmt.Sprintf("%s for Up Next episode #%d.", e.reason, e.position)
}

// ContinueProgress returns unfinished offsets by normalized episode UUID.
// Unlike the general display parser, automatic playback must not infer queue
// membership or progress from arbitrary nested metadata.
func (s UpNextSnapshot) ContinueProgress() (map[string]SavedProgress, error) {
	points, err := s.ResumePoints()
	if err != nil {
		return nil, err
	}
	progress := make(map[string]SavedProgress)
	for id, p := range points {
		if p.WholeSeconds() > 0 {
			progress[id] = p.SavedProgress
		}
	}
	return progress, nil
}

// ResumePoint distinguishes missing progress from an explicit reset or end.
// Only an unfinished position or absent progress can use a device bookmark.
type ResumePoint struct {
	SavedProgress
	AllowBookmark bool
	Issue         *ProgressError
}

// ResumePoints checks all queue and episodeSync evidence before offering a start.
func (s UpNextSnapshot) ResumePoints() (map[string]ResumePoint, error) {
	return s.resumePoints(true)
}

func (s UpNextSnapshot) resumePoints(strict bool) (map[string]ResumePoint, error) {
	queue, err := s.checkedQueue()
	if err != nil {
		return nil, err
	}
	return queue.resumePoints(s.Episodes, strict)
}

// PlaybackQueue carries the evidence used to validate one playback selection.
// The direct reader already proved membership. For other shapes, pass the
// checked rows on to progress resolution instead of decoding them again.
type PlaybackQueue struct {
	snapshot UpNextSnapshot
	checked  checkedQueue
}

// ValidatePlayback checks membership before the user selects an episode.
// Progress remains optional for playback from the beginning.
func (s UpNextSnapshot) ValidatePlayback() (PlaybackQueue, error) {
	q, err := s.validateMembership()
	if err != nil {
		return PlaybackQueue{}, err
	}
	return PlaybackQueue{snapshot: s, checked: q}, nil
}

// Snapshot returns the read-only queue used for selection.
func (q PlaybackQueue) Snapshot() UpNextSnapshot { return q.snapshot }

// SelectionPoints keeps an episode-specific error with its queue row. A
// malformed envelope still prevents selection across the entire queue.
func (q PlaybackQueue) SelectionPoints() (map[string]ResumePoint, error) {
	s := q.snapshot
	// A decoded empty array has non-nil rows. Only the membership-only
	// path still needs to read strict progress from the response.
	if q.checked.rows == nil {
		return s.resumePoints(false)
	}
	if err := q.checked.checkEpisodes(s.Episodes); err != nil {
		return nil, err
	}
	return q.checked.resumePoints(s.Episodes, false)
}

func (queue checkedQueue) resumePoints(episodes []UpNextEpisode, strict bool) (map[string]ResumePoint, error) {
	rows := queue.rows
	groups := make([][]any, 1, 3)
	groups[0] = rows
	for _, obj := range []map[string]any{queue.envelope, queue.nested} {
		if raw, exists := obj["episodeSync"]; exists && raw != nil {
			sync, ok := raw.([]any)
			if !ok {
				return nil, ErrUnknownUpNextShape
			}
			groups = append(groups, sync)
		}
	}

	byID := make(map[string]continueState, len(rows))
	for groupIndex, group := range groups {
		for i, item := range group {
			obj, _ := item.(map[string]any)
			var id string
			if groupIndex == 0 {
				// checkedQueue already verified each row against this episode.
				id = episodes[i].EpisodeKey()
			} else {
				id = checkedEpisodeID(obj)
				if id == "" {
					return nil, ErrUnknownUpNextShape
				}
			}
			st, member := byID[id]
			if !member {
				if groupIndex != 0 {
					continue
				}
				st.position = i + 1
			}
			if reason := st.merge(obj); reason != "" {
				issue := &ProgressError{position: st.position, reason: reason}
				if strict {
					return nil, issue
				}
				if st.issue == nil {
					st.issue = issue
				}
			}
			byID[id] = st
		}
	}
	progress := make(map[string]ResumePoint, len(byID))
	for id, st := range byID {
		p := ResumePoint{SavedProgress: SavedProgress{Duration: st.Duration}}
		if st.issue != nil {
			p.Issue = st.issue
		} else if st.unfinished() {
			p.SavedProgress = st.SavedProgress
			p.AllowBookmark = true
		} else if !st.offsetKnown && st.status == statusOmitted {
			p.AllowBookmark = true
		}
		progress[id] = p
	}
	return progress, nil
}

// Keep the decoded JSON number until it has matched an exact wire value.
// An omitted playingStatus permits continuation. An explicit zero is invalid.
type playingStatus float64

const (
	statusOmitted    playingStatus = 0
	statusUnplayed   playingStatus = 1
	statusInProgress playingStatus = 2
	statusPlayed     playingStatus = 3
)

type continueState struct {
	issue *ProgressError
	SavedProgress
	position    int
	offsetKnown bool
	status      playingStatus
}

func (st continueState) unfinished() bool {
	return st.offsetKnown && st.Offset >= 1 &&
		(st.status == statusOmitted || st.status == statusInProgress) &&
		(!st.HasDuration() || st.Offset < st.Duration)
}

func (st *continueState) merge(obj map[string]any) string {
	if v := obj["duration"]; v != nil {
		duration, ok := v.(float64)
		if !ok || duration < 0 {
			return "invalid duration"
		}
		if duration > 0 && st.HasDuration() && st.Duration != duration {
			return "conflicting duration"
		}
		if duration > 0 {
			st.Duration = duration
		}
	}
	if v := obj["playingStatus"]; v != nil {
		number, ok := v.(float64)
		status := playingStatus(number)
		if !ok || (status != statusUnplayed && status != statusInProgress && status != statusPlayed) {
			return "unrecognized playback status"
		}
		if st.status != statusOmitted && st.status != status {
			return "conflicting playback statuses"
		}
		st.status = status
	}
	// A generic position can be a queue rank, not listening time.
	for _, key := range []string{"playedUpTo", "played_up_to", "playedTo"} {
		if obj[key] == nil {
			continue
		}
		n, ok := obj[key].(float64)
		if !ok || n < 0 || n > math.MaxInt32 {
			return "invalid saved position"
		}
		if st.offsetKnown && n != st.Offset {
			return "conflicting saved positions"
		}
		st.Offset, st.offsetKnown = n, true
	}

	return ""
}
