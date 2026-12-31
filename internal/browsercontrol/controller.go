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
}

// PlayTarget binds Play attempts to one navigation. A later navigation on
// the same controller cannot change the URL or tab checked by these attempts.
type PlayTarget struct {
	controller  *Controller
	destination playDestination
}

type playDestination struct {
	url          string
	episodeID    string
	episodeTitle string
	chromeTabID  *int // AppleScript provides only a URL guard.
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
	return &Controller{browser: b, urlContains: urlContains}, nil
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

type missingControl struct {
	action    Action
	confirmed bool
}

func (e missingControl) Error() string {
	return fmt.Sprintf("no matching control found in page (action=%s)", e.action)
}

func (e missingControl) ControlMissing() bool { return e.confirmed }

func (c *Controller) Do(ctx context.Context, action Action) (ActionResult, error) {
	return c.do(ctx, action, nil)
}

// Play checks the document URL and, for native Chrome, the original tab ID.
// Only a confirmed control miss is safe to retry.
func (target PlayTarget) Play(ctx context.Context) (ActionResult, error) {
	if target.controller == nil {
		return ActionResult{}, errors.New("missing playback destination")
	}
	return target.controller.do(ctx, ActionPlay, &target.destination)
}

func (c *Controller) do(ctx context.Context, action Action, destination *playDestination) (ActionResult, error) {
	labels := actionLabels(action)
	if len(labels) == 0 {
		return ActionResult{}, fmt.Errorf("unsupported browser action: %q", action)
	}

	verify := c.browser.kind == kindDia && isPlaybackStateAction(action)
	r := browserRequest{op: click, payload: jsClickByAriaLabels(labels), destination: destination}
	episode := destination != nil && destination.episodeID != ""
	if episode {
		labels = []string{"Play episode"}
		r.payload = c.episodeJS(destination, false)
	} else {
		if verify {
			r.payload = jsVerifiedClick(r.payload)
		}
		if destination != nil {
			r.payload = guardClick(r.payload, destination.url)
		}
	}
	wire, out, err := readResult[actionWireResult](ctx, c, r)
	if err != nil {
		return ActionResult{}, err
	}
	if wire.Clicked == nil || (*wire.Clicked && !slices.Contains(labels, wire.ClickedLabel)) || (!*wire.Clicked && wire.ClickedLabel != "") {
		return ActionResult{}, errClickReply
	}
	if !*wire.Clicked {
		// Only the explicit miss emitted by our script authorizes replay.
		// Unmarshal alone accepts duplicate keys, aliases and null labels.
		confirmed := out == controlMiss
		if !confirmed {
			var compact bytes.Buffer
			confirmed = json.Compact(&compact, []byte(out)) == nil && compact.String() == controlMiss
		}
		return ActionResult{}, missingControl{action, confirmed}
	}
	res := ActionResult{Action: action, Label: wire.ClickedLabel}
	if episode {
		return res, c.verifyEpisode(ctx, destination, wire.DocumentID)
	}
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
	before, label := wire.Before.normalized(), wire.ClickedLabel
	// A synchronous state change can be rolled back by the browser after
	// the click handler returns. Always confirm in a later task.
	request := browserRequest{op: evaluate, payload: jsVerificationStatus()}
	status := func(ctx context.Context) (PlaybackSnapshot, error) {
		type observation struct {
			State      PlaybackState `json:"state"`
			DocumentID string        `json:"documentID"`
		}
		st, _, err := readResult[observation](ctx, c, request)
		if err != nil {
			return PlaybackSnapshot{}, err
		}
		if st.DocumentID == "" || st.DocumentID != wire.DocumentID {
			return PlaybackSnapshot{}, errors.New("could not identify the clicked document")
		}
		return PlaybackSnapshot{State: st.State.normalized()}, nil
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
	// A transition can mean the previous episode has ended or no media is attached.
	return state == PlaybackStatePlaying || state == PlaybackStateLoading
}

func (c *Controller) Status(ctx context.Context) (PlaybackSnapshot, error) {
	st, _, err := readResult[PlaybackSnapshot](ctx, c, browserRequest{op: evaluate, payload: jsStatus()})
	if err != nil {
		return PlaybackSnapshot{}, err
	}
	st.State = st.State.normalized()
	return st, nil
}

func (s PlaybackState) normalized() PlaybackState {
	switch s {
	case PlaybackStatePlaying,
		PlaybackStatePaused,
		PlaybackStateLoading,
		PlaybackStateTransition,
		PlaybackStateNoEpisode,
		PlaybackStateUnknown:
		return s
	default:
		return PlaybackStateUnknown
	}
}

// A page reply can include private titles and URLs. Keep it out of
// diagnostics and out of the transport retry classifier.
var (
	errReadReply  = errors.New("unexpected JS result from the browser")
	errClickReply = errors.New("unexpected JS result after requesting playback. Check the Web Player before retrying")
)

func readResult[T any](ctx context.Context, c *Controller, r browserRequest) (T, string, error) {
	var zero T
	reply, err := c.request(ctx, r)
	if err != nil {
		return zero, "", err
	}
	invalid := errReadReply
	if r.op == click {
		invalid = errClickReply
	}
	out := reply.value
	if r.op != listTabs && strings.HasPrefix(strings.TrimLeft(out, " \t\r\n"), "\"") {
		// Some browsers wrap the JSON in one extra string. Validate the
		// inner value through the typed decoder, not a second JSON scan.
		if json.Unmarshal([]byte(out), &out) != nil {
			return zero, "", invalid
		}
	}
	var result T
	// JSON null unmarshals successfully into structs and slices but cannot
	// stand for an observed playback state, queue or tab inventory.
	if strings.Trim(out, " \t\r\n") == "null" || json.Unmarshal([]byte(out), &result) != nil {
		return zero, "", invalid
	}
	return result, out, nil
}

// NavigateForPlayback navigates once and returns the destination for Play.
func (c *Controller) NavigateForPlayback(ctx context.Context, newURL string) (PlayTarget, error) {
	newURL = strings.TrimSpace(newURL)
	if newURL == "" {
		return PlayTarget{}, errors.New("new URL cannot be empty")
	}

	reply, err := c.request(ctx, browserRequest{op: navigate, payload: newURL})
	if err != nil {
		return PlayTarget{}, err
	}
	return c.playTarget(newURL, reply)
}

func (c *Controller) playTarget(url string, reply browserReply) (PlayTarget, error) {
	destination := playDestination{url: url}
	switch reply.transport {
	case appleScriptTransport:
		if reply.value != "ok" {
			return PlayTarget{}, errors.New("AppleScript did not confirm browser navigation")
		}
	case nativeChromeTransport:
		id, err := strconv.Atoi(reply.value)
		if err != nil || id <= 0 || strconv.Itoa(id) != reply.value {
			return PlayTarget{}, errors.New("could not identify the navigated Chrome tab")
		}
		destination.chromeTabID = &id
	default:
		return PlayTarget{}, errors.New("unknown browser navigation transport")
	}
	return PlayTarget{controller: c, destination: destination}, nil
}

func (c *Controller) TabURLs(ctx context.Context) ([]string, error) {
	urls, _, err := readResult[[]string](ctx, c, browserRequest{op: listTabs})
	return urls, err
}
