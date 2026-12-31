package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rivo/uniseg"
	"golang.org/x/term"

	"pocketcastsctl/internal/pocketcasts"
)

const localRoute = "Local"

type continueView struct {
	commandHost
	width  int
	styled bool
	route  string
	names  map[string]string
}

func (cli commandHost) newContinueView(client *pocketcasts.Client, rows []continueCandidate, local, fetchNames bool) continueView {
	v := continueView{commandHost: cli, route: "Web Player"}
	v.width, _, _ = term.GetSize(terminalFD(cli.stdout))
	if v.width <= 0 {
		v.width = 80
	}
	termName := cli.getenv("TERM")
	v.styled = cli.getenv("NO_COLOR") == "" && termName != "" && termName != "dumb"
	if local {
		v.route = localRoute
	}
	if !fetchNames {
		// An empty batch only reads the scoped name cache.
		v.names = client.PodcastNames(context.Background(), nil)
		return v
	}
	episodes := make([]pocketcasts.UpNextEpisode, len(rows))
	for i, r := range rows {
		episodes[i] = r.Episode
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	v.names = client.PodcastNames(ctx, episodes)
	return v
}

func (v continueView) list(w io.Writer, rows []continueCandidate, dry bool) {
	heading := "Continue listening" + v.separator() + v.route
	if dry {
		heading += " (dry run)"
	}
	fmt.Fprintln(w, heading)
	for _, r := range rows {
		ep := r.Episode
		p := r.progress
		prefix := fmt.Sprintf("%2d. ", r.queueNumber())
		indent := strings.Repeat(" ", len(prefix))
		room := v.width - len(prefix)
		title := queueFit(queueText(ep.Title, "(untitled)"), room)
		if r.plan.blocked != "" {
			fmt.Fprintf(w, "\n%s\n%sProgress unavailable\n", v.bold(prefix+title), indent)
			continue
		}
		fmt.Fprintf(w, "\n%s\n%s\n", v.bold(prefix+title), v.details(ep, p, indent))
		if r.plan.conflict() {
			fmt.Fprintln(w, indent+r.plan.positions())
		} else if dry {
			fmt.Fprintf(w, "%sSaved at %s\n", indent, formatHMS(int64(p.WholeSeconds())))
		}
	}
}

func (v continueView) bold(s string) string {
	if v.styled {
		return "\x1b[1m" + s + "\x1b[0m"
	}
	return s
}

func (v continueView) dim(s string) string {
	if v.styled {
		return "\x1b[2m" + s + "\x1b[0m"
	}
	return s
}

func (v continueView) separator() string { return v.dim(" · ") }

func (v continueView) details(ep pocketcasts.UpNextEpisode, p pocketcasts.SavedProgress, indent string) string {
	text := progressText(p)
	space := max(0, v.width-uniseg.StringWidth(text))
	indent = indent[:min(len(indent), space)]
	available := space - len(indent) - 3
	if v.styled {
		text = strings.ReplaceAll(text, " · ", v.separator())
	}
	if available < 2 || len(v.names) == 0 {
		return indent + text
	}
	if name := v.names[ep.PodcastKey()]; name != "" {
		return indent + v.dim(queueFit(name, available)) + v.separator() + text
	}
	return indent + text
}

func progressText(p pocketcasts.SavedProgress) string {
	elapsed := p.Offset
	known := p.HasDuration() && p.Duration <= math.MaxInt32
	played := "Just started"
	if p.Offset >= 60 {
		if !known {
			return compactTime(elapsed) + " played"
		}
		percent := 100 * elapsed / p.Duration
		played = "<1% played"
		if percent >= 1 {
			played = strconv.Itoa(min(99, int(math.Round(percent)))) + "% played"
		}
	}
	if !known {
		return played
	}
	return played + " · " + compactTime(p.Duration-elapsed) + " left"
}

func compactTime(seconds float64) string {
	if seconds < 60 {
		return "<1m"
	}
	minutes := int(math.Round(seconds / 60))
	switch {
	case minutes < 60:
		return strconv.Itoa(minutes) + "m"
	case minutes%60 == 0:
		return strconv.Itoa(minutes/60) + "h"
	default:
		return strconv.Itoa(minutes/60) + "h " + strconv.Itoa(minutes%60) + "m"
	}
}

func (v continueView) success(chosen continueCandidate, picked bool) int {
	out := v.checkedStdout()
	ep, p := chosen.Episode, chosen.progress
	if picked {
		fmt.Fprintln(out)
	}
	room := v.width - uniseg.StringWidth("Continuing  · "+v.route)
	title := queueText(ep.Title, "(untitled)")
	if room < 4 {
		fmt.Fprintf(out, "Continuing%s%s\n%s\n", v.separator(), v.route, v.bold(queueFit(title, v.width)))
	} else {
		fmt.Fprintf(out, "Continuing %s%s%s\n", v.bold(queueFit(title, room)), v.separator(), v.route)
	}
	fmt.Fprintln(out, v.details(ep, p, ""))
	if v.route == localRoute {
		if chosen.plan.bookmark.Enabled() {
			fmt.Fprintln(out, "Progress saves on this Mac only.")
		}
		return v.localConfirmation("continue", out.err)
	}
	return v.webPlaybackConfirmation("continue", out.err)
}
