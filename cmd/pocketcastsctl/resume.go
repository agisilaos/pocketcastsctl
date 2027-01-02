package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"pocketcastsctl/internal/authn"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/localplayback"
	"pocketcastsctl/internal/pocketcasts"
)

// Consult the manager that made the successful queue request, never a
// separate credential lookup that could describe a different listener.
type playbackReader struct {
	client  *pocketcasts.Client
	manager *authn.Manager
}

func (cli invocation) playbackReader(cfg config.Config, local bool) playbackReader {
	cli.warnLegacyCredential(cfg)
	client, manager := authn.NewPocketCastsClient(cfg, authn.ManagerOptions{Store: cli.credentialStoreFactory()})
	if !local {
		manager = nil
	}
	return playbackReader{client, manager}
}

func (r playbackReader) scope() string {
	if r.manager == nil {
		return ""
	}
	return r.manager.PlaybackScope(context.Background())
}

type resumePlan struct {
	blocked           string
	point             pocketcasts.ResumePoint
	bookmark          localplayback.Bookmark
	start             int
	fromStart, chosen bool
}

func (p resumePlan) conflict() bool {
	return p.bookmark.Seconds() > 0 && p.point.WholeSeconds() > 0 && p.bookmark.Seconds() != p.point.WholeSeconds()
}

func (p resumePlan) positions() string {
	return fmt.Sprintf("This Mac %s · Pocket Casts %s", formatHMS(int64(p.bookmark.Seconds())), formatHMS(int64(p.point.WholeSeconds())))
}

func makePlan(ep pocketcasts.UpNextEpisode, point pocketcasts.ResumePoint, scope string, fromStart bool) (resumePlan, error) {
	plan := resumePlan{point: point, fromStart: fromStart}
	if !fromStart {
		plan.start = point.WholeSeconds()
	}
	show := strings.ToLower(strings.TrimSpace(ep.Podcast))
	if scope == "" || !pocketcasts.ValidEpisodeUUID(show) || !pocketcasts.ValidEpisodeUUID(ep.EpisodeKey()) {
		return plan, nil
	}
	plan.bookmark = localplayback.BookmarkFor(config.StatePath(), scope, show, ep.EpisodeKey())
	if fromStart {
		return plan, nil
	}
	if !point.AllowBookmark {
		return resumePlan{}, nil
	}
	b, err := plan.bookmark.Read()
	if err != nil {
		return resumePlan{}, fmt.Errorf("cannot read progress on this Mac: %w", err)
	}
	if point.HasDuration() && float64(b.Seconds()) >= point.Duration {
		return resumePlan{}, errors.New("Mac position exceeds the reported duration; check the episode or use --from-start")
	}
	plan.bookmark = b
	if b.Seconds() > 0 {
		plan.start = b.Seconds()
	}
	return plan, nil
}

// onlyID reports a selected episode's error immediately. Picker errors
// stay on the matching row, even when just one episode matches.
type planOptions struct {
	scope     string
	onlyID    string
	pickerIDs map[string]bool // nil for all episodes, empty for no matches
	fromStart bool
}

func localPickerPlans(queue pocketcasts.PlaybackQueue, search string, opts planOptions) ([]queueOccurrence, map[string]resumePlan, error) {
	snapshot := queue.Snapshot()
	if strings.TrimSpace(search) == "" {
		// Avoid keeping a full copy of the menu live during validation.
		plans, err := localPlans(queue, opts)
		if err != nil {
			return nil, nil, err
		}
		return playbackOccurrences(snapshot.Episodes), plans, nil
	}
	rows := pickerCandidates(snapshot, search)
	if len(rows) < len(snapshot.Episodes) {
		// Hidden occurrences of a matching ID can carry a conflicting
		// podcast identity. Plan those too, in original queue order.
		opts.pickerIDs = make(map[string]bool, len(rows))
		for _, row := range rows {
			opts.pickerIDs[row.Episode.EpisodeKey()] = true
		}
	}
	plans, err := localPlans(queue, opts)
	return rows, plans, err
}

func localPlans(queue pocketcasts.PlaybackQueue, opts planOptions) (map[string]resumePlan, error) {
	var points map[string]pocketcasts.ResumePoint
	if !opts.fromStart {
		var err error
		points, err = queue.SelectionPoints()
		if err != nil && opts.scope != "" {
			return nil, err
		}
	}
	return buildPlans(queue.Snapshot(), points, opts)
}

func buildPlans(snapshot pocketcasts.UpNextSnapshot, points map[string]pocketcasts.ResumePoint, opts planOptions) (map[string]resumePlan, error) {
	size := len(snapshot.Episodes)
	if opts.onlyID != "" {
		size = 1
	} else if opts.pickerIDs != nil {
		size = len(opts.pickerIDs)
		if size == 0 {
			return nil, nil
		}
	}
	plans := make(map[string]resumePlan, size)
	for _, ep := range snapshot.Episodes {
		id := ep.EpisodeKey()
		if opts.onlyID != "" && id != opts.onlyID {
			continue
		}
		if opts.pickerIDs != nil && !opts.pickerIDs[id] {
			continue
		}
		point, ok := points[id]
		if point.Issue != nil && opts.scope != "" {
			if opts.onlyID != "" {
				return nil, point.Issue
			}
			plans[id] = resumePlan{blocked: point.Issue.Error()}
			continue
		}
		if !opts.fromStart && (!ok || point.Issue != nil) {
			point.Offset = float64(snapshot.Progress[id].ResumeSeconds())
		}
		plan, err := makePlan(ep, point, opts.scope, opts.fromStart)
		if err != nil {
			if opts.onlyID != "" {
				return nil, err
			}
			plan = resumePlan{blocked: err.Error()}
		}
		if previous, exists := plans[id]; exists && previous.bookmark != plan.bookmark {
			if opts.onlyID != "" {
				return nil, errors.New("inconsistent episode identity in Up Next")
			}
			plan = resumePlan{blocked: "inconsistent episode identity in Up Next"}
		}
		plans[id] = plan
	}
	return plans, nil
}

func (cli invocation) resolveStart(ep pocketcasts.UpNextEpisode, p resumePlan) (resumePlan, int) {
	if p.blocked != "" {
		cli.errf("Playback unavailable: %s\n", p.blocked)
		return p, 1
	}
	if !p.conflict() {
		return p, 0
	}
	if !cli.playbackTerminal() {
		cli.errf("Playback positions differ.\nThis Mac       %s\nPocket Casts   %s\n\nPlayback unchanged.\n", formatHMS(int64(p.bookmark.Seconds())), formatHMS(int64(p.point.WholeSeconds())))
		return p, 2
	}
	answer, err := askPosition(cli.stdin, cli.checkedStderr(), p)
	if err != nil {
		cli.errf("Cannot choose playback position: %v\n", err)
		return p, 1
	}
	if answer == "" {
		return p, 0
	}
	if answer != "1" && answer != "2" {
		cli.errln("Expected 1 or 2. Playback unchanged.")
		return p, 2
	}
	// Revalidate after an unbounded wait, then check the exact bookmark again
	// under the lifecycle lock immediately before replacing playback.
	cfg, err := config.Load()
	if err != nil {
		return p, cli.configLoadFailure(err)
	}
	fresh, scope, ok := cli.loadLocalPlaybackQueue(cfg, "play")
	if !ok {
		return p, 1
	}
	plans, err := localPlans(fresh, planOptions{scope: scope, onlyID: ep.EpisodeKey()})
	if err != nil || plans[ep.EpisodeKey()] != p {
		cli.errln("Playback positions changed. Run the command again.")
		return p, 2
	}
	if answer == "2" {
		p.start = p.point.WholeSeconds()
	}
	p.chosen = true
	return p, 0
}

func askPosition(in io.Reader, out io.Writer, p resumePlan) (string, error) {
	_, err := fmt.Fprintf(out, "Playback positions differ.\n[1] This Mac      %s\n[2] Pocket Casts  %s\n\nProgress saves on this Mac only. Choose [1/2] or Enter to cancel: ", formatHMS(int64(p.bookmark.Seconds())), formatHMS(int64(p.point.WholeSeconds())))
	if err != nil {
		return "", err
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if errors.Is(err, io.EOF) {
		return "", nil
	}
	return strings.TrimSpace(line), err
}
