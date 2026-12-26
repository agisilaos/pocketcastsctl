package pocketcasts

import (
	"errors"
	"math"
)

// SavedProgress contains the saved position and optional duration in seconds.
type SavedProgress struct {
	Offset   float64
	Duration float64
}

// WholeSeconds preserves the playback and compact output contracts.
func (p SavedProgress) WholeSeconds() int { return int(p.Offset) }

// ContinueProgress returns unfinished offsets by normalized episode UUID.
// Unlike the general display parser, automatic playback must not infer queue
// membership or progress from arbitrary nested metadata.
func (s UpNextSnapshot) ContinueProgress() (map[string]SavedProgress, error) {
	queue, err := s.checkedQueue()
	if err != nil {
		return nil, err
	}
	rows := queue.rows
	byID := make(map[string]continueState, len(rows))
	for _, ep := range s.Episodes {
		byID[ep.EpisodeKey()] = continueState{}
	}
	groups := [][]any{rows}
	for _, obj := range []map[string]any{queue.envelope, queue.nested} {
		if raw, exists := obj["episodeSync"]; exists && raw != nil {
			sync, ok := raw.([]any)
			if !ok {
				return nil, ErrUnknownUpNextShape
			}
			groups = append(groups, sync)
		}
	}

	for _, group := range groups {
		for _, item := range group {
			obj, _ := item.(map[string]any)
			id := checkedEpisodeID(obj)
			if id == "" {
				return nil, ErrUnknownUpNextShape
			}
			st, member := byID[id]
			if !member {
				continue
			}
			if !st.merge(obj) {
				return nil, errors.New("invalid or conflicting saved progress in Up Next")
			}
			byID[id] = st
		}
	}
	progress := make(map[string]SavedProgress)
	for id, st := range byID {
		if st.offset >= 1 && (st.status == 0 || st.status == 2) && (st.duration == 0 || st.offset < st.duration) {
			progress[id] = SavedProgress{Offset: st.offset, Duration: st.duration}
		}
	}
	return progress, nil
}

type continueState struct {
	offset, duration float64
	known            bool
	status           float64
}

func (st *continueState) merge(obj map[string]any) bool {
	if v := obj["duration"]; v != nil {
		duration, ok := v.(float64)
		if !ok || duration < 0 {
			return false
		}
		if duration > 0 && st.duration > 0 && st.duration != duration {
			return false
		}
		if duration > 0 {
			st.duration = duration
		}
	}
	// Pocket Casts playingStatus 2 means in progress. Web sync often omits it.
	if v := obj["playingStatus"]; v != nil {
		status, ok := v.(float64)
		if !ok || (status != 1 && status != 2 && status != 3) || (st.status != 0 && st.status != status) {
			return false
		}
		st.status = status
	}
	// A generic position can be a queue rank, not listening time.
	for _, key := range []string{"playedUpTo", "played_up_to", "playedTo"} {
		if obj[key] == nil {
			continue
		}
		n, ok := obj[key].(float64)
		if !ok || n < 0 || n > math.MaxInt32 || st.known && n != st.offset {
			return false
		}
		st.offset, st.known = n, true
	}

	return true
}
