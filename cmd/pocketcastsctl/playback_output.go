package main

import (
	"fmt"
	"strconv"
	"strings"

	"pocketcastsctl/internal/browsercontrol"
)

func (cli commandHost) printWebStatusDetails(snapshot browsercontrol.PlaybackSnapshot) {
	if snapshot.State == browsercontrol.PlaybackStateNoEpisode {
		fmt.Fprintln(cli.stdout, "No episode selected.")
		return
	}
	state := string(snapshot.State)
	if state != "" {
		state = strings.ToUpper(state[:1]) + state[1:]
	}
	if snapshot.EpisodeTitle != nil {
		state += " · " + playbackText(snapshot.EpisodeTitle)
	}
	fmt.Fprintln(cli.stdout, state)
	if snapshot.PodcastTitle != nil {
		fmt.Fprintln(cli.stdout, playbackText(snapshot.PodcastTitle))
	}
	cli.printProgress(snapshot.PlaybackDetails)
}

func (cli commandHost) printProgress(d browsercontrol.PlaybackDetails) {
	if d.PositionSeconds == nil && d.DurationSeconds == nil && d.ProgressPercent == nil {
		return
	}
	fmt.Fprintf(cli.stdout, "%s / %s", playbackTime(d.PositionSeconds), playbackTime(d.DurationSeconds))
	if d.ProgressPercent != nil {
		fmt.Fprintf(cli.stdout, " (%s)", playbackPercent(d.ProgressPercent))
	}
	fmt.Fprintln(cli.stdout)
}

func playbackText(value *string) string {
	if value == nil {
		return "unknown"
	}
	return queueText(*value, "unknown")
}

func playbackTime(value *int64) string {
	if value == nil || *value < 0 {
		return "unknown"
	}
	return formatHMS(*value)
}

func playbackPercent(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return playbackPercentNumber(value) + "%"
}

func playbackPercentNumber(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return strconv.FormatFloat(*value, 'f', 1, 64)
}
