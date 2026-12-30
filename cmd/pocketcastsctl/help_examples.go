package main

import (
	"fmt"
	"slices"
	"strings"
)

// These are displayed as text only. Keep the arguments literal so examples
// can be checked against the CLI without shell expansion.
type helpExample struct{ task, args string }

var helpExamples = []helpExample{
	{"List configuration sources without showing values.", "config sources --plain"},
	{"Inspect setting origins and descriptions without opening Keychain.", "config sources --json"},
	{"Inspect effective browser settings including environment overrides.", "config show --json"},
	{"Locate the configuration file before editing it.", "config path"},
	{"Inspect saved settings without defaults or environment overrides.", "config show --saved --json"},
	{"Check the active credential source without calling the API.", "auth status --plain"},
	{"Run guided setup to sign in and verify API access.", "setup"},
	{"Check setup requirements without offering sign-in prompts.", "doctor --quick --json"},
	{"List diagnostic codes related to browser setup.", "doctor explain --list browser --json"},
	{"Preview suggested repairs without API verification or applying changes.", "doctor --quick --fix"},
	{"Find network diagnostics by code or description.", "doctor explain --list network --plain"},
	{"Look up recovery advice for a missing API session.", "doctor explain doctor.auth.session_missing --json"},
	{"Find columns that can be exported as true or false.", "help --layout --jsonl boolean"},
	{"Find the minimum entry count filter for shows.", "help --flags --min-count"},
	{"List commands that support both column selection and JSON Lines.", "help --plain --columns --jsonl"},
	{"Export dashboard paths related to playback.", "help --json-fields now .web."},
	{"Find commands that can preview a queue change.", "help --plain queue --dry-run"},
	{"Export the first ten original positions and full IDs without titles.", "queue --limit 10 --columns position,uuid --jsonl"},
	{"Compare saved seconds for unfinished episodes without printing names.", "queue --in-progress --columns uuid,saved_seconds --jsonl"},
	{"Check which unplayed entries have an audio address without printing it.", "queue --unplayed --columns position,has_audio --header"},
	{"Compare podcast representation for entries on the second page.", "queue --offset 3 --limit 3 --columns position,podcast,show_entries --jsonl"},
	{"Count episodes published in January 2026 using UTC bounds.", "queue --since 2026-01-01 --before 2026-02-01 --count"},
	{"Compare conflicting and saved progress by podcast.", "queue shows --columns podcast,conflicting_progress,in_progress --header"},
	{"Find the three largest groups of unplayed entries.", "queue shows --unplayed --top 3 --json"},
	{"Compare missing audio and publication metadata across shows.", "queue shows --columns podcast,missing_audio_url,missing_published --jsonl"},
	{"Preview an original queue position after narrowing by title.", "play index:3 --search news --dry-run"},
	{"Count distinct shows with unplayed entries.", "queue stats --unplayed --json"},
	{"Summarize how many matching news episodes have saved progress.", "queue stats --search news --json"},
	{"Check progress and missing podcast metadata across Up Next.", "queue stats --json"},
	{"List unfinished episodes matching a title as JSON.", "queue --in-progress --search news --json"},
	{"Read the second page of three queue entries.", "queue --offset 3 --limit 3 --json"},
	{"Count all unplayed entries without printing titles.", "queue --unplayed --count"},
	{"List matching Up Next titles with original queue positions.", "queue --search news --limit 5 --plain"},
	{"Get full episode UUIDs for the first three Up Next entries.", "queue --limit 3 --json"},
	{"Preview playing queue position one in the Web Player.", "play index:1 --dry-run"},
	{"Preview a numeric title without interpreting it as a queue position.", "play title:2026 --dry-run"},
	{"Choose a recent unplayed episode and print its UUID without playback.", "pick --recent --unplayed --limit 10 --id-only"},
	{"Choose from episodes with saved progress and print the selected UUID.", "pick --in-progress --id-only"},
	{"Preview local playback from the beginning despite saved progress.", "local play 1 --from-start --dry-run"},
	{"List unfinished episodes and saved positions for local playback.", "continue --local --dry-run"},
	{"Check which local player the CLI is managing.", "local status --json"},
	{"Read the current Web Player episode details in Safari.", "web status --browser safari --details --plain"},
	{"Watch three dashboard updates at a five-second interval.", "now --watch --interval 5s --max-updates 3"},

	// Diagnostics
	{"Check what to do when the validation service is down.", "doctor explain doctor.auth.api.unavailable"},
	{"Resolve competing Authorization headers before signing in again.", "doctor explain doctor.auth.conflicting_headers"},
	{"Recover after the API rejects a session.", "doctor explain doctor.auth.invalid"},
	{"Find migration advice for a plaintext credential.", "doctor explain doctor.auth.legacy_config"},
	{"Troubleshoot an interrupted credential lookup.", "doctor explain doctor.auth.lookup_interrupted"},
	{"Check next steps when validation times out.", "doctor explain doctor.auth.network.timeout"},
	{"Diagnose a connection failure during verification.", "doctor explain doctor.auth.network.unreachable"},
	{"Investigate a stored session the CLI cannot read.", "doctor explain doctor.auth.session_unavailable"},
	{"Check how to verify an unconfirmed session.", "doctor explain doctor.auth.unverified"},
	{"Find a fix for a missing browser application.", "doctor explain doctor.browser.app_missing"},
	{"Check how to enable JavaScript automation in Dia.", "doctor explain doctor.browser.dia_javascript_disabled"},
	{"Find the launch instructions for a stopped Dia browser.", "doctor explain doctor.browser.dia_not_running"},
	{"Check what to do when Dia launch settings are unknown.", "doctor explain doctor.browser.dia_unknown"},
	{"Troubleshoot a rejected browser preference.", "doctor explain doctor.browser.invalid_config"},
	{"Find recovery steps for an inaccessible configuration file.", "doctor explain doctor.config.unreadable"},
	{"Look up local audio player requirements.", "doctor explain doctor.local_player.missing"},
	{"Check the AppleScript requirement for browser control.", "doctor explain doctor.macos.automation.missing"},
	{"Find installation advice for the missing fuzzy picker.", "doctor explain doctor.picker.fzf_missing"},
	{"Export the diagnostic catalog for a support tool.", "doctor explain --list --json"},
	{"Run full checks and collect proposed fixes without applying them.", "doctor --json --fix"},
	{"Read check outcomes in a shell without validating the API session.", "doctor --quick --plain"},

	// Session and players
	{"Test the active API session and inspect verification failures.", "auth verify --json"},
	{"Read token lifetime and expiry details without a network request.", "auth status --json"},
	{"Capture one dashboard snapshot with an active session check.", "now --verify-auth --json"},
	{"Read the next title and unfinished count alongside player state for a script.", "now --plain"},
	{"Review a suggested dashboard action and press Enter to skip it.", "now --interactive"},
	{"Check Web Player state without episode details.", "web status --plain"},
	{"Read the browser playback position and duration in seconds.", "web status --details --json"},
	{"Check a tab whose URL contains the Pocket Casts player domain.", "web status --url-contains play.pocketcasts.com"},
	{"Read local playback state and title as shell key/value pairs.", "local status --plain"},
	{"Inspect unfinished choices for Web Player playback before selecting one.", "continue --dry-run"},
	{"Treat a hexadecimal title as text instead of an ID prefix.", "play title:cafe --dry-run"},
	{"Check the local resume point and player requirement for the second entry.", "play --local index:2 --dry-run"},
	{"Check a numeric title against the local player without starting audio.", "local play title:1984 --dry-run"},
	{"Choose a science title interactively and print its UUID.", "pick --search science --id-only"},
	{"Select an ID from the first five entries in queue order.", "pick --limit 5 --id-only"},
	{"Choose among unfinished episodes with newest releases first.", "pick --in-progress --recent --id-only"},
	{"Choose a removal in a terminal and check the target without changing Up Next.", "queue rm --dry-run"},

	// Shell setup
	{"Generate a Zsh completion file for inspection before installation.", "completion zsh"},
	{"Print the Bash completion function for a shell startup script.", "completion bash"},
	{"Generate Fish suggestions for commands and arguments.", "completion fish"},
	{"Inspect the optional pc function for Zsh after loading completions.", "alias zsh"},
	{"Print the Bash shortcut definition before adding it to a profile.", "alias bash"},
	{"Inspect the Fish wrapper for the short pc command.", "alias fish"},

	// Queue exports
	{"Check the current queue size without listing episodes.", "queue --count"},
	{"Check whether a second page of ten exists without printing titles.", "queue --offset 10 --limit 1 --count"},
	{"Distinguish zero, one or multiple title matches before selecting.", "queue --search interview --limit 2 --count"},
	{"Compare positions from the front and back of the queue.", "queue --columns position,position_from_end,title --header"},
	{"Map displayed ID prefixes to full UUIDs for exact selection.", "queue --columns position,id,uuid --header"},
	{"Export only episode IDs, one per line in queue order.", "queue --columns uuid --plain"},
	{"Find the podcast identifier to use with a show filter.", "queue --columns position,podcast,title --header"},
	{"Identify entries missing a show ID without printing podcast names.", "queue --columns position,has_show --jsonl"},
	{"Distinguish conflicting progress from an absent resume point.", "queue --columns position,progress,saved_seconds --header"},
	{"Review resume times beside unfinished titles.", "queue --in-progress --columns title,saved_seconds --header"},
	{"Check unfinished episodes for missing audio links before resuming.", "queue --in-progress --columns position,has_audio --jsonl"},
	{"Find unplayed history episodes by original position.", "queue --unplayed --search history --columns position,title --header"},
	{"Count unplayed backlog from before 2025.", "queue --before 2025-01-01 --unplayed --count"},
	{"Count unfinished releases since the start of 2026.", "queue --since 2026-01-01 --in-progress --count"},
	{"Diagnose invalid publication strings excluded by date filters.", "queue --columns position,published,publication_state --header"},
	{"Compare the displayed date with the normalized UTC day.", "queue --columns position,date,published_day --header"},
	{"Distinguish midnight releases from entries without a publication time.", "queue --columns position,has_time,published_hour --jsonl"},
	{"Export ISO week labels for weekly release reports.", "queue --columns uuid,published_week --jsonl"},
	{"Compare release schedules by UTC weekday and hour.", "queue --columns published_weekday,published_hour --header"},
	{"Prepare per-show monthly release buckets.", "queue --columns podcast,published_month --jsonl"},
	{"Break down listening progress by release quarter.", "queue --columns published_quarter,progress --jsonl"},
	{"Check audio address coverage by release year.", "queue --columns published_year,has_audio --jsonl"},
	{"See how heavily each title’s podcast is represented in the entire queue.", "queue --columns title,show_entries --header"},
	{"Continue through filtered results without losing original positions.", "queue --search science --offset 5 --limit 5 --columns position,uuid --header"},

	// Queue summaries
	{"Check the first and last positions of unfinished episodes.", "queue stats --in-progress --json"},
	{"Compare older releases by progress state including conflicts.", "queue stats --before 2026-01-01 --json"},
	{"Summarize queue coverage for the first quarter of 2026.", "queue stats --since 2026-01-01 --before 2026-04-01 --json"},
	{"Find podcasts represented by multiple entries.", "queue shows --min-count 2 --columns podcast,total --header"},
	{"Rank podcasts by unfinished episode count.", "queue shows --in-progress --top 5 --columns podcast,in_progress --header"},
	{"See how far each show extends through Up Next.", "queue shows --columns podcast,first_position,last_position --header"},
	{"Reconcile podcast totals against all three progress categories.", "queue shows --columns podcast,total,unplayed,in_progress,conflicting_progress --jsonl"},
	{"Find which podcasts have titles matching an interview search.", "queue shows --search interview --json"},
	{"Locate the first unplayed entry for each podcast with at least three unplayed episodes.", "queue shows --unplayed --min-count 3 --columns podcast,first_position --header"},
	{"Rank podcasts by queued releases since a UTC cutoff.", "queue shows --since 2026-01-01 --top 5 --json"},
	{"Find older podcast groups with incomplete audio metadata.", "queue shows --before 2025-01-01 --columns podcast,total,missing_audio_url --header"},

	// Automation discovery
	{"Check which token expiry fields can be absent.", "help --fields auth status token"},
	{"Look up the partial credential persistence warning.", "help --fields auth verify persistence_outcome"},
	{"Inspect the structure of individual setup results.", "help --fields setup steps"},
	{"Check which saved account fields can remain visible after header redaction.", "help --fields config show auth"},
	{"Find paths for diagnostic codes and recovery hints.", "help --fields doctor .checks"},
	{"Locate dashboard queue errors and counts for a script.", "help --fields now .queue."},
	{"Check when Web Player duration is available.", "help --fields web status duration_seconds"},
	{"Find the aggregate for conflicting resume points.", "help --fields queue stats conflicting_progress"},
	{"Identify numbered action keys in plain dashboard output.", "help --layout now action_N"},
	{"Locate numbered setup messages in plain output.", "help --layout setup step_N"},
	{"Discover numeric columns for JSON Lines consumers.", "help --layout --jsonl number"},
	{"Compare browser selection for imports, sign-in and playback.", "help --flags --browser"},
	{"Check whether a publication cutoff includes its end date.", "help --flags --before"},
	{"Compare local playback options across commands.", "help --flags --local"},
	{"Find commands exposing a switch to suppress prompts.", "help --json-flags --no-input"},
}

// Keep exact selectors separate from prose. In particular, an example
// searching help for --columns does not itself select any columns.
func (ex helpExample) selectors() []string {
	args := strings.Fields(ex.args)
	command := args[0]
	if len(args) > 1 {
		if _, ok := commandSummaries[command+" "+args[1]]; ok {
			command += " " + args[1]
		}
	}
	terms := []string{"cmd." + strings.ReplaceAll(command, " ", ".")}
	if _, ok := plainTables[command]; ok {
		if i := slices.Index(args, "--columns"); i >= 0 && i+1 < len(args) {
			for column := range strings.SplitSeq(args[i+1], ",") {
				terms = append(terms, "column."+column)
			}
		}
	}
	return terms
}

func (ex helpExample) matches(words, selectors []string) bool {
	if len(selectors) > 0 {
		available := ex.selectors()
		for _, term := range selectors {
			if !slices.Contains(available, term) {
				return false
			}
		}
	}
	return matchesHelp(words, ex.task+" "+ex.args, ex.args)
}

type exampleDescription struct {
	Task string   `json:"task"`
	Args []string `json:"args"`
}

func (cli commandHost) printExamples(words []string, export bool) int {
	var selectors, terms []string
	for _, term := range words {
		if strings.HasPrefix(term, "cmd.") || strings.HasPrefix(term, "column.") {
			selectors = append(selectors, term)
		} else {
			terms = append(terms, term)
		}
	}
	rows := make([]exampleDescription, 0)
	out := cli.checkedStdout()
	found := false
	for _, example := range helpExamples {
		if !example.matches(terms, selectors) {
			continue
		}
		if export {
			rows = append(rows, exampleDescription{Task: example.task, Args: strings.Fields(example.args)})
			continue
		}
		found = true
		if _, err := fmt.Fprintf(out, "%s\n  pocketcastsctl %s\n", example.task, example.args); err != nil {
			break
		}
	}
	if export {
		return cli.renderJSON("help", rows)
	}
	if !found {
		fmt.Fprintln(out, "No examples matched. Try fewer words or run pocketcastsctl help --examples.")
	}
	return cli.outputStatus("help", out.err)
}

func exampleTerms() []string {
	var terms []string
	for _, example := range helpExamples {
		terms = append(terms, example.selectors()...)
		for i, word := range strings.Fields(example.args) {
			if i == 0 || strings.HasPrefix(word, "--") {
				flag, _, _ := strings.Cut(word, "=")
				terms = append(terms, flag)
			}
		}
	}
	slices.Sort(terms)
	return slices.Compact(terms)
}
