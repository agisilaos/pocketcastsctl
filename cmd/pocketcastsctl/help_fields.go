package main

import (
	"fmt"
	"slices"
	"strings"
)

type jsonField struct{ path, kind, note string }

type fieldSection struct {
	commands []string
	preview  bool
	fields   []jsonField
}

// These paths describe successful JSON output. Shared fields are listed
// once, and preview fields are scoped separately from no-op reports.
var fieldGuide = []fieldSection{
	{commands: []string{"queue api stats"}, fields: []jsonField{
		{".total", "number", "Matching occurrences after paging, including repeated episodes."},
		{".unique_episodes", "number", "Different episode IDs on the page, ignoring case and outer whitespace."},
		{".repeated_entries", "number", "Occurrences after the first of each episode on this page."},
		{".shows", "number", "Different nonempty podcast IDs, ignoring case and outer whitespace."},
		{".missing_show", "number", "Entries without a podcast ID. These do not contribute to the distinct show count."},
		{".unplayed", "number", "Entries with no positive saved position in this snapshot."},
		{".in_progress", "number", "Entries with a saved position. Each repeated occurrence counts."},
		{".conflicting_progress", "number", "Entries whose saved positions disagree. Neither progress filter includes these."},
		{".missing_audio_url", "number", "Entries with a blank audio URL. A supplied URL may still be unplayable."},
		{".missing_published", "number", "Entries with blank publication text. Nonempty dates are not validated."},
		{".first_position", "number", "Original one-based position of the first match on the page, or zero when empty."},
		{".last_position", "number", "Original one-based position of the last match on the page, or zero when empty."},
	}},
	{commands: []string{"queue api ls"}, fields: []jsonField{
		{".[].uuid", "string", "Full episode ID as returned by the API. Repeated occurrences can share this ID."},
		{".[].podcast", "string", "Podcast ID for --show-id. Can be empty when the show is unknown."},
		{".[].published", "string", "Publication text from the API. Check for an empty or malformed date before parsing."},
		{".[].title", "string", "Episode title before terminal truncation or the untitled fallback."},
		{".[].url", "string", "Episode audio URL when supplied. Treat signed URLs as private."},
	}},
	{commands: []string{"queue ls"}, fields: []jsonField{
		{".[].href", "string", "Episode link discovered in the Web Player tab. This is a page address."},
		{".[].title", "string", "Visible link title. It can differ from the account queue title."},
	}},
	{commands: []string{"web status"}, fields: []jsonField{
		{".state", "string", "Player observation such as playing, paused, loading, transition, no_episode or unknown."},
		{".episode_title", "string?", "Episode name from the selected tab, omitted when unavailable."},
		{".podcast_title", "string?", "Show name from the selected tab, omitted when unavailable."},
		{".position_seconds", "number?", "Elapsed playback time in seconds. Missing differs from zero."},
		{".duration_seconds", "number?", "Episode length in seconds when reported by the player."},
		{".progress_percent", "number?", "Playback progress in percentage points when available."},
	}},
	{commands: []string{"local status"}, fields: []jsonField{
		{".status", "string", "State of CLI-managed local playback. A stopped player has no title or player fields."},
		{".player", "string?", "Local playback backend when active or paused."},
		{".title", "string?", "Local episode title when active or paused."},
	}},
	{commands: []string{"queue api bump", "queue api move", "queue api dedupe"}, preview: true, fields: []jsonField{
		{".action", "string", "Requested operation, one of bump, move or dedupe."},
		{".changed", "boolean", "True if the proposed queue would differ. This does not confirm a write."},
		{".current_count", "number", "Number of queue entries before the proposed operation, including repeats."},
		{".target_count", "number", "Queue length after the proposed changes. Moves preserve the length."},
		{".dry_run", "boolean", "True for this preview format. A no-op outside preview uses a shorter report."},
		{".selector", "string", "Original selector for a bump or move. Empty for dedupe."},
		{".from_index", "number", "One-based original position for a bump or move. Zero for dedupe."},
		{".to_index", "number", "One-based destination. Bump uses one and dedupe uses zero."},
		{".uuid", "string", "Full ID of the selected episode. Empty for dedupe."},
		{".title", "string", "Selected episode title with an untitled fallback. Empty for dedupe."},
		{".removed_uuids", "array|null", "Repeated IDs after the first occurrence in a dedupe preview. Null for moves and bumps."},
	}},
	{commands: []string{"har summarize", "har graphql"}, fields: []jsonField{
		{".hostFilter", "string", "Host filter supplied to the report. An empty string includes all hosts."},
		{".total", "number", "Number of capture entries before filtering, including unusable URLs."},
		{".matched", "number", "Requests accepted by host, method and path before grouping. Includes non-GraphQL traffic."},
	}},
	{commands: []string{"har summarize"}, fields: []jsonField{
		{".endpoints", "array", "Array of endpoint groups after any count threshold and ranking."},
		{".endpoints[].host", "string", "Lowercase hostname without the port."},
		{".endpoints[].method", "string", "HTTP method normalized to uppercase."},
		{".endpoints[].path", "string", "Escaped URL path without the query or fragment."},
		{".endpoints[].count", "number", "Number of requests for this host, method and path."},
		{".endpoints[].hints", "array?", "Optional list of indicators observed across the group. No header values are included."},
	}},
	{commands: []string{"har graphql"}, fields: []jsonField{
		{".ops", "array", "Array of named operations after count filtering and ranking."},
		{".ops[].operationName", "string", "Name from the JSON body, grouped separately for each path."},
		{".ops[].path", "string", "Escaped path. Matching hosts with the same path and operation name share a group."},
		{".ops[].count", "number", "Requests with this operation name and path, independent of variable values."},
		{".ops[].variableKeys", "array?", "Sorted top-level variable names across the group. Omitted when empty."},
		{".unknown", "array?", "Optional array of distinct unnamed query paths. Positive --top or --min-count excludes these."},
		{".unknown[]?.path", "string", "One escaped path with an unnamed query. No frequency is recorded."},
	}},
	{commands: []string{"auth status"}, fields: []jsonField{
		{".account_id", "string?", "Account identifier when available. Keep it private."},
		{".api_headers_count", "number", "Number of configured API header values that contain non-whitespace text."},
		{".authorization_present", "boolean", "Whether the CLI loaded an API credential. This does not establish API access."},
		{".authorization_verified", "boolean", "Always false for offline status. Use auth verify to check API access."},
		{".browser", "string", "Configured browser selection, independent of the API credential source."},
		{".config_path", "string", "Configuration location with user path redaction applied."},
		{".email", "string?", "Account email when available. Redact before sharing."},
		{".error", "string?", "Optional session loading error. Missing credentials alone do not set it."},
		{".method", "string?", "Sign-in method when available in session metadata."},
		{".scope", "string?", "Session scope when known. Distinct from the browser profile."},
		{".source", "string", "Credential source selected for this invocation."},
		{".token_expiry_known", "boolean", "True when a positive expiration time is available."},
		{".token_expiry_unix", "number?", "Expiration in seconds since the Unix epoch, omitted if unknown."},
		{".token_seconds_remaining", "number?", "Seconds until expiry at inspection time. Can be negative and is omitted if unknown."},
		{".url_contains", "string", "Configured substring for finding a Web Player tab."},
	}},
}

func (section fieldSection) modes() string {
	if section.preview {
		return "--dry-run --json"
	}
	return "--json"
}

func (cli commandHost) printFieldGuide(words []string) int {
	out := cli.checkedStdout()
	found := false
	for _, section := range fieldGuide {
		names := strings.Join(section.commands, ", ")
		modes := section.modes()
		started := false
		for _, field := range section.fields {
			if !matchesHelp(words, names+" "+field.path+" "+field.kind+" "+field.note, modes) {
				continue
			}
			if !started {
				if !found {
					fmt.Fprintln(out, "JSON fields (jq paths, ? after a type means optional)")
				}
				fmt.Fprintf(out, "\n%s  (%s)\n", names, modes)
				found, started = true, true
			}
			if _, err := fmt.Fprintf(out, "  %-27s %-11s %s\n", field.path, field.kind, field.note); err != nil {
				return cli.outputStatus("help", out.err)
			}
		}
	}
	if !found {
		fmt.Fprintln(out, "No documented fields matched. Try fewer words or run pocketcastsctl help --fields.")
	}
	return cli.outputStatus("help", out.err)
}

func fieldTerms() []string {
	var terms []string
	for _, section := range fieldGuide {
		terms = append(terms, strings.Fields(section.modes())...)
		for _, name := range section.commands {
			terms = append(terms, strings.Fields(name)...)
		}
		for _, field := range section.fields {
			terms = append(terms, field.path[strings.LastIndexByte(field.path, '.')+1:])
		}
	}
	slices.Sort(terms)
	return slices.Compact(terms)
}
