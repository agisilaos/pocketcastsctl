package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"pocketcastsctl/internal/browsercontrol"
)

func (cli commandHost) printWebStatusDetails(snapshot browsercontrol.PlaybackSnapshot) {
	fmt.Fprintf(cli.stdout, "State   : %s\n", strings.ToUpper(string(snapshot.State)))
	cli.printPlaybackDetailsHuman(snapshot.PlaybackDetails)
}

func (cli commandHost) printPlaybackDetailsHuman(details browsercontrol.PlaybackDetails) {
	fmt.Fprintf(cli.stdout, "Episode : %s\n", playbackText(details.EpisodeTitle))
	fmt.Fprintf(cli.stdout, "Podcast : %s\n", playbackText(details.PodcastTitle))
	fmt.Fprintf(cli.stdout,
		"Progress: %s / %s (%s)\n",
		playbackTime(details.PositionSeconds),
		playbackTime(details.DurationSeconds),
		playbackPercent(details.ProgressPercent),
	)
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
	if text := collapseFields(*value, unicode.IsSpace); text != "" {
		return text
	}
	return "unknown"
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
