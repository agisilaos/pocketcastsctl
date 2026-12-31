package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// These are documented wire values, not an exhaustive validation schema.
// Reuse shared state descriptions without giving local status a dashboard error.
type fieldValue struct{ value, note string }

func fieldValues(report, path string) []fieldValue {
	switch report + " " + path {
	case "web status .state", "now .web.status":
		return []fieldValue{
			{"playing", "The Web Player reports active playback."},
			{"paused", "The episode is loaded and paused."},
			{"loading", "Playback is requested but the player is seeking or waiting for media."},
			{"transition", "Media ended or the player shows episode details without attached audio. Check again before acting on the title."},
			{"no_episode", "No current episode was detected."},
			{"unknown", "Playback could not be determined. Check for a lookup error."},
		}
	case "now .local.status":
		return []fieldValue{
			{"playing", "The managed player on this Mac is playing."},
			{"paused", "The local player retains an episode that can be resumed."},
			{"stopped", "No active managed playback. A title may be absent."},
			{"error", "Local status could not be read. Inspect .local.error."},
		}
	case "now .queue.status":
		return []fieldValue{
			{"ready", "A complete nonempty queue was read. Counts and next title describe this snapshot."},
			{"empty", "A successful read confirmed zero entries."},
			{"unauthorized", "The API session is missing or rejected. A zero total does not confirm an empty queue."},
			{"unavailable", "The queue could not be fetched or parsed completely. Inspect .queue.error before using counts."},
		}
	case "now .auth.status":
		return []fieldValue{
			{"missing", "No configured API session was found."},
			{"unavailable", "Credential lookup failed or was interrupted."},
			{"configured", "Credentials loaded locally. API acceptance has not been verified by this check."},
			{"verified", "The requested API check succeeded."},
			{"unauthorized", "Verification rejected the loaded session."},
			{"unverified", "The check was inconclusive. Inspect .auth.error before signing in again."},
		}
	case "auth verify .status":
		return []fieldValue{
			{"ok", "The API accepted the session and verified is true."},
			{"unauthorized", "Credentials are missing or the API rejected the request."},
			{"unverified", "A temporary failure prevented verification. Retry after checking connectivity."},
			{"fail", "Verification failed outside the unauthorized and transient cases. Read .error."},
		}
	case "auth status .source":
		return []fieldValue{
			{"none", "No usable session was resolved. Check .error for lookup failures."},
			{"environment", "An environment credential takes precedence over saved credentials."},
			{"keychain", "The CLI resolved a session from macOS Keychain."},
			{"legacy_config", "The CLI used a legacy Authorization header from the profile."},
		}
	case "config sources .[].setting":
		return []fieldValue{
			{"profile", "Location of the settings file. Check saved for file presence."},
			{"browser", "Preferred Web Player browser family."},
			{"browser_app", "macOS application name used for Web Player control."},
			{"url_contains", "URL substring used to select a Web Player tab."},
			{"api_base_url", "Destination for Pocket Casts API requests."},
			{"api_headers", "Additional request headers from the saved profile."},
			{"auth", "Saved session metadata, independent of the selected credential."},
			{"credential", "Selected credential source before any availability check."},
			{"queue_cache", "Preference for reusing recent Up Next listings."},
		}
	case "config sources .[].source":
		return []fieldValue{
			{"default", "No active override replaced the built-in setting."},
			{"saved", "The profile supplies the setting."},
			{"environment", "An environment variable supplies the active override."},
			{"none", "No API credential source was selected."},
			{"keychain", "A saved session points to Keychain. Availability is unchecked."},
			{"legacy_config", "A legacy credential was selected from saved headers."},
			{"conflicting_legacy_headers", "Legacy Authorization headers disagree. No single credential can be selected."},
		}
	case "config sources .[].saved":
		return []fieldValue{
			{"present", "The profile exists. This does not imply it contains a session."},
			{"absent", "The profile or individual setting is missing."},
			{"empty", "The setting is stored with an empty value."},
			{"set", "A nonempty value is stored, even if an override wins."},
			{"n/a", "This derived setting has no corresponding saved value."},
		}
	case "doctor .mode":
		return []fieldValue{
			{"quick", "Skip API validation while checking local requirements."},
			{"full", "Include API validation when possible. This can refresh the session."},
		}
	case "doctor .checks[].id":
		return []fieldValue{
			{"macos_automation", "Check for the osascript executable used by Web Player automation."},
			{"browser_config", "Validate the selected browser and control options."},
			{"browser_application", "Check whether the selected browser application is installed."},
			{"browser_javascript", "Inspect Dia launch settings for AppleScript JavaScript support."},
			{"config_file", "Check access to the selected configuration path."},
			{"api_session", "Inspect the configured session and credential source."},
			{"auth_validation", "Check API acceptance during full diagnostics."},
			{"local_player", "Look for a supported local audio player."},
			{"picker_optional", "Check for fzf. A basic prompt is available without it."},
		}
	case "doctor .status":
		return []fieldValue{
			{"ok", "All reported checks passed."},
			{"warn", "At least one check warned and none failed. Inspect the individual codes."},
			{"fail", "At least one check failed. Doctor exits unsuccessfully."},
		}
	case "doctor .checks[].status":
		return []fieldValue{
			{"ok", "This check passed independently of other checks."},
			{"warn", "This check found an issue that alone does not make Doctor fail."},
			{"fail", "This check makes the overall result fail. Look up its code with doctor explain."},
		}
	case "setup .steps[].id":
		return []fieldValue{
			{"check", "Inspect prerequisites before attempting sign-in."},
			{"auth", "Check or establish the API session."},
			{"config", "Report a settings or credential issue after reloading the profile."},
			{"verify", "Test whether the API accepts the configured session."},
			{"ready", "Setup reached the final completion step."},
		}
	case "setup .status":
		return []fieldValue{
			{"ok", "Every reported setup step succeeded."},
			{"warn", "A step warned or was skipped and no step failed. Check api_verified separately."},
			{"fail", "A setup step failed. Inspect .error and the step hint."},
		}
	case "setup .steps[].status":
		return []fieldValue{
			{"ok", "This step succeeded. Only a successful verify step establishes API verification."},
			{"warn", "This step reported a limitation. Inspect its message before continuing."},
			{"fail", "This step failed and makes the overall result fail."},
			{"skip", "The step did not run. Check its hint for missing input."},
		}
	case "help --json-layout .[].format":
		return []fieldValue{
			{"table", "Tab-separated columns with selectable names and an optional header."},
			{"jsonl", "One JSON object per line with selectable keys."},
			{"row", "Fixed tab-separated fields in position order."},
			{"keys", "Key and value separated by the first tab. Numbered keys can repeat with different indices."},
			{"line", "A single unkeyed value per line."},
		}
	case "help --json-layout .[].value_type":
		return []fieldValue{
			{"string", "A JSON string, including display text that can be blank."},
			{"boolean", "A JSON true or false value."},
			{"number", "A numeric cell. Zero is a reported value."},
			{"number|null", "A numeric cell or explicit null when no measurement is available."},
		}
	case "help --json-fields .[].type":
		return []fieldValue{
			{"string", "JSON text. Preserve identifiers as strings even if they look numeric."},
			{"boolean", "A true or false value. False differs from a missing key."},
			{"number", "A JSON number. Consult the field description for units."},
			{"array", "An ordered list. Check the nullable flag before iterating."},
			{"object", "A nested record or dictionary. Inspect child paths for documented keys."},
		}
	case "local status .status":
		return slices.DeleteFunc(fieldValues("now", ".local.status"), func(v fieldValue) bool { return v.value == "error" })
	}
	return nil
}

func (section fieldSection) reportName() string {
	return strings.TrimSpace(section.commands[0] + " " + section.modifier)
}

type fieldQuery struct {
	terms, flags                                     []string
	command, key, value, recipe, kind, sample, guard string
	invalid                                          bool
}

func parseFieldQuery(words []string) fieldQuery {
	var q fieldQuery
	for _, word := range words {
		if strings.HasPrefix(word, "--") {
			q.flags = append(q.flags, word)
			continue
		}
		prefix, value, ok := strings.Cut(word, ".")
		if !ok {
			q.terms = append(q.terms, word)
			continue
		}
		var dest *string
		switch prefix {
		case "cmd":
			dest = &q.command
		case "key":
			dest = &q.key
		case "guard":
			dest = &q.guard
		case "sample":
			dest = &q.sample
		case "jq":
			dest = &q.recipe
		case "type":
			dest = &q.kind
		case "value":
			dest = &q.value
		default:
			q.terms = append(q.terms, word)
			continue
		}
		if value == "" || *dest != "" && *dest != value {
			q.invalid = true
			break
		}
		*dest = value
	}
	switch q.guard {
	case "", "all", "required", "optional":
	default:
		q.invalid = true
	}
	if q.sample != "" && q.recipe == "" {
		q.recipe = "all"
	}
	q.command = strings.ReplaceAll(q.command, ".", " ")
	return q
}

func (q fieldQuery) values(report string, field jsonField) map[string]string {
	if q.value == "" {
		return nil
	}
	var result map[string]string
	for _, v := range fieldValues(report, field.path) {
		if q.value == "all" || q.value == v.value {
			if result == nil {
				result = make(map[string]string)
			}
			result[v.value] = v.note
		}
	}
	return result
}

func printFieldValues(out *checkedWriter, values map[string]string) {
	for _, v := range slices.Sorted(maps.Keys(values)) {
		fmt.Fprintf(out, "    %-24s %s\n", v, values[v])
	}
}
