package main

import (
	"fmt"
	"iter"
	"slices"
	"strings"
)

type jsonField struct{ path, kind, note string }

type fieldSection struct {
	commands []string
	modifier string
	fields   []jsonField
}

// These reports use the same field names for table cells and JSON.
func groupedJSONFields(command, prefix string) []jsonField {
	var fields []jsonField
	for _, field := range plainTables[command].fields {
		kind, note := columnType(command, field.name), field.note
		if command == "har statuses" {
			switch field.name {
			case "host":
				kind, note = "string?", "Hostname, omitted unless grouping with --by-host."
			case "method":
				kind, note = "string?", "Method, omitted when unavailable or grouping without --by-method."
			}
		}
		fields = append(fields, jsonField{prefix + field.name, kind, note})
	}
	return fields
}

// Shared fields appear once. Modifiers distinguish reports with different
// shapes, such as a single Doctor explanation and a list of diagnostics.
var fieldGuide = []fieldSection{
	{commands: []string{"queue inspect"}, fields: append([]jsonField{
		{".total", "number", "Occurrences in the saved export."},
		{".matched", "number", "Occurrences selected by podcast ID before indicator thresholds."},
		{".rows", "array", "Indicators after filtering and optional ranking. Their counts may overlap."},
	}, groupedJSONFields("queue inspect", ".rows[].")...)},
	{commands: []string{"queue compare"}, fields: append([]jsonField{
		{".before_total", "number", "Number of baseline occurrences."},
		{".after_total", "number", "Number of current occurrences."},
		{".net", "number", "Current length minus baseline length."},
		{".added", "number", "Current occurrences without a baseline pair."},
		{".removed", "number", "Baseline occurrences without a current pair."},
		{".retained", "number", "Paired occurrences including repeated IDs."},
		{".new_episodes", "number", "Distinct episode IDs found only in the current export."},
		{".lost_episodes", "number", "Distinct episode IDs found only in the baseline."},
		{".new_shows", "number", "Distinct nonblank podcast IDs found only in the current export."},
		{".lost_shows", "number", "Distinct nonblank podcast IDs found only in the baseline."},
		{".added_repeats", "number", "Added occurrences beyond the first copy of an ID."},
		{".removed_repeats", "number", "Removed occurrences beyond the first copy of an ID."},
		{".earlier", "number", "Retained occurrences at a smaller position."},
		{".later", "number", "Retained occurrences at a larger position."},
		{".stationary", "number", "Retained occurrences at the same position, including metadata edits."},
		{".rank_changed", "number", "Retained occurrences whose rank among paired entries changed."},
		{".metadata_changed", "number", "Paired occurrences with at least one changed metadata field."},
		{".title_changed", "number", "Paired occurrences with different title text."},
		{".audio_changed", "number", "Paired occurrences with different audio URL text, including query changes."},
		{".show_changed", "number", "Paired occurrences with a different normalized podcast ID."},
		{".published_changed", "number", "Paired occurrences with different publication text."},
		{".matched", "number", "Rows matching all filters before offset and limit."},
		{".rows", "array", "Occurrence comparison rows after filtering, ordering and paging."},
	}, groupedJSONFields("queue compare", ".rows[].")...)},
	{commands: []string{"help"}, modifier: "--json-values", fields: []jsonField{
		{".[].flag", "string", "Long option accepting this choice."},
		{".[].value", "string", "Literal argument to pass after the option."},
		{".[].guidance", "string", "When to choose this value."},
		{".[].commands", "array", "Canonical commands accepting this flag and value."},
	}},
	{commands: []string{"config sources"}, fields: groupedJSONFields("config sources", ".[].")},
	{commands: []string{"queue api periods"}, fields: groupedJSONFields("queue api periods", ".[].")},
	{commands: []string{"queue api repeats"}, fields: groupedJSONFields("queue api repeats", ".[].")},
	{commands: []string{"queue api shows"}, fields: groupedJSONFields("queue api shows", ".[].")},
	{commands: []string{"help"}, modifier: "--json-layout", fields: []jsonField{
		{".[].command", "string", "Canonical command path for the plain report."},
		{".[].options", "array", "Output selectors for this layout. A command may also need operands."},
		{".[].format", "string", "Table for selectable columns, jsonl for JSON Lines, row for fixed columns, keys for key/value pairs or line for a single value."},
		{".[].name", "string", "Column name, key pattern or label for an unkeyed value."},
		{".[].value_type", "string?", "JSON Lines cell type when searching layouts with --jsonl. Nullable numbers include unavailable positions, missing show counts and unnamed operation counts."},
		{".[].position", "number?", "One-based default column number. Absent for opt-in columns, keys and single values."},
		{".[].description", "string", "How to read the cell or recognize an absent value."},
	}},
	{commands: []string{"help"}, modifier: "--json", fields: []jsonField{
		{".[].command", "string", "Canonical command path, excluding the executable and shortcuts."},
		{".[].summary", "string", "Short task description used when searching help."},
		{".[].usage", "string", "Command synopsis, which can include additional lines of usage guidance."},
		{".[].aliases", "array?", "Alternative invocation paths, including shortcuts with a mode flag. Deprecated spellings are excluded."},
	}},
	{commands: []string{"help"}, modifier: "--json-flags", fields: []jsonField{
		{".[].flag", "string", "Long option name including both leading hyphens."},
		{".[].description", "string", "Effect of the option within this group of commands."},
		{".[].commands", "array", "Sorted canonical commands matching this flag meaning and the current search."},
		{".[].takes_value", "boolean", "True if the option expects an argument. Boolean switches can stand alone."},
		{".[].value_hint", "string?", "Human guidance on supplying an argument, absent for switches."},
	}},
	{commands: []string{"help"}, modifier: "--json-examples", fields: []jsonField{
		{".[].task", "string", "Goal of the example, searchable alongside its arguments."},
		{".[].args", "array", "Ordered literal arguments without the executable. Replace sample inputs before use."},
	}},
	{commands: []string{"help"}, modifier: "--json-fields", fields: []jsonField{
		{".[].commands", "array", "Canonical commands sharing the report field."},
		{".[].options", "array", "Output selectors for this report shape. Required operands are separate."},
		{".[].path", "string", "jq expression relative to the complete report, including any array iteration."},
		{".[].type", "string", "JSON type when the value is present and non-null."},
		{".[].optional", "boolean", "True if the key can be absent from its parent."},
		{".[].nullable", "boolean", "True if an explicit JSON null is a documented value."},
		{".[].description", "string", "Meaning of the value and any relevant units or interpretation limits."},
	}},
	{commands: []string{"auth login", "auth refresh", "auth import-browser", "auth logout"}, modifier: "", fields: []jsonField{
		{".command", "string", "Authentication operation that completed successfully."},
		{".status", "string", "The value ok indicates success. Check the process exit code for failures."},
	}},
	{commands: []string{"auth login", "auth refresh", "auth import-browser"}, modifier: "", fields: []jsonField{
		{".method", "string", "Sign-in method recorded for the resulting session."},
		{".scope", "string", "Access scope reported for the resulting session."},
		{".email", "string?", "Session email when available. Remove personal data before sharing."},
		{".expires_at", "number?", "Positive Unix expiry timestamp in seconds. Omission does not establish permanent access."},
		{".browser", "string?", "Browser selected as the session source during import only."},
		{".profile", "string?", "Browser profile name reported by an import when available."},
	}},
	{commands: []string{"auth logout"}, modifier: "", fields: []jsonField{
		{".warning", "string?", "A token from the environment still overrides saved sessions after logout."},
	}},
	{commands: []string{"config show"}, modifier: "--saved", fields: []jsonField{
		{".browser", "string?", "Stored browser choice before defaults and environment overrides."},
		{".browser_app", "string?", "Saved macOS application name. An empty string differs from an absent key."},
		{".url_contains", "string?", "Stored substring for selecting a Web Player tab."},
		{".api_base_url", "string?", "Saved API address. Sensitive or invalid addresses can be masked."},
		{".api_headers", "object?", "Stored header names with nonblank values masked by default."},
		{".auth", "object?", "Stored session metadata. Its presence does not verify API access."},
		{".auth.session_key", "string?", "Credential store reference for the saved session. This is not a bearer token."},
		{".auth.account_id", "string?", "Stored account identifier, which can be personal information."},
		{".auth.email", "string?", "Stored account address. Redaction of API headers does not hide this field."},
		{".auth.method", "string?", "Method recorded when saving the session."},
		{".auth.scope", "string?", "Stored scope, which can differ from the scope of an environment override."},
		{".auth.expires_at", "number?", "Saved Unix expiry time in seconds, independent of the current credential source."},
	}},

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
	{commands: []string{"queue api bump", "queue api move", "queue api dedupe"}, modifier: "--dry-run", fields: []jsonField{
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
	{commands: []string{"har summarize", "har graphql", "har hosts", "har statuses"}, fields: []jsonField{
		{".hostFilter", "string", "Host filter supplied to the report. An empty string includes all hosts."},
		{".total", "number", "Number of capture entries before filtering, including unusable URLs."},
		{".matched", "number", "Requests accepted by host, method, status and path before grouping. Includes non-GraphQL traffic."},
	}},
	{commands: []string{"har timeline"}, fields: append([]jsonField{
		{".total", "number", "Capture entries before request filtering."},
		{".matched", "number", "Entries passing the request filters before time selection."},
		{".missing_start", "number", "Matched entries with absent, null or blank startedDateTime."},
		{".invalid_start", "number", "Matched entries with malformed or unsupported timestamps."},
		{".before_range", "number", "Matched entries starting before --from."},
		{".after_range", "number", "Matched entries starting at or after --until."},
		{".included", "number", "Starts in range before sample thresholds and limits."},
		{".windows", "number", "Occupied UTC windows before thresholds and limits."},
		{".measure", "string", "Selected timing or size field."},
		{".unit", "string", "ms for timings or bytes for sizes."},
		{".window", "string", "Fixed UTC window width."},
		{".rows", "array", "Nonempty windows remaining after thresholds and limits."},
	}, groupedJSONFields("har timeline", ".rows[].")...)},
	{commands: []string{"har measures"}, fields: append([]jsonField{
		{".total", "number", "Capture entries before filters."},
		{".matched", "number", "Entries passing filters, including missing samples and groups hidden by ranking."},
		{".measure", "string", "Selected duration or byte measurement."},
		{".unit", "string", "ms for durations or bytes for sizes."},
		{".group", "string", "Grouping dimension or all for an aggregate."},
		{".rows", "array", "Groups after sample thresholds and ranking. Statistics are null without usable samples."},
	}, groupedJSONFields("har measures", ".rows[].")...)},
	{commands: []string{"har compare"}, fields: append([]jsonField{
		{".before_total", "number", "Baseline entries before filtering."},
		{".after_total", "number", "Current entries before filtering."},
		{".before_matched", "number", "Baseline denominator after request filters."},
		{".after_matched", "number", "Current denominator after request filters."},
		{".rows", "array", "Compared metrics after thresholds, ranking and limits."},
	}, groupedJSONFields("har compare", ".rows[].")...)},
	{commands: []string{"har stats"}, fields: append([]jsonField{
		{".total", "number", "Capture entries before filtering, including unusable URLs."},
		{".matched", "number", "Entries matching request filters before metric selection and ranking."},
		{".metrics", "array", "Indicators in catalog order unless ranked. Zero counts appear by default."},
	}, groupedJSONFields("har stats", ".metrics[].")...)},
	{commands: []string{"har statuses"}, fields: append([]jsonField{
		{".byHost", "boolean", "True when each hostname forms a separate group per status."},
		{".byMethod", "boolean", "True when each method forms a separate group per status."},
		{".statuses", "array", "Status groups after threshold and ranking, with unknown sorting after numeric codes on ties."},
	}, groupedJSONFields("har statuses", ".statuses[].")...)},
	{commands: []string{"har hosts"}, fields: []jsonField{
		{".hosts", "array", "Hosts left after minimum count and ranking, in hostname order unless ranked."},
		{".hosts[].host", "string", "Lowercase hostname shared by all ports and schemes."},
		{".hosts[].count", "number", "All matching entries for this host, including unknown responses."},
		{".hosts[].informational", "number", "Responses with an informational status (100–199)."},
		{".hosts[].success", "number", "Successful HTTP responses (200–299). Application errors can still occur."},
		{".hosts[].redirect", "number", "Redirection statuses (300–399), including 304 Not Modified."},
		{".hosts[].clientError", "number", "Client errors (400–499), including rate limiting with 429."},
		{".hosts[].serverError", "number", "Server errors (500–599), including gateway failures."},
		{".hosts[].unknown", "number", "Entries without a status or with one outside 100–599."},
	}},
	{commands: []string{"har summarize"}, fields: []jsonField{
		{".endpoints", "array", "Array of endpoint groups after any count threshold and ranking."},
		{".endpoints[].host", "string", "Lowercase hostname without the port."},
		{".endpoints[].method", "string", "HTTP method normalized to uppercase."},
		{".endpoints[].path", "string", "Escaped URL path without the query or fragment."},
		{".endpoints[].count", "number", "Requests for this host, method and path after filtering. Different statuses can share a count."},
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
	{commands: []string{"now"}, fields: []jsonField{
		{".generated_at", "string", "RFC3339 timestamp recorded when collection starts, before the probes finish."},
		{".web", "object", "Web Player observation, separate from CLI-managed local playback."},
		{".web.status", "string", "Web Player state. Check .web.error when the state is unknown."},
		{".web.episode_title", "string?", "Episode name reported by the selected Web Player tab, when available."},
		{".web.podcast_title", "string?", "Podcast name from the selected tab, when available."},
		{".web.position_seconds", "number?", "Elapsed Web Player time in seconds. Zero is a reported position."},
		{".web.duration_seconds", "number?", "Web episode length in seconds, omitted when unavailable."},
		{".web.progress_percent", "number?", "Web Player progress in percentage points when available."},
		{".web.error", "string?", "Problem reading the Web Player, such as a missing browser automation tool."},
		{".local", "object", "Observation of the local player managed by this CLI."},
		{".local.status", "string", "Local state such as playing, paused, stopped or error."},
		{".local.title", "string?", "Trimmed title of the active or paused local episode when known."},
		{".local.error", "string?", "Reason local playback could not be inspected. An error differs from stopped."},
		{".queue", "object", "Account Up Next summary. Check its status before interpreting counts."},
		{".queue.status", "string", "Ready and empty are known results. Unauthorized and unavailable are failures."},
		{".queue.total", "number", "Up Next occurrences including repeats. Zero can also mean the queue was unreadable."},
		{".queue.next_title", "string?", "Trimmed title of the first Up Next entry when available."},
		{".queue.in_progress_count", "number", "Distinct queued episode IDs with saved progress. Repeats count once."},
		{".queue.error", "string?", "Reason the account queue could not be loaded or parsed."},
		{".auth", "object", "API credential state. Use --verify-auth to request a verification result."},
		{".auth.status", "string", "Configured means credentials loaded. Verified requires a successful API check."},
		{".auth.authorization_present", "boolean", "True when an API credential loaded, even if the server later rejected it."},
		{".auth.source", "string?", "Selected API credential source, when available."},
		{".auth.method", "string?", "Sign-in method recorded for the loaded API credential."},
		{".auth.token_expiry_known", "boolean", "Whether a positive expiration time was found in the session."},
		{".auth.token_expiry_unix", "number?", "Known expiration time in seconds since the Unix epoch."},
		{".auth.error", "string?", "Reason credential lookup or requested verification failed."},
		{".actions", "array", "Suggested commands for display. Review them before running any action."},
		{".warnings", "array?", "Additional notices about local playback or rejected environment credentials."},
		{".meta", "object?", "Dashboard metadata can include the configuration path. Redact it before sharing."},
	}},
	{commands: []string{"doctor"}, fields: []jsonField{
		{".mode", "string", "Quick skips API validation. Full checks may refresh saved credentials."},
		{".status", "string", "Most severe check result before repairs. Also inspect repair outcomes and the exit code."},
		{".checks", "array", "Individual diagnostic results in report order."},
		{".checks[].id", "string", "Name identifying the check that ran."},
		{".checks[].status", "string", "Outcome of one check, reported as ok, warn or fail."},
		{".checks[].code", "string?", "Diagnostic code for doctor explain, when assigned."},
		{".checks[].message", "string", "Human-readable observation. Prefer code and status for branching."},
		{".checks[].hint", "string?", "Suggested next step when the check has recovery guidance."},
		{".counts", "object", "Check totals before repairs. Repair attempts have separate outcomes."},
		{".counts.ok", "number", "Number of successful checks."},
		{".counts.warn", "number", "Number of warnings. Warnings alone do not cause a failing exit."},
		{".counts.fail", "number", "Number of failed checks, each of which makes Doctor exit unsuccessfully."},
		{".suggested_fixes", "array", "Distinct suggested commands from nonpassing checks. A suggestion does not mean it ran."},
		{".applied_fixes", "array?", "Repair attempts made with --fix --apply. Omitted when none were attempted."},
		{".applied_fixes[]?.action", "string", "Identifier of the attempted repair."},
		{".applied_fixes[]?.command", "string", "Command associated with the attempted repair."},
		{".applied_fixes[]?.status", "string", "Repair outcome. A failed repair can produce exit 1 independently of check counts."},
		{".applied_fixes[]?.message", "string", "Details of the repair outcome."},
	}},
	{commands: []string{"doctor explain"}, fields: []jsonField{
		{".code", "string", "Diagnostic identifier supplied for the single-code lookup."},
		{".title", "string", "Short label for the selected diagnostic."},
		{".description", "string", "Meaning of the diagnostic, independent of the current check results."},
		{".fix", "string", "Recovery advice for this code. Lookup does not apply the fix."},
	}},
	{commands: []string{"doctor explain"}, modifier: "--list", fields: []jsonField{
		{".[].code", "string", "Matching identifier to pass to doctor explain for recovery advice."},
		{".[].title", "string", "Short label for a matching diagnostic."},
		{".[].description", "string", "Catalog description searched along with the code and title."},
	}},
	{commands: []string{"setup", "setup run", "setup auth", "setup check", "setup verify"}, fields: []jsonField{
		{".command", "string", "Selected setup subcommand. Bare setup uses run."},
		{".mode", "string", "Prompt policy. JSON output selects agentic mode without interactive prompts."},
		{".status", "string", "Aggregate result. A warning or skipped step can yield warn even on exit 0."},
		{".api_verified", "boolean?", "True for successful verification. Run and verify include this key even when verification fails or is skipped."},
		{".steps", "array", "Completed or attempted steps in execution order."},
		{".steps[].id", "string", "Step identifier, such as check, auth or verify."},
		{".steps[].status", "string", "Individual outcome, including skip when a step did not run."},
		{".steps[].message", "string", "Description of the step outcome."},
		{".steps[].hint", "string?", "Step-specific recovery guidance when available."},
		{".next", "array?", "Suggested follow-up commands for review. These are display strings."},
		{".error", "string?", "Message of the failing step, omitted when no step failed."},
	}},
	{commands: []string{"auth verify"}, fields: []jsonField{
		{".status", "string", "Verification outcome, one of ok, unauthorized, unverified or fail."},
		{".verified", "boolean", "True only when verification returned ok."},
		{".error", "string?", "Failure details when verification did not succeed."},
		{".persistence_outcome", "string?", "Partial credential persistence outcome when saving refreshed credentials encountered a problem."},
	}},
}

func (section fieldSection) modes() string {
	if section.commands[0] == "help" {
		return section.modifier
	}
	if section.modifier != "" {
		return section.modifier + " --json"
	}
	return "--json"
}

func (section fieldSection) matching(words []string) iter.Seq[jsonField] {
	return func(yield func(jsonField) bool) {
		names := strings.Join(section.commands, ", ")
		modes := section.modes()
		for _, field := range section.fields {
			if len(words) > 0 && !matchesHelp(words, names+" "+field.path+" "+field.kind+" "+field.note, modes) {
				continue
			}
			if !yield(field) {
				return
			}
		}
	}
}

type fieldDescription struct {
	Commands    []string `json:"commands"`
	Options     []string `json:"options"`
	Path        string   `json:"path"`
	Type        string   `json:"type"`
	Optional    bool     `json:"optional"`
	Nullable    bool     `json:"nullable"`
	Description string   `json:"description"`
}

func (cli commandHost) exportFieldGuide(words []string) int {
	rows := make([]fieldDescription, 0)
	for _, section := range fieldGuide {
		options := strings.Fields(section.modes())
		for field := range section.matching(words) {
			kind, optional := strings.CutSuffix(field.kind, "?")
			kind, nullable := strings.CutSuffix(kind, "|null")
			rows = append(rows, fieldDescription{
				Commands: section.commands, Options: options, Path: field.path,
				Type: kind, Optional: optional, Nullable: nullable, Description: field.note,
			})
		}
	}
	return cli.renderJSON("help", rows)
}

func (cli commandHost) printFieldGuide(words []string) int {
	out := cli.checkedStdout()
	found := false
	for _, section := range fieldGuide {
		started := false
		for field := range section.matching(words) {
			if !started {
				if !found {
					fmt.Fprintln(out, "JSON fields (jq paths, ? after a type means optional)")
				}
				fmt.Fprintf(out, "\n%s  (%s)\n", strings.Join(section.commands, ", "), section.modes())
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
