package pocketcasts

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
)

// ContinueProgress returns unfinished offsets by normalized episode UUID.
// Unlike the general display parser, automatic playback must not infer queue
// membership or progress from arbitrary nested metadata.
func (s UpNextSnapshot) ContinueProgress() (map[string]int, error) {
	if s.ParseError != nil {
		return nil, s.ParseError
	}
	decoder := json.NewDecoder(bytes.NewReader(s.Raw))
	root, err := continueValue(decoder)
	if err != nil {
		return nil, err
	}
	entries, explicit := queueEntries(root)
	rows, ok := entries.([]any)
	if !explicit || !ok || len(rows) != len(s.Episodes) {
		return nil, ErrUnknownUpNextShape
	}
	byID := make(map[string]continueState, len(rows))
	for _, ep := range s.Episodes {
		byID[strings.ToLower(strings.TrimSpace(ep.UUID))] = continueState{}
	}
	groups := [][]any{rows}
	envelope, _ := root.(map[string]any)
	nested, _ := envelope["up_next"].(map[string]any)
	if _, both := envelope["episodes"]; both && nested != nil {
		return nil, ErrUnknownUpNextShape
	}
	for _, obj := range []map[string]any{envelope, nested} {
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
			id := strings.ToLower(strings.TrimSpace(episodeID(obj)))
			if id == "" {
				return nil, ErrUnknownUpNextShape
			}
			for _, key := range []string{"uuid", "episodeUuid", "episode_uuid"} {
				if obj[key] != nil && !strings.EqualFold(strings.TrimSpace(episodeField(obj, key)), id) {
					return nil, ErrUnknownUpNextShape
				}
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
	progress := make(map[string]int)
	for id, st := range byID {
		if st.offset >= 1 && (st.status == 0 || st.status == 2) && (st.duration == 0 || st.offset < st.duration) {
			progress[id] = int(st.offset)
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

// The snapshot parser validates the JSON document. Read its tokens again only
// for automatic playback, where last-key-wins could discard a reset or another
// episode. Decoder.Token compares decoded keys, including escaped spellings.
func continueValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		obj := make(map[string]any)
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return nil, ErrUnknownUpNextShape
			}
			if _, exists := obj[name]; exists {
				return nil, errors.New("duplicate field in Up Next response")
			}
			obj[name], err = continueValue(dec)
			if err != nil {
				return nil, err
			}
		}
		_, err = dec.Token()
		return obj, err
	case json.Delim('['):
		var rows []any
		for dec.More() {
			value, err := continueValue(dec)
			if err != nil {
				return nil, err
			}
			rows = append(rows, value)
		}
		_, err = dec.Token()
		return rows, err
	default:
		return token, nil
	}
}
