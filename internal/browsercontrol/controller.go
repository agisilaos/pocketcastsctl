package browsercontrol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type Action string

const (
	ActionPlay   Action = "play"
	ActionPause  Action = "pause"
	ActionToggle Action = "toggle"
	ActionNext   Action = "next"
	ActionPrev   Action = "prev"
)

type Options struct {
	Browser     string
	BrowserApp  string
	URLContains string
}

type Controller struct {
	browser     browser
	urlContains string
	// Bind Play retries to a successful navigation, even if the user
	// switches windows. Copies share the guard until Play succeeds.
	pending *atomic.Pointer[playDestination]
}

type playDestination struct {
	url   string
	tabID int
}

func New(opts Options) (*Controller, error) {
	b, err := parseBrowser(opts.Browser, opts.BrowserApp)
	if err != nil {
		return nil, err
	}
	urlContains := strings.TrimSpace(opts.URLContains)
	if urlContains == "" {
		return nil, errors.New("url-contains cannot be empty")
	}
	return &Controller{browser: b, urlContains: urlContains, pending: new(atomic.Pointer[playDestination])}, nil
}

// ActionResult identifies the requested action and the control used for it.
// A successful control invocation does not prove continued or audible playback.
type ActionResult struct {
	Action Action
	Label  string
}

// actionWireResult is the private response from the page's control lookup.
type actionWireResult struct {
	Clicked      *bool         `json:"clicked"`
	ClickedLabel string        `json:"clickedLabel"`
	Before       PlaybackState `json:"before"`
	DocumentID   string        `json:"documentID"`
}

type PlaybackDetails struct {
	EpisodeTitle    *string  `json:"episode_title,omitempty"`
	PodcastTitle    *string  `json:"podcast_title,omitempty"`
	PositionSeconds *int64   `json:"position_seconds,omitempty"`
	DurationSeconds *int64   `json:"duration_seconds,omitempty"`
	ProgressPercent *float64 `json:"progress_percent,omitempty"`
}

type PlaybackState string

const (
	PlaybackStatePlaying    PlaybackState = "playing"
	PlaybackStatePaused     PlaybackState = "paused"
	PlaybackStateLoading    PlaybackState = "loading"
	PlaybackStateTransition PlaybackState = "transition"
	PlaybackStateNoEpisode  PlaybackState = "no_episode"
	PlaybackStateUnknown    PlaybackState = "unknown"
)

type PlaybackSnapshot struct {
	State PlaybackState `json:"state"`
	PlaybackDetails
}

type ActionNotAppliedError struct {
	Application string
	Label       string
	State       PlaybackState
}

func (e *ActionNotAppliedError) Error() string {
	return fmt.Sprintf("%s reported %s but playback state remained %s", e.Application, e.Label, e.State)
}

type QueueItem struct {
	Title string `json:"title"`
	Href  string `json:"href"`
}

type missingControl struct {
	action    Action
	confirmed bool
}

func (e missingControl) Error() string {
	return fmt.Sprintf("no matching control found in page (action=%s)", e.action)
}

func (e missingControl) ControlMissing() bool { return e.confirmed }

func (c *Controller) Do(ctx context.Context, action Action) (ActionResult, error) {
	labels := actionLabels(action)
	if len(labels) == 0 {
		return ActionResult{}, fmt.Errorf("unsupported browser action: %q", action)
	}

	verify := c.browser.kind == kindDia && isPlaybackStateAction(action)
	r := browserRequest{op: click, payload: jsClickByAriaLabels(labels)}
	if verify {
		r.payload = jsVerifiedClick(r.payload)
	}
	if action == ActionPlay && c.pending != nil {
		r.destination = c.pending.Load()
		if r.destination != nil {
			r.payload = guardClick(r.payload, r.destination.url)
		}
	}
	wire, out, err := readResult[actionWireResult](ctx, c, r)
	if err != nil {
		return ActionResult{}, err
	}
	if wire.Clicked == nil || (*wire.Clicked && !slices.Contains(labels, wire.ClickedLabel)) || (!*wire.Clicked && wire.ClickedLabel != "") {
		return ActionResult{}, fmt.Errorf("unexpected JS result: %q", out)
	}
	if !*wire.Clicked {
		// Only the explicit miss emitted by our script authorizes replay.
		// Unmarshal alone accepts duplicate keys, aliases and null labels.
		var compact bytes.Buffer
		confirmed := json.Compact(&compact, []byte(out)) == nil && compact.String() == controlMiss
		return ActionResult{}, missingControl{action, confirmed}
	}
	if r.destination != nil {
		c.pending.CompareAndSwap(r.destination, nil)
	}
	res := ActionResult{Action: action, Label: wire.ClickedLabel}
	if verify {
		if err := c.verifyPlaybackAction(ctx, action, wire); err != nil {
			return res, err
		}
	}
	return res, nil
}

func isPlaybackStateAction(action Action) bool {
	return action == ActionPlay || action == ActionPause || action == ActionToggle
}

func (c *Controller) verifyPlaybackAction(ctx context.Context, action Action, wire actionWireResult) error {
	before, label := wire.Before, wire.ClickedLabel
	if !before.valid() {
		before = PlaybackStateUnknown
	}
	// A synchronous state change can be rolled back by the browser after
	// the click handler returns. Always confirm in a later task.
	status := func(ctx context.Context) (PlaybackSnapshot, error) {
		type observation struct {
			State      PlaybackState `json:"state"`
			DocumentID string        `json:"documentID"`
		}
		st, _, err := readResult[observation](ctx, c, browserRequest{op: evaluate, payload: jsVerificationStatus()})
		if err != nil {
			return PlaybackSnapshot{}, err
		}
		if st.DocumentID == "" || st.DocumentID != wire.DocumentID {
			return PlaybackSnapshot{}, errors.New("could not identify the clicked document")
		}
		if !st.State.valid() {
			st.State = PlaybackStateUnknown
		}
		return PlaybackSnapshot{State: st.State}, nil
	}
	after, err := observePlayback(ctx, label, before, status)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s could not verify the playback action: %w", c.browser.appName, err)
	}
	if playbackActionApplied(action, before, after) && matchesControl(label, after) {
		return nil
	}
	return &ActionNotAppliedError{Application: c.browser.appName, Label: label, State: after}
}

// Toggle may have selected the opposite control during a transition.
func matchesControl(label string, after PlaybackState) bool {
	if slices.Contains(actionLabels(ActionPause), label) {
		return after == PlaybackStatePaused
	}
	return slices.Contains(actionLabels(ActionPlay), label) && playbackStarted(after)
}

// Require both the transition and the clicked label to agree, including
// for Toggle. Leave ambiguous states to the original half-second check.
func definiteChange(before, after PlaybackState, label string) bool {
	if !matchesControl(label, after) {
		return false
	}
	switch before {
	case PlaybackStatePaused:
		return after == PlaybackStatePlaying
	case PlaybackStatePlaying, PlaybackStateLoading:
		return after == PlaybackStatePaused
	}
	return false
}

// Only repeat reads. Slow probes consume the wait budget, never the final check.
func observePlayback(ctx context.Context, label string, before PlaybackState, status func(context.Context) (PlaybackSnapshot, error)) (PlaybackState, error) {
	start := time.Now()
	readAt := func(offset time.Duration) (PlaybackState, error) {
		if remaining := offset - time.Since(start); remaining > 0 {
			select {
			case <-ctx.Done():
				return PlaybackStateUnknown, ctx.Err()
			case <-time.After(remaining):
			}
		}
		if err := ctx.Err(); err != nil {
			return PlaybackStateUnknown, err
		}
		snapshot, err := status(ctx)
		if ctx.Err() != nil {
			return PlaybackStateUnknown, ctx.Err()
		}
		return snapshot.State, err
	}
	for _, offset := range [...]time.Duration{50 * time.Millisecond, 200 * time.Millisecond} {
		if time.Since(start) >= offset {
			continue
		}
		after, err := readAt(offset)
		if err == nil && definiteChange(before, after, label) {
			return after, nil
		}
		if err != nil {
			break
		}
	}
	return readAt(500 * time.Millisecond)
}

func playbackActionApplied(action Action, before, after PlaybackState) bool {
	switch action {
	case ActionPlay:
		return playbackStarted(after)
	case ActionPause:
		return after == PlaybackStatePaused
	case ActionToggle:
		switch before {
		case PlaybackStatePaused:
			return playbackStarted(after)
		case PlaybackStatePlaying, PlaybackStateLoading:
			return after == PlaybackStatePaused
		default:
			return after != before && (after == PlaybackStatePlaying || after == PlaybackStatePaused)
		}
	default:
		return true
	}
}

func playbackStarted(state PlaybackState) bool {
	return state == PlaybackStatePlaying || state == PlaybackStateLoading || state == PlaybackStateTransition
}

func (c *Controller) Status(ctx context.Context) (PlaybackSnapshot, error) {
	st, _, err := readResult[PlaybackSnapshot](ctx, c, browserRequest{op: evaluate, payload: jsStatus()})
	if err != nil {
		return PlaybackSnapshot{}, err
	}
	if !st.State.valid() {
		st.State = PlaybackStateUnknown
	}
	return st, nil
}

func (s PlaybackState) valid() bool {
	switch s {
	case PlaybackStatePlaying,
		PlaybackStatePaused,
		PlaybackStateLoading,
		PlaybackStateTransition,
		PlaybackStateNoEpisode,
		PlaybackStateUnknown:
		return true
	default:
		return false
	}
}

func (c *Controller) QueueList(ctx context.Context) ([]QueueItem, error) {
	items, _, err := readResult[[]QueueItem](ctx, c, browserRequest{op: evaluate, payload: jsQueueList()})
	return items, err
}

func readResult[T any](ctx context.Context, c *Controller, r browserRequest) (T, string, error) {
	var result T
	out, err := c.request(ctx, r)
	if err != nil {
		return result, "", err
	}
	if r.op != listTabs && strings.HasPrefix(strings.TrimSpace(out), "\"") {
		out = unwrapJavaScriptResult(out)
	}
	if json.Unmarshal([]byte(out), &result) != nil {
		var zero T
		return zero, "", fmt.Errorf("unexpected JS result: %q", out)
	}
	return result, out, nil
}

func unwrapJavaScriptResult(result string) string {
	var unwrapped string
	if err := json.Unmarshal([]byte(result), &unwrapped); err == nil && json.Valid([]byte(unwrapped)) {
		return unwrapped
	}
	return result
}

func (c *Controller) SetTabURL(ctx context.Context, newURL string) error {
	newURL = strings.TrimSpace(newURL)
	if newURL == "" {
		return errors.New("new URL cannot be empty")
	}

	id, err := c.request(ctx, browserRequest{op: navigate, payload: newURL})
	if err == nil && c.pending != nil {
		tabID, _ := strconv.Atoi(id)
		c.pending.Store(&playDestination{newURL, tabID})
	}
	return err
}

func (c *Controller) TabURLs(ctx context.Context) ([]string, error) {
	urls, _, err := readResult[[]string](ctx, c, browserRequest{op: listTabs})
	return urls, err
}
