package main

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type inspectionRule struct {
	area, name, description string
	matches                 func(*queueObservation) bool
}

func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func otherControl(r rune) bool {
	return unicode.IsControl(r) && !strings.ContainsRune("\t\r\n\u0085", r)
}

// Each predicate counts the current occurrence at most once.
var inspectionRules = []inspectionRule{
	{"episode", "single_copy", "Episode IDs appearing exactly once.", func(o *queueObservation) bool { return o.copies == 1 }},
	{"episode", "repeated_id", "Every occurrence of an ID appearing more than once.", func(o *queueObservation) bool { return o.copies > 1 }},
	{"episode", "extra_copy", "Occurrences after the first copy of an ID.", func(o *queueObservation) bool { return o.key.copy > 1 }},
	{"episode", "first_copy", "First occurrence of each repeated ID.", func(o *queueObservation) bool { return o.copies > 1 && o.key.copy == 1 }},
	{"episode", "last_copy", "Final occurrence of each repeated ID.", func(o *queueObservation) bool { return o.copies > 1 && o.key.copy == o.copies }},
	{"episode", "middle_copy", "Copies between the first and last occurrence of an ID.", func(o *queueObservation) bool { return o.key.copy > 1 && o.key.copy < o.copies }},
	{"episode", "adjacent_copy", "Same episode as the preceding entry.", func(o *queueObservation) bool { return o.previousCopy == o.position-1 && o.previousCopy > 0 }},
	{"episode", "separated_copy", "Returning episode with another entry since its previous copy.", func(o *queueObservation) bool { return o.previousCopy > 0 && o.previousCopy < o.position-1 }},
	{"episode", "id_padding", "Episode ID has leading or trailing whitespace.", func(o *queueObservation) bool { return strings.TrimSpace(o.episode.UUID) != o.episode.UUID }},
	{"episode", "numeric_prefix", "First eight characters of the normalized episode ID are ASCII digits.", func(o *queueObservation) bool { return len(o.key.id) >= 8 && digits(o.key.id[:8]) }},
	{"show", "missing_show", "No nonblank podcast ID.", func(o *queueObservation) bool { return o.show == "" }},
	{"show", "only_from_show", "Sole occurrence from a known podcast.", func(o *queueObservation) bool { return o.showSize == 1 }},
	{"show", "multiple_from_show", "Entries belonging to a podcast represented at least twice.", func(o *queueObservation) bool { return o.showSize > 1 }},
	{"show", "show_debut", "First appearance of each known podcast.", func(o *queueObservation) bool { return o.show != "" && o.previousShow == 0 }},
	{"show", "same_show", "Known podcast matches the preceding entry.", func(o *queueObservation) bool { return o.previousShow > 0 && o.previousShow == o.position-1 }},
	{"show", "returning_show", "Known podcast returns after one or more intervening entries.", func(o *queueObservation) bool { return o.previousShow > 0 && o.previousShow < o.position-1 }},
	{"show", "show_switch", "Consecutive known podcast IDs differ, counted at the second entry.", func(o *queueObservation) bool {
		return o.prev != nil && o.show != "" && o.prev.show != "" && o.prev.show != o.show
	}},
	{"show", "show_run_start", "First entry of a consecutive run of at least two from one known podcast.", func(o *queueObservation) bool {
		return o.show != "" && o.next != nil && o.show == o.next.show && (o.prev == nil || o.prev.show != o.show)
	}},
	{"show", "show_run_end", "Final entry of a consecutive run of at least two from one known podcast.", func(o *queueObservation) bool {
		return o.show != "" && o.prev != nil && o.show == o.prev.show && (o.next == nil || o.next.show != o.show)
	}},
	{"show", "single_id_show", "Entries from a known podcast with just one distinct episode ID, including repeats.", func(o *queueObservation) bool { return o.show != "" && !o.multipleIDs }},
	{"show", "show_padding", "Podcast ID has leading or trailing whitespace.", func(o *queueObservation) bool { return strings.TrimSpace(o.episode.Podcast) != o.episode.Podcast }},
	{"consistency", "title_variants", "Occurrences whose episode ID has different title text across copies.", func(o *queueObservation) bool { return o.variants.title }},
	{"consistency", "audio_variants", "Occurrences whose episode ID has different audio URL text across copies.", func(o *queueObservation) bool { return o.variants.audio }},
	{"consistency", "show_variants", "Occurrences whose episode ID has different normalized podcast IDs across copies.", func(o *queueObservation) bool { return o.variants.show }},
	{"consistency", "date_variants", "Occurrences whose episode ID has different publication text across copies.", func(o *queueObservation) bool { return o.variants.date }},
	{"consistency", "consistent_repeat", "Repeated ID with identical title, URL, publication text and normalized show across all copies.", func(o *queueObservation) bool { return o.copies > 1 && *o.variants == (episodeVariants{}) }},
	{"consistency", "shared_audio", "Nonblank trimmed audio address shared by distinct episode IDs.", func(o *queueObservation) bool { return o.sharedAudio }},
	{"consistency", "shared_title", "Nonblank normalized title shared by distinct episode IDs.", func(o *queueObservation) bool { return o.sharedTitle }},
	{"consistency", "shared_show_title", "Same normalized title on distinct IDs within one known podcast.", func(o *queueObservation) bool { return o.sharedShowTitle }},
	{"title", "cross_show_title", "Normalized title appears under multiple known podcast IDs.", func(o *queueObservation) bool { return o.crossShowTitle }},
	{"title", "title_padding", "Title has leading or trailing whitespace.", func(o *queueObservation) bool { return strings.TrimSpace(o.episode.Title) != o.episode.Title }},
	{"title", "title_multiline", "Title contains a line break or Unicode line separator.", func(o *queueObservation) bool { return strings.ContainsAny(o.episode.Title, "\r\n\u0085\u2028\u2029") }},
	{"title", "title_tab", "Original title contains a tab normalized in plain queue output.", func(o *queueObservation) bool { return strings.Contains(o.episode.Title, "\t") }},
	{"title", "title_controls", "Title contains other control characters besides tabs and line breaks.", func(o *queueObservation) bool { return strings.IndexFunc(o.episode.Title, otherControl) >= 0 }},
	{"title", "title_replacement", "Title contains the Unicode replacement character, a possible decoding issue.", func(o *queueObservation) bool { return strings.ContainsRune(o.episode.Title, utf8.RuneError) }},
	{"title", "title_numeric", "Trimmed title consists of ASCII digits, which can resemble a queue position.", func(o *queueObservation) bool { return digits(o.title) }},
	{"title", "adjacent_title", "Nonblank normalized title matches the preceding title.", func(o *queueObservation) bool { return o.title != "" && o.prev != nil && o.title == o.prev.title }},
	{"publication", "date_missing", "No nonblank publication text.", func(o *queueObservation) bool { return o.state == "missing" }},
	{"publication", "date_invalid", "Nonblank publication text failed the queue date parser.", func(o *queueObservation) bool { return o.state == "invalid" }},
	{"publication", "date_only", "Usable calendar date without a time of day.", func(o *queueObservation) bool { return o.dateOnly }},
	{"publication", "timestamp", "Usable publication date with a time of day.", func(o *queueObservation) bool { return o.timed() }},
	{"publication", "utc_day_shift", "UTC conversion changes the calendar day of a timestamp.", func(o *queueObservation) bool { return o.timed() && o.date.Format(time.DateOnly) != o.published[:10] }},
	{"publication", "date_padding", "Publication text has leading or trailing whitespace.", func(o *queueObservation) bool { return o.published != o.episode.Published }},
	{"publication", "same_day", "Same UTC publication day as the immediately preceding entry, both dates usable.", func(o *queueObservation) bool { return o.dayOrderIs(0) }},
	{"publication", "newer_day", "Later UTC publication day than the preceding entry, both dates usable.", func(o *queueObservation) bool { return o.dayOrderIs(1) }},
	{"publication", "older_day", "Earlier UTC publication day than the preceding entry, both dates usable.", func(o *queueObservation) bool { return o.dayOrderIs(-1) }},
	{"publication", "same_instant", "Adjacent timestamps denote the same instant, counted at the second entry.", func(o *queueObservation) bool {
		return o.timed() && o.prev != nil && o.prev.timed() && o.date.Equal(o.prev.date)
	}},
	{"publication", "undated_audio", "Audio address present but publication date missing or invalid.", func(o *queueObservation) bool { return o.audio != "" && o.state != "dated" }},
	{"audio", "audio_missing", "No nonblank audio URL.", func(o *queueObservation) bool { return o.audio == "" }},
	{"audio", "audio_padding", "Audio address has leading or trailing whitespace.", func(o *queueObservation) bool { return o.audio != o.episode.URL }},
	{"audio", "unparseable_url", "Nonblank audio address rejected by the URL parser.", func(o *queueObservation) bool { return o.audio != "" && o.url == nil }},
	{"audio", "relative_url", "Audio reference has no scheme or host.", func(o *queueObservation) bool { return o.url != nil && o.url.Scheme == "" && o.url.Host == "" }},
	{"audio", "scheme_relative", "Audio reference has a host but no scheme.", func(o *queueObservation) bool { return o.url != nil && o.url.Scheme == "" && o.url.Host != "" }},
	{"audio", "other_scheme", "Audio reference uses a scheme other than HTTP or HTTPS.", func(o *queueObservation) bool { return o.url != nil && o.url.Scheme != "" && !o.web() }},
	{"audio", "missing_host", "HTTP or HTTPS address has no hostname.", func(o *queueObservation) bool { return o.web() && o.url.Hostname() == "" }},
	{"audio", "https_audio", "HTTPS audio address with a hostname.", func(o *queueObservation) bool { return o.hosted() && o.url.Scheme == "https" }},
	{"audio", "http_audio", "Plain HTTP audio address with a hostname.", func(o *queueObservation) bool { return o.hosted() && o.url.Scheme == "http" }},
	{"audio", "url_query", "Parsed audio address has nonempty query text, which can contain signed parameters.", func(o *queueObservation) bool { return o.url != nil && o.url.RawQuery != "" }},
	{"audio", "url_fragment", "Parsed audio address contains a nonempty fragment.", func(o *queueObservation) bool { return o.url != nil && o.url.Fragment != "" }},
	{"audio", "url_userinfo", "Parsed audio address includes a user information component.", func(o *queueObservation) bool { return o.url != nil && o.url.User != nil }},
	{"audio", "url_port", "Parsed audio address has an explicit port.", func(o *queueObservation) bool { return o.url != nil && o.url.Port() != "" }},
	{"audio", "url_space", "Audio address contains unescaped internal whitespace.", func(o *queueObservation) bool { return strings.IndexFunc(o.audio, unicode.IsSpace) >= 0 }},
	{"audio", "root_audio", "Hosted web audio address with an empty or root path.", func(o *queueObservation) bool { return o.hosted() && (o.url.Path == "" || o.url.Path == "/") }},
	{"format", "mp3", "Audio URL path ends in .mp3.", func(o *queueObservation) bool { return o.ext == ".mp3" }},
	{"format", "m4a", "Audio URL path ends in .m4a.", func(o *queueObservation) bool { return o.ext == ".m4a" }},
	{"format", "aac", "Audio URL path ends in .aac.", func(o *queueObservation) bool { return o.ext == ".aac" }},
	{"format", "opus", "Audio URL path ends in .opus.", func(o *queueObservation) bool { return o.ext == ".opus" }},
	{"format", "ogg", "Audio URL path ends in .ogg or .oga.", func(o *queueObservation) bool { return o.ext == ".ogg" || o.ext == ".oga" }},
	{"format", "mp4", "Audio URL path ends in .mp4 or .m4v.", func(o *queueObservation) bool { return o.ext == ".mp4" || o.ext == ".m4v" }},
	{"format", "playlist", "Audio URL path ends in .m3u8, .m3u or .pls.", func(o *queueObservation) bool { return o.ext == ".m3u8" || o.ext == ".m3u" || o.ext == ".pls" }},
	{"format", "extensionless", "Parsed nonempty audio path without a filename suffix, excluding directories.", func(o *queueObservation) bool {
		return o.url != nil && o.url.Path != "" && !strings.HasSuffix(o.url.Path, "/") && o.ext == ""
	}},
}

func inspectionNotes() map[string]string {
	notes := make(map[string]string, len(inspectionRules))
	for _, r := range inspectionRules {
		notes[r.name] = r.description
	}
	return notes
}
