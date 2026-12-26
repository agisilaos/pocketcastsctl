package main

import (
	"fmt"
	"strings"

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
	if value == nil || strings.TrimSpace(*value) == "" {
		return "unknown"
	}
	return strings.Join(strings.Fields(*value), " ")
}

func playbackTime(value *int64) string {
	if value == nil || *value < 0 {
		return "unknown"
	}
	seconds := *value
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	remainingSeconds := seconds % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, remainingSeconds)
	}
	return fmt.Sprintf("%d:%02d", minutes, remainingSeconds)
}

func playbackPercent(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.1f%%", *value)
}

func playbackInteger(value *int64) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d", *value)
}

func playbackPercentNumber(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.1f", *value)
}
