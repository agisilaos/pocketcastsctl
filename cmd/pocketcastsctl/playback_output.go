package main

import (
	"fmt"
	"strconv"
	"strings"

	"pocketcastsctl/internal/browsercontrol"
)

func (cli commandHost) printWebStatusDetails(snapshot browsercontrol.PlaybackSnapshot) {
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

func (cli commandHost) printWebStatusDetailsPlain(snapshot browsercontrol.PlaybackSnapshot) {
	fmt.Fprintf(cli.stdout, "state\t%s\n", snapshot.State)
	cli.printPlaybackDetailsPlain("", snapshot.PlaybackDetails)
}

func (cli commandHost) printPlaybackDetailsPlain(prefix string, details browsercontrol.PlaybackDetails) {
	fmt.Fprintf(cli.stdout, "%sepisode_title\t%s\n", prefix, playbackText(details.EpisodeTitle))
	fmt.Fprintf(cli.stdout, "%spodcast_title\t%s\n", prefix, playbackText(details.PodcastTitle))
	fmt.Fprintf(cli.stdout, "%sposition_seconds\t%s\n", prefix, playbackInteger(details.PositionSeconds))
	fmt.Fprintf(cli.stdout, "%sduration_seconds\t%s\n", prefix, playbackInteger(details.DurationSeconds))
	fmt.Fprintf(cli.stdout, "%sprogress_percent\t%s\n", prefix, playbackPercentNumber(details.ProgressPercent))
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

func playbackInteger(value *int64) string {
	if value == nil {
		return "unknown"
	}
	return strconv.FormatInt(*value, 10)
}

func playbackPercentNumber(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return strconv.FormatFloat(*value, 'f', 1, 64)
}
