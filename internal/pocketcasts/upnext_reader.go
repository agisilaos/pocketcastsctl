package pocketcasts

import (
	"bytes"
	"slices"
	"strings"
	"unicode/utf8"
)

// queueReader accepts a narrow JSON grammar for the common episode and
// episodeSync arrays. Unsupported syntax or fields restart decoding from
// the original bytes. Never return partial results from an unverified prefix.
type queueReader struct {
	rest            string
	episodes        []UpNextEpisode
	progress        map[string]EpisodeProgress
	needsValidation bool
}

func readQueue(raw []byte) (UpNextSnapshot, bool) {
	// Avoid copying an unfamiliar envelope just to restart in decodeQueue.
	start := bytes.TrimLeft(raw, " \r\n\t")
	if len(start) == 0 {
		return UpNextSnapshot{}, false
	}
	if start[0] == '{' {
		first := bytes.TrimLeft(start[1:], " \r\n\t")
		if !bytes.HasPrefix(first, []byte(`"up_next"`)) &&
			!bytes.HasPrefix(first, []byte(`"episodes"`)) &&
			!bytes.HasPrefix(first, []byte(`"episodeSync"`)) {
			return UpNextSnapshot{}, false
		}
	} else if start[0] != '[' {
		return UpNextSnapshot{}, false
	}
	// Snapshot strings must remain stable independently of the input buffer.
	r := queueReader{rest: string(start)}
	var ok bool
	if r.take('[') {
		ok = r.rows(true)
	} else if r.take('{') {
		ok = r.envelope()
	}
	r.space()
	if !ok || r.rest != "" || r.episodes == nil {
		return UpNextSnapshot{}, false
	}
	if r.progress == nil {
		r.progress = make(map[string]EpisodeProgress)
	}
	// A small result should not pin a second copy of a metadata-heavy
	// response through one of its substring fields.
	if len(start) > 4096 && len(start)/4096 > len(r.episodes)+len(r.progress) {
		r.detachStrings()
	}
	// The grammar admits one queue, only canonical row UUIDs and no
	// escaped keys. The envelope and nested podcast objects already
	// enforce unique fields. Only row key uniqueness needs tracking.
	s := UpNextSnapshot{raw: raw, Episodes: r.episodes, Progress: r.progress}
	if !r.needsValidation {
		s.validated = validatedMembership(s.Episodes)
	}
	return s, true
}

func (r *queueReader) space() {
	for len(r.rest) > 0 {
		switch r.rest[0] {
		case ' ', '\r', '\n', '\t':
			r.rest = r.rest[1:]
		default:
			return
		}
	}
}

func (r *queueReader) take(c byte) bool {
	if len(r.rest) == 0 || r.rest[0] != c {
		return false
	}
	r.rest = r.rest[1:]
	return true
}

func (r *queueReader) envelope() bool {
	syncSeen := false
	for {
		key, ok := r.key()
		if !ok {
			return false
		}
		switch key {
		case "up_next":
			if r.episodes != nil || !r.take('{') {
				return false
			}
			k, ok := r.key()
			if !ok || k != "episodes" || !r.take('[') || !r.rows(true) {
				return false
			}
			r.space()
			if !r.take('}') {
				return false
			}
		case "episodes":
			if r.episodes != nil || !r.take('[') || !r.rows(true) {
				return false
			}
		case "episodeSync":
			if syncSeen || !r.take('[') || !r.rows(false) {
				return false
			}
			syncSeen = true
		default:
			return false
		}
		r.space()
		if r.take('}') {
			return true
		}
		if !r.take(',') {
			return false
		}
	}
}

func (r *queueReader) detachStrings() {
	for i := range r.episodes {
		e := &r.episodes[i]
		e.UUID = strings.Clone(e.UUID)
		e.Title = strings.Clone(e.Title)
		e.Podcast = strings.Clone(e.Podcast)
		e.Published = strings.Clone(e.Published)
		e.URL = strings.Clone(e.URL)
	}
	if len(r.progress) == 0 {
		return
	}
	progress := make(map[string]EpisodeProgress, len(r.progress))
	for id, n := range r.progress {
		progress[strings.Clone(id)] = n
	}
	r.progress = progress
}

// This is a capacity hint only. A title like "[Bonus] ..." can contain
// the first closing bracket. Only truncate at a likely array boundary.
// Each usable row needs at least eight quotes (two string keys and values).
// Bound speculation even when strings contain JSON-looking punctuation.
func queueCapacity(s string) int {
	prefix, tail, found := strings.Cut(s, "]")
	if !found || (len(tail) > 0 && tail[0] != '}' && tail[0] != ',') {
		prefix = s
	}
	return min(strings.Count(prefix, "{"), strings.Count(prefix, `"`)/8, 4096)
}

func (r *queueReader) rows(queue bool) bool {
	r.space()
	if r.take(']') {
		if queue {
			r.episodes = []UpNextEpisode{}
		}
		return true
	}
	if queue {
		r.episodes = make([]UpNextEpisode, 0, queueCapacity(r.rest))
	}
	for {
		if !r.take('{') {
			return false
		}
		ep, seconds, ok := r.row()
		if !ok || ep.UUID == "" {
			return false
		}
		if queue {
			if strings.TrimSpace(ep.Title) == "" {
				return false
			}
			r.episodes = append(r.episodes, ep)
		}
		if seconds > 0 {
			if r.progress == nil {
				r.progress = make(map[string]EpisodeProgress, cap(r.episodes))
			}
			recordProgress(r.progress, ep.EpisodeKey(), seconds)
		}
		r.space()
		if r.take(']') {
			return true
		}
		if !r.take(',') {
			return false
		}
		r.space()
	}
}

func (r *queueReader) row() (ep UpNextEpisode, seconds int, ok bool) {
	// Keep common rows on the stack. Track additional names in a set so
	// wide rows still prove uniqueness, including skipped metadata.
	var keys [8]string
	seen := keys[:0]
	overflow := make(map[string]bool)
	for {
		key, valid := r.key()
		if !valid {
			return ep, 0, false
		}
		if !r.needsValidation {
			switch {
			case slices.Contains(seen, key):
				r.needsValidation = true
			case len(seen) < cap(seen):
				seen = append(seen, key)
			case overflow[key]:
				r.needsValidation = true
			default:
				overflow[key] = true
			}
		}
		switch key {
		case "uuid":
			// A canonical UUID has a fixed width and no escape sequences.
			if len(r.rest) < 38 || r.rest[0] != '"' || r.rest[37] != '"' || !ValidEpisodeUUID(r.rest[1:37]) {
				return ep, 0, false
			}
			ep.UUID = r.rest[1:37]
			r.rest = r.rest[38:]
		case "title":
			ep.Title, valid = r.text()
		case "url":
			ep.URL, valid = r.text()
			ep.URL = nonblank(ep.URL)
		case "published":
			ep.Published, valid = r.text()
			ep.Published = nonblank(ep.Published)
		case "podcast":
			nested := r.take('{')
			if nested {
				k, ok := r.key()
				if !ok || k != "uuid" {
					return ep, 0, false
				}
			}
			ep.Podcast, valid = r.text()
			ep.Podcast = nonblank(ep.Podcast)
			if nested {
				r.space()
				if !r.take('}') {
					return ep, 0, false
				}
			}
		case "private", "isPrivate":
			// Duplicate keys need the decoder's last-value semantics.
			if r.needsValidation {
				return ep, 0, false
			}
			if rest, found := strings.CutPrefix(r.rest, "true"); found {
				ep.private = true
				r.rest = rest
			} else {
				r.rest, valid = strings.CutPrefix(r.rest, "false")
			}
		case "playedUpTo":
			seconds, valid = r.seconds()
		default:
			valid = r.skipMetadata(key)
		}
		if !valid {
			return ep, 0, false
		}
		r.space()
		if r.take('}') {
			return ep, seconds, true
		}
		if !r.take(',') {
			return ep, 0, false
		}
	}
}

// Ignore only unambiguous scalar metadata. Nested values can contain
// progress, and alternate field names require the full precedence rules.
func (r *queueReader) skipMetadata(key string) bool {
	switch key {
	case "episodeUuid", "episode_uuid", "episodeTitle", "episode_title",
		"podcastUuid", "podcast_uuid", "publishedAt", "published_at", "audioUrl", "audio_url",
		"played_up_to", "position", "playedTo":
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c < ' ' || c == '\\' || c >= utf8.RuneSelf {
			return false
		}
	}
	switch {
	case strings.HasPrefix(r.rest, "true"), strings.HasPrefix(r.rest, "null"):
		r.rest = r.rest[4:]
	case strings.HasPrefix(r.rest, "false"):
		r.rest = r.rest[5:]
	case strings.HasPrefix(r.rest, `"`):
		_, ok := r.text()
		return ok
	default:
		_, ok := r.seconds()
		return ok
	}
	return true
}

func nonblank(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

func (r *queueReader) key() (string, bool) {
	r.space()
	// Callers match these raw bytes against literal names. skipMetadata
	// must validate the key before accepting any other spelling.
	if !r.take('"') {
		return "", false
	}
	key, rest, ok := strings.Cut(r.rest, `"`)
	if !ok {
		return "", false
	}
	if len(rest) > 1 && rest[0] == ':' && rest[1] > ' ' {
		r.rest = rest[1:]
		return key, true
	}
	r.rest = rest
	r.space()
	if !r.take(':') {
		return "", false
	}
	r.space()
	return key, true
}

func (r *queueReader) text() (string, bool) {
	if !r.take('"') {
		return "", false
	}
	for i := 0; i < len(r.rest); i++ {
		c := r.rest[i]
		if c == '"' {
			value := r.rest[:i]
			r.rest = r.rest[i+1:]
			return value, true
		}
		if c < ' ' || c == '\\' || c >= utf8.RuneSelf {
			return r.complexText(i)
		}
	}
	return "", false
}

// Restrict direct conversion to nonnegative integers that fit on all
// platforms. The full decoder handles fractions, signs and exponents.
func (r *queueReader) seconds() (int, bool) {
	if r.take('0') {
		return 0, true
	}
	n := 0
	for i := 0; i < len(r.rest) && i <= 9; i++ {
		digit := r.rest[i] - '0'
		if digit > 9 {
			r.rest = r.rest[i:]
			return n, i != 0
		}
		n = n*10 + int(digit)
	}
	return 0, false
}

// complexText handles non-ASCII text and ordinary escaped punctuation.
// Leave Unicode escapes and invalid UTF-8 replacement to encoding/json.
func (r *queueReader) complexText(i int) (string, bool) {
	// text already checked the ASCII prefix.
	complexStart := i
	var b strings.Builder
	start := 0
	for ; i < len(r.rest); i++ {
		c := r.rest[i]
		switch {
		case c == '"':
			value := r.rest[:i]
			if !utf8.ValidString(value[complexStart:]) {
				return "", false
			}
			if start > 0 {
				b.WriteString(value[start:])
				value = b.String()
			}
			r.rest = r.rest[i+1:]
			return value, true
		case c == '\\':
			if i+1 >= len(r.rest) {
				return "", false
			}
			if start == 0 {
				b.Grow(i + 32)
			}
			b.WriteString(r.rest[start:i])
			i++
			switch r.rest[i] {
			case '"', '/', '\\':
				b.WriteByte(r.rest[i])
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			default:
				return "", false
			}
			start = i + 1
		case c < ' ':
			return "", false
		}
	}
	return "", false
}
