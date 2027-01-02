package pocketcasts

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// The direct reader or a cache fill checked the ordered UUIDs.
// Retain those identities independently of the caller's episode slice.
type queueMembership struct {
	ids []string
}

func validatedMembership(episodes []UpNextEpisode) *queueMembership {
	ids := make([]string, len(episodes))
	for i, ep := range episodes {
		ids[i] = ep.UUID
	}
	return &queueMembership{ids: ids}
}

// RequireCompleteQueue checks the response before presenting positions or
// selecting an episode. Only continue requires strict progress validation.
func (s UpNextSnapshot) RequireCompleteQueue() error {
	_, err := s.validateMembership()
	return err
}

func (s UpNextSnapshot) validateMembership() (checkedQueue, error) {
	if s.validated == nil {
		return s.checkedQueue()
	}
	if s.ParseError != nil {
		return checkedQueue{}, s.ParseError
	}
	ids := s.validated.ids
	if len(ids) != len(s.Episodes) {
		return checkedQueue{}, ErrIncompleteQueue
	}
	for i, id := range ids {
		if s.Episodes[i].UUID != id {
			return checkedQueue{}, ErrIncompleteQueue
		}
	}
	return checkedQueue{}, nil
}

// ListingDiagnostic preserves the legacy inspection fallback for malformed
// JSON and unknown envelopes. A parse error can also mean the last of two
// competing queues was invalid. Never pretty-print away those conflicts.
func (s UpNextSnapshot) ListingDiagnostic() ([]byte, bool) {
	if s.ParseError == nil || errors.Is(s.ParseError, ErrIncompleteQueue) {
		return nil, false
	}
	if !json.Valid(s.raw) {
		return bytes.Clone(s.raw), true
	}
	dec := json.NewDecoder(bytes.NewReader(s.raw))
	dec.UseNumber()
	root, err := uniqueQueueValue(dec)
	if err != nil {
		return nil, false
	}
	if _, recognized := queueEntries(root); recognized {
		return nil, false
	}
	data, err := json.MarshalIndent(root, "", "  ")
	return data, err == nil
}

type checkedQueue struct {
	rows             []any
	envelope, nested map[string]any
}

func (s UpNextSnapshot) checkedQueue() (checkedQueue, error) {
	if s.ParseError != nil {
		return checkedQueue{}, s.ParseError
	}
	root, err := uniqueQueueValue(json.NewDecoder(bytes.NewReader(s.raw)))
	if err != nil {
		return checkedQueue{}, err
	}
	entries, explicit := queueEntries(root)
	rows, ok := entries.([]any)
	if !explicit || !ok {
		return checkedQueue{}, ErrUnknownUpNextShape
	}
	envelope, _ := root.(map[string]any)
	nested, _ := envelope["up_next"].(map[string]any)
	if _, both := envelope["episodes"]; both && nested != nil {
		return checkedQueue{}, ErrUnknownUpNextShape
	}
	q := checkedQueue{rows: rows, envelope: envelope, nested: nested}
	if err := q.checkEpisodes(s.Episodes); err != nil {
		return checkedQueue{}, err
	}
	return q, nil
}

func (q checkedQueue) checkEpisodes(episodes []UpNextEpisode) error {
	if len(q.rows) != len(episodes) {
		return ErrUnknownUpNextShape
	}
	for i, item := range q.rows {
		obj, _ := item.(map[string]any)
		id := checkedEpisodeID(obj)
		if id == "" || !strings.EqualFold(id, strings.TrimSpace(episodes[i].UUID)) {
			return ErrUnknownUpNextShape
		}
	}
	return nil
}

func checkedEpisodeID(obj map[string]any) string {
	var id string
	for _, key := range episodeIDKeys {
		value := obj[key]
		if value == nil {
			continue
		}
		candidate := strings.TrimSpace(episodeString(value))
		if id == "" {
			if !ValidEpisodeUUID(candidate) {
				return ""
			}
			id = strings.ToLower(candidate)
		} else if !strings.EqualFold(candidate, id) {
			return ""
		}
	}
	return id
}

// The snapshot parser already validated JSON syntax. Compare decoded keys
// (including escaped spellings) before last-key-wins can hide a queue or ID.
func uniqueQueueValue(dec *json.Decoder) (any, error) {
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
			obj[name], err = uniqueQueueValue(dec)
			if err != nil {
				return nil, err
			}
		}
		_, err = dec.Token()
		return obj, err
	case json.Delim('['):
		rows := []any{} // Keep empty arrays distinct from null in diagnostics.
		for dec.More() {
			value, err := uniqueQueueValue(dec)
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
