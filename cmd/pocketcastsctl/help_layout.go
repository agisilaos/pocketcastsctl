package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

type plainSection struct {
	commands []string
	modifier string
	kind     string
	fields   []plainField
}

func plainLayouts() []plainSection {
	sections := []plainSection{
		{[]string{"config sources"}, "", "row", []plainField{
			{"setting", "Stable setting name."},
			{"source", "Selected layer or credential source before command flags."},
			{"saved", "File presence or saved value status."},
			{"environment", "Variable name, even if inactive. Empty for saved-only settings."},
		}},
		{[]string{"now"}, "", "keys", []plainField{
			{"generated_at", "Snapshot time in RFC3339 format with a time zone."},
			{"web_status", "Web Player state for this snapshot."},
			{"web_error", "Web lookup error when available. May be absent even when details are unknown."},
			{"local_status", "State of the managed local player."},
			{"local_title", "Local episode title, omitted when unavailable."},
			{"queue_status", "Check this before relying on queue counts."},
			{"queue_total", "Up Next entries including repeats. Zero can also mean the lookup failed."},
			{"queue_in_progress", "Distinct episode IDs with saved progress. Repeated entries count once."},
			{"queue_next_title", "First queue title when present."},
			{"auth_status", "Configured credentials may still need verification."},
			{"auth_present", "Whether the dashboard found authorization."},
			{"auth_source", "Credential source, omitted when empty."},
			{"action_N", "Suggested command number N, starting at 1. Review before running."},
		}},
		{[]string{"local status"}, "", "keys", []plainField{
			{"status", "Managed playback state. Stopped reports omit title and player."},
			{"title", "Trimmed episode title, possibly empty during playback."},
			{"player", "Player identifier while playing or paused."},
		}},
		{[]string{"web status"}, "", "line", []plainField{
			{"state", "A single state value without a key. Add --details for keyed rows."},
		}},
		{[]string{"web status"}, "--details", "keys", []plainField{
			{"state", "State of the selected Web Player tab."},
		}},
		{[]string{"setup"}, "", "keys", []plainField{
			{"status", "Overall result. A warning can include skipped steps."},
			{"mode", "Plain output disables prompts and uses agentic mode."},
			{"command", "Always run for the guided setup flow."},
			{"step_N_id", "Step identifier, numbered from 1 in execution order."},
			{"step_N_status", "Result of step N, including skipped and failed steps."},
			{"step_N_message", "Result text for the same step number."},
			{"step_N_hint", "Optional guidance for step N. Other steps can lack hints."},
			{"error", "Failed step message when present."},
			{"next_N", "Suggested follow-up number N, starting at 1. Inspect before running."},
			{"api_verified", "True only for a successful verification during this invocation."},
		}},
		{[]string{"auth status"}, "", "keys", []plainField{
			{"config_path", "Configuration path with the home directory abbreviated when applicable."},
			{"api_headers_count", "Number of configured API headers with nonblank values."},
			{"authorization_present", "Whether credentials loaded locally, independent of API acceptance."},
			{"authorization_verified", "False for this offline check. Use auth verify to check API acceptance."},
			{"token_expiry_known", "Whether the report includes an expiry and countdown."},
			{"source", "Credential source. An environment override can supersede a saved session."},
			{"browser", "Configured browser for Web Player commands."},
			{"url_contains", "Configured tab URL filter."},
			{"account_id", "Account identifier when available. Remove it before sharing."},
			{"email", "Account address when available. Treat it as personal information."},
			{"method", "Sign-in method if supplied by the session."},
			{"scope", "Access scope if supplied by the session."},
			{"error", "Credential loading failure when reported. An unconfigured session can omit this key."},
			{"token_expiry_unix", "Unix expiry time in seconds when known."},
			{"token_seconds_remaining", "Signed seconds until expiry. Negative means the expiry has passed."},
		}},
		{[]string{"auth verify"}, "", "keys", []plainField{
			{"verified", "True only when API verification succeeded."},
			{"status", "Verification outcome. An unverified result can indicate a transient failure."},
			{"error", "Failure message if verification did not succeed."},
			{"persistence_outcome", "Reported when saving a session change only partially succeeded."},
		}},
		{[]string{"auth login", "auth refresh", "auth import-browser", "auth logout"}, "", "keys", []plainField{
			{"status", "Operation outcome, ok or error. Check the process exit code too."},
			{"command", "Authentication command that produced the report."},
			{"code", "Machine-readable failure code on a reported error."},
			{"error", "Failure text on a reported error."},
			{"persistence_outcome", "Partial persistence result when a change could not be fully saved."},
		}},
		{[]string{"auth login", "auth refresh", "auth import-browser"}, "", "keys", []plainField{
			{"method", "Sign-in method of the saved session on success."},
			{"scope", "Access scope of the saved session on success."},
		}},
		{[]string{"auth import-browser"}, "", "keys", []plainField{
			{"browser", "Browser used for the successful import."},
			{"profile", "Selected browser profile when available."},
		}},
		{[]string{"auth logout"}, "", "keys", []plainField{
			{"warning", "Present when an environment override still provides authorization after logout."},
		}},
		{[]string{"doctor"}, "", "row", []plainField{
			{"status", "Check result before any repairs."},
			{"id", "Check identifier."},
			{"code", "Diagnostic code for doctor explain."},
			{"message", "Check result text with tabs and line breaks collapsed."},
		}},
		{[]string{"doctor explain"}, "", "row", []plainField{
			{"code", "Diagnostic code being explained."},
			{"title", "Short diagnostic title."},
			{"description", "Meaning of the diagnostic."},
			{"hint", "Suggested fix, which can be blank."},
		}},
		{[]string{"doctor explain"}, "--list", "line", []plainField{
			{"code", "One diagnostic code per match. No matches produce no lines."},
		}},
		{[]string{"help"}, "", "line", []plainField{
			{"command", "One matching canonical command path per line, without aliases."},
		}},
	}
	details := []plainField{
		{"episode_title", "Episode title or unknown when unavailable."},
		{"podcast_title", "Podcast title or unknown when unavailable."},
		{"position_seconds", "Playback position in whole seconds or unknown."},
		{"duration_seconds", "Duration in whole seconds or unknown."},
		{"progress_percent", "Percentage with one decimal place and no percent sign, or unknown."},
	}
	dashboard := slices.Clone(details)
	for i := range dashboard {
		dashboard[i].name = "web_" + dashboard[i].name
	}
	sections = append(sections, plainSection{[]string{"web status"}, "--details", "keys", details}, plainSection{[]string{"now"}, "", "keys", dashboard})
	return appendTables(sections)
}

func appendTables(sections []plainSection) []plainSection {
	for _, name := range slices.Sorted(maps.Keys(plainTables)) {
		sections = append(sections, plainSection{[]string{name}, "", "table", plainTables[name].fields})
	}
	return sections
}

// jsonFilter projects the corresponding raw value, before plain formatting.
// An empty filter means the display field has no direct JSON counterpart.
func (section plainSection) jsonFilter(command, name string) string {
	switch command {
	case "queue":
		switch name {
		case "title", "uuid", "podcast", "published":
			return ".[]." + name
		}
		return ""
	case "queue shows", "config sources", "help":
		return ".[]." + name
	case "doctor":
		return ".checks[]." + name
	case "doctor explain":
		if section.modifier == "--list" {
			return ".[]." + name
		}
		if name == "hint" {
			return ".fix"
		}
	case "setup":
		if field, ok := strings.CutPrefix(name, "step_N_"); ok {
			return ".steps[]." + field
		}
		if name == "next_N" {
			return ".next[]?"
		}
	case "now":
		switch name {
		case "generated_at":
			return ".generated_at"
		case "queue_in_progress":
			return ".queue.in_progress_count"
		case "auth_present":
			return ".auth.authorization_present"
		case "action_N":
			return ".actions[]?"
		}
		return "." + strings.Replace(name, "_", ".", 1)
	}
	return "." + name
}

type layoutEntry struct {
	Command     string   `json:"command"`
	Options     []string `json:"options"`
	Format      string   `json:"format"`
	Name        string   `json:"name"`
	JQ          string   `json:"jq,omitempty"`
	Guard       string   `json:"guard,omitempty"`
	ValueType   string   `json:"value_type,omitempty"`
	Position    int      `json:"position,omitempty"`
	Description string   `json:"description"`
}

func layoutMatches(words []string) []layoutEntry {
	rows := make([]layoutEntry, 0)
	guard := slices.Contains(words, "guard.all")
	jsonl := guard || slices.Contains(words, "--jsonl")
	withJQ := slices.Contains(words, "--json")
	if withJQ && jsonl {
		return rows
	}
	terms, selectors := splitHelpSelectors(words, "key.")
	if jsonl {
		// JSON Lines table layouts all support these same two flags.
		terms = slices.DeleteFunc(terms, func(term string) bool { return term == "guard.all" || term == "--jsonl" || term == "--columns" })
	}
	var sections []plainSection
	if jsonl {
		sections = appendTables(nil)
	} else {
		sections = plainLayouts()
	}
	if len(selectors) == 0 && len(terms) == 0 {
		n := 0
		for _, section := range sections {
			n += len(section.commands) * len(section.fields)
		}
		rows = make([]layoutEntry, 0, n)
	}
	for _, section := range sections {
		var modes string
		var options []string
		if jsonl {
			modes = "--jsonl --columns"
			options = []string{"--jsonl"}
		} else {
			modes = strings.TrimSpace("--plain " + section.modifier)
			options = strings.Fields(modes)
			if section.kind == "table" {
				modes += " --header --columns"
			}
			if withJQ {
				modes += " --json"
			}
		}
		for _, cmd := range section.commands {
			commandTerm := commandSelector(cmd)
		fields:
			for i, field := range section.fields {
				for _, selector := range selectors {
					if selector != commandTerm && selector != "key."+strings.ToLower(field.name) {
						continue fields
					}
				}
				jq := ""
				if withJQ {
					jq = section.jsonFilter(cmd, field.name)
					if jq == "" {
						continue
					}
				}
				kind, valueType := section.kind, ""
				if jsonl {
					kind = "jsonl"
					valueType = columnType(cmd, field.name)
				}
				if len(terms) > 0 && !matchesHelp(terms, cmd+" "+kind+" "+field.name+" "+field.note+" "+valueType+" "+jq, modes) {
					continue
				}
				entry := layoutEntry{JQ: jq, Command: cmd, Options: options, Format: kind, ValueType: valueType, Name: field.name, Description: field.note}
				if guard {
					entry.Guard = guardMember(field.name, valueType, guardType(valueType))
				}
				if section.kind == "row" || section.kind == "table" && i < plainTables[cmd].defaults {
					entry.Position = i + 1
				}
				rows = append(rows, entry)
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b layoutEntry) int {
		if a.Command != b.Command {
			return strings.Compare(a.Command, b.Command)
		}
		return slices.Compare(a.Options, b.Options)
	})
	return rows
}

func (cli commandHost) printLayouts(words []string, export bool) int {
	rows := layoutMatches(words)
	if export {
		return cli.renderJSON("help", rows)
	}
	out := cli.checkedStdout()
	if len(rows) == 0 {
		fmt.Fprintln(out, "No layouts matched. Try fewer words or run pocketcastsctl help --layout.")
	}
	last := ""
	for _, row := range rows {
		label := row.Command + " " + strings.Join(row.Options, " ") + " (" + row.Format + ")"
		if label != last {
			fmt.Fprintln(out, label)
			last = label
		}
		name := row.Name
		if row.ValueType != "" {
			name += " " + row.ValueType
		}
		if row.Position > 0 {
			name = fmt.Sprintf("%d. %s", row.Position, name)
		} else if row.Format == "table" || row.Format == "jsonl" {
			name += " (opt-in)"
		}
		if row.JQ != "" {
			name += " → " + row.JQ
		}
		if _, err := fmt.Fprintf(out, "  %-26s %s\n", name, row.Description); err != nil {
			break
		}
		if row.Guard != "" {
			if _, err := fmt.Fprintf(out, "    jq -ne 'all(inputs; %s)'\n", row.Guard); err != nil {
				break
			}
		}
	}
	return cli.outputStatus("help", out.err)
}

func layoutTerms() []string {
	terms := []string{"guard.all", "--json", "--jsonl", "--plain", "--columns", "--header"}
	for _, section := range plainLayouts() {
		terms = append(terms, section.kind)
		terms = append(terms, strings.Fields(section.modifier)...)
		for _, name := range section.commands {
			terms = append(terms, commandSelector(name))
			terms = append(terms, strings.Fields(name)...)
		}
		for _, field := range section.fields {
			terms = append(terms, field.name, "key."+field.name)
		}
	}
	slices.Sort(terms)
	return slices.Compact(terms)
}
