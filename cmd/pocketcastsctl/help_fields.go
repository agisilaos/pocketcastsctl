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
		fields = append(fields, jsonField{prefix + field.name, kind, note})
	}
	return fields
}

// Shared fields appear once. Modifiers distinguish reports with different
// shapes, such as a single Doctor explanation and a list of diagnostics.
var fieldGuide = []fieldSection{
	{commands: []string{"config sources"}, fields: []jsonField{
		{".[].setting", "string", "Stable setting name."},
		{".[].source", "string", "Selected layer or credential source before command flags. No availability check."},
		{".[].saved", "string", "File presence for profile, absent, empty or set for saved fields, n/a for derived settings."},
		{".[].environment", "string", "Variable name, even if inactive. Empty for saved-only settings."},
		{".[].description", "string", "What this setting controls."},
	}},
	{commands: []string{"queue shows"}, fields: groupedJSONFields("queue shows", ".[].")},
	{commands: []string{"help"}, modifier: "--json-layout", fields: []jsonField{
		{".[].command", "string", "Canonical command path for the plain report."},
		{".[].options", "array", "Output selectors for this layout. A command may also need operands."},
		{".[].format", "string", "Table for selectable columns, jsonl for JSON Lines, row for fixed columns, keys for key/value pairs or line for a single value."},
		{".[].name", "string", "Column name, key pattern or label for an unkeyed value."},
		{".[].jq", "string?", "With --json in a layout search, the jq filter for the corresponding raw JSON value. Plain formatting can differ."},
		{".[].guard", "string?", "With guard.all, a jq test for one selected JSON Lines column on a single row."},
		{".[].value_type", "string?", "JSON Lines cell type when searching layouts with --jsonl. Nullable numbers include unavailable positions, missing show counts and unnamed operation counts."},
		{".[].position", "number?", "One-based default column number. Absent for opt-in columns, keys and single values."},
		{".[].description", "string", "How to read the cell or recognize an absent value."},
	}},
	{commands: []string{"help"}, modifier: "--json", fields: []jsonField{
		{".[].command", "string", "Canonical command path, excluding the executable and shortcuts."},
		{".[].summary", "string", "Short task description used when searching help."},
		{".[].usage", "string", "Command synopsis, which can include additional lines of usage guidance."},
		{".[].plan", "object?", "Operational guidance requested by a plan selector."},
		{".[].plan.topic", "string", "Primary command group for plan searches."},
		{".[].plan.before", "string", "Inputs or conditions to consider before running the command."},
		{".[].plan.effect", "string", "What running the command can do, including mode-dependent behavior."},
		{".[].plan.check", "string?", "Follow-up guidance where available. No check has been run."},
		{".[].aliases", "array?", "Alternative invocation paths, including shortcuts with a mode flag. Deprecated spellings are excluded."},
	}},
	{commands: []string{"help"}, modifier: "--json-flags", fields: []jsonField{
		{".[].flag", "string", "Long option name including both leading hyphens."},
		{".[].description", "string", "Effect of the option within this group of commands."},
		{".[].commands", "array", "Sorted canonical commands matching this flag meaning and the current search."},
		{".[].takes_value", "boolean", "True if the option expects an argument. Boolean switches can stand alone."},
		{".[].conflicts", "array?", "With an exact cmd. selector, other active flags excluded by this command. Value-dependent rules can still apply."},
		{".[].condition", "string?", "Additional usage guidance for an exact command search, including prerequisites and output precedence."},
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
		{".[].values", "object?", "Known string values and meanings when a value selector is used. Other values may be added."},
		{".[].guard", "string?", "With a guard selector, a jq test for the field on the complete report."},
		{".[].recipe", "object?", "Example for the complete report on jq searches."},
		{".[].recipe.category", "string", "Group of related jq tasks."},
		{".[].recipe.task", "string", "What the filter computes."},
		{".[].recipe.filter", "string", "Literal jq program without shell quoting."},
		{".[].sample", "object?", "Worked example only for sample searches."},
		{".[].sample.input", "string", "Minimal synthetic report as JSON text."},
		{".[].sample.output", "string", "Compact JSON text or an empty string for no output."},
		{".[].sample.kind", "string", "Result type or none when the filter emits no rows."},
		{".[].sample.note", "string", "Reason for the illustrated result."},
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

	{commands: []string{"queue stats"}, fields: []jsonField{
		{".total", "number", "Matching queue entries."},
		{".shows", "number", "Different nonempty podcast IDs, ignoring case and outer whitespace."},
		{".missing_show", "number", "Entries without a podcast ID. These do not contribute to the distinct show count."},
		{".unplayed", "number", "Entries with no positive saved position in this snapshot."},
		{".in_progress", "number", "Entries with a saved position."},
		{".conflicting_progress", "number", "Entries whose saved positions disagree. Neither progress filter includes these."},
		{".missing_audio_url", "number", "Entries with a blank audio URL. A supplied URL may still be unplayable."},
		{".missing_published", "number", "Entries with blank publication text. Nonempty dates are not validated."},
		{".first_position", "number", "Original one-based position of the first match, or zero when empty."},
		{".last_position", "number", "Original one-based position of the last match, or zero when empty."},
	}},
	{commands: []string{"queue"}, fields: []jsonField{
		{".[].uuid", "string", "Full episode ID as returned by the API."},
		{".[].podcast", "string", "Podcast ID for --show-id. Can be empty when the show is unknown."},
		{".[].published", "string", "Publication text from the API. Check for an empty or malformed date before parsing."},
		{".[].title", "string", "Episode title before terminal truncation or the untitled fallback."},
		{".[].url", "string", "Episode audio URL when supplied. Treat signed URLs as private."},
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
		{".queue.total", "number", "Up Next entries. Zero can also mean the queue was unreadable."},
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
		{".counts", "object", "Check totals."},
		{".counts.ok", "number", "Number of successful checks."},
		{".counts.warn", "number", "Number of warnings. Warnings alone do not cause a failing exit."},
		{".counts.fail", "number", "Number of failed checks, each of which makes Doctor exit unsuccessfully."},
		{".suggested_fixes", "array", "Distinct suggested commands from nonpassing checks. A suggestion does not mean it ran."},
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
	{commands: []string{"setup"}, fields: []jsonField{
		{".command", "string", "Always run for the guided setup flow."},
		{".mode", "string", "Prompt policy. JSON output selects agentic mode without interactive prompts."},
		{".status", "string", "Aggregate result. A warning or skipped step can yield warn even on exit 0."},
		{".api_verified", "boolean", "True only if this invocation verified the API session."},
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

type fieldMatch struct {
	jsonField
	values map[string]string
	recipe *fieldRecipe
	sample *fieldSample
}

// searchWords splits on whitespace. Fold descriptions only if a term
// wasn't found in the lowercase command, path or type.
func (field fieldMatch) matches(terms []string, names string) bool {
	var description, task, example string
	contains := func(lower *string, raw, term string) bool {
		if *lower == "" {
			*lower = strings.ToLower(raw)
		}
		return strings.Contains(*lower, term)
	}
	for _, term := range terms {
		if strings.Contains(names, term) || strings.Contains(field.path, term) || strings.Contains(field.kind, term) ||
			contains(&description, field.note, term) ||
			field.recipe != nil && contains(&task, field.recipe.Task, term) ||
			field.sample != nil && contains(&example, field.sample.Note, term) {
			continue
		}
		return false
	}
	return true
}

func (section fieldSection) matching(q fieldQuery) iter.Seq[fieldMatch] {
	return func(yield func(fieldMatch) bool) {
		if q.invalid || q.command != "" && !slices.Contains(section.commands, q.command) {
			return
		}
		// Every field in the section accepts the same flags.
		modes := section.modes()
		if len(q.flags) > 0 && !matchesHelp(q.flags, "", modes) {
			return
		}
		names := strings.Join(section.commands, ", ")
		var report string
		if q.recipe != "" || q.value != "" {
			report = section.reportName()
		}
		for _, field := range section.fields {
			if q.key != "" && field.leaf() != q.key {
				continue
			}
			if q.kind != "" && strings.TrimSuffix(strings.TrimSuffix(field.kind, "?"), "|null") != q.kind {
				continue
			}
			if !q.guardMatches(field) {
				continue
			}
			match := fieldMatch{jsonField: field}
			if q.recipe != "" {
				key := report + " " + field.path
				match.recipe = fieldRecipes[key]
				if match.recipe == nil || q.recipe != "all" && q.recipe != match.recipe.Category {
					continue
				}
				if q.sample != "" {
					match.sample = fieldSamples[key]
					if match.sample == nil || q.sample != "all" && q.sample != match.sample.Kind {
						continue
					}
				}
			}
			if len(q.terms) > 0 && !match.matches(q.terms, names) {
				continue
			}
			match.values = q.values(report, field)
			if q.value != "" && len(match.values) == 0 {
				continue
			}
			if !yield(match) {
				return
			}
		}
	}
}

func (q fieldQuery) guardMatches(field jsonField) bool {
	return q.guard != "optional" && q.guard != "required" || strings.HasSuffix(field.kind, "?") == (q.guard == "optional")
}

type fieldDescription struct {
	Commands    []string          `json:"commands"`
	Options     []string          `json:"options"`
	Path        string            `json:"path"`
	Type        string            `json:"type"`
	Optional    bool              `json:"optional"`
	Nullable    bool              `json:"nullable"`
	Description string            `json:"description"`
	Values      map[string]string `json:"values,omitempty"`
	Recipe      *fieldRecipe      `json:"recipe,omitempty"`
	Sample      *fieldSample      `json:"sample,omitempty"`
	Guard       string            `json:"guard,omitempty"`
}

func (cli commandHost) exportFieldGuide(words []string) int {
	q := parseFieldQuery(words)
	capacity := 0
	if len(words) == 1 && q.recipe == "all" && (q.sample == "" || q.sample == "all") {
		capacity = len(fieldRecipes)
	} else if len(words) == 1 && q.recipe != "" && q.sample == "" {
		for _, recipe := range fieldRecipes {
			if recipe.Category == q.recipe {
				capacity++
			}
		}
	} else if len(words) == 0 || len(words) == 1 && !q.invalid && (q.command != "" || q.guard != "") {
		for _, section := range fieldGuide {
			if q.command != "" && !slices.Contains(section.commands, q.command) {
				continue
			}
			if q.guard == "optional" || q.guard == "required" {
				for _, f := range section.fields {
					if q.guardMatches(f) {
						capacity++
					}
				}
			} else {
				capacity += len(section.fields)
			}
		}
	}
	rows := make([]fieldDescription, 0, capacity)
	for _, section := range fieldGuide {
		var options []string
		for field := range section.matching(q) {
			if options == nil {
				options = strings.Fields(section.modes())
			}
			kind, optional := strings.CutSuffix(field.kind, "?")
			kind, nullable := strings.CutSuffix(kind, "|null")
			var guard string
			if q.guard != "" {
				guard = section.guard(field.jsonField)
			}
			rows = append(rows, fieldDescription{
				Commands: section.commands, Options: options, Path: field.path,
				Type: kind, Optional: optional, Nullable: nullable, Description: field.note,
				Values: field.values, Recipe: field.recipe, Sample: field.sample, Guard: guard,
			})
		}
	}
	return cli.renderJSON("help", rows)
}

func (cli commandHost) printFieldGuide(words []string) int {
	out := cli.checkedStdout()
	q := parseFieldQuery(words)
	found := false
	for _, section := range fieldGuide {
		started := false
		for field := range section.matching(q) {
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
			if q.guard != "" {
				if _, err := fmt.Fprintf(out, "    jq -e '%s'\n", section.guard(field.jsonField)); err != nil {
					return cli.outputStatus("help", out.err)
				}
			}
			if s := field.sample; s != nil {
				result := s.Output
				if s.Kind == "none" {
					result = "(no output)"
				}
				if _, err := fmt.Fprintf(out, "    [%s] %s\n    printf '%%s\\n' '%s' | jq -c '%s'\n    → %s\n    %s\n", field.recipe.Category, field.recipe.Task, s.Input, field.recipe.Filter, result, s.Note); err != nil {
					return cli.outputStatus("help", out.err)
				}
			} else if r := field.recipe; r != nil {
				if _, err := fmt.Fprintf(out, "    [%s] %s\n    jq '%s'\n", r.Category, r.Task, r.Filter); err != nil {
					return cli.outputStatus("help", out.err)
				}
			}
			if len(field.values) > 0 {
				printFieldValues(out, field.values)
				if out.err != nil {
					return cli.outputStatus("help", out.err)
				}
			}
		}
	}
	if !found {
		fmt.Fprintln(out, "No documented fields matched. Try fewer words or run pocketcastsctl help --fields.")
	}
	return cli.outputStatus("help", out.err)
}

func (field jsonField) leaf() string {
	return field.path[strings.LastIndexByte(field.path, '.')+1:]
}

func fieldTerms() []string {
	terms := []string{"guard.all", "guard.optional", "guard.required", "sample.all", "sample.none", "sample.null", "sample.object", "sample.string", "sample.array", "sample.boolean", "sample.number", "value.all", "jq.all", "jq.summary", "jq.check", "jq.count", "jq.select", "jq.convert", "type.object", "type.string", "type.boolean", "type.number", "type.array"}
	for _, section := range fieldGuide {
		terms = append(terms, strings.Fields(section.modes())...)
		for _, name := range section.commands {
			terms = append(terms, commandSelector(name))
			terms = append(terms, strings.Fields(name)...)
		}
		for _, field := range section.fields {
			terms = append(terms, field.leaf(), "key."+field.leaf())
			for _, v := range fieldValues(section.reportName(), field.path) {
				if !strings.Contains(v.value, "|") {
					terms = append(terms, "value."+v.value)
				}
			}
		}
	}
	slices.Sort(terms)
	return slices.Compact(terms)
}
