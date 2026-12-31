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
	{"See repair suggestions without API verification.", "doctor --quick"},
	{"Find network diagnostics by code or description.", "doctor explain --list network --plain"},
	{"Look up recovery advice for a missing API session.", "doctor explain doctor.auth.session_missing --json"},
	{"Find columns that can be exported as true or false.", "help --layout --jsonl boolean"},
	{"Find the minimum entry count filter for shows.", "help --flags --min-count"},
	{"List commands that support both column selection and JSON Lines.", "help --plain --columns --jsonl"},
	{"Export dashboard paths related to playback.", "help --json-fields now .local."},
	{"Find commands that can preview a queue change.", "help --plain queue --dry-run"},
	{"Export the first ten original positions and full IDs without titles.", "queue --limit 10 --columns position,uuid --jsonl"},
	{"Compare saved seconds for unfinished episodes without printing names.", "queue --in-progress --columns uuid,saved_seconds --jsonl"},
	{"Check which unplayed entries have an audio address without printing it.", "queue --unplayed --columns position,has_audio --header"},
	{"Compare podcast representation for entries on the second page.", "queue --offset 3 --limit 3 --columns position,podcast,show_entries --jsonl"},
	{"Count episodes published in January 2026 using UTC bounds.", "queue --since 2026-01-01 --before 2026-02-01 --count"},
	{"Compare conflicting and saved progress by podcast.", "queue shows --columns podcast,conflicting_progress,in_progress --header"},
	{"Find the three largest groups of unplayed entries.", "queue shows --unplayed --top 3 --json"},
	{"Compare missing audio and publication metadata across shows.", "queue shows --columns podcast,missing_audio_url,missing_published --jsonl"},
	{"Preview the third episode in Up Next.", "play index:3 --dry-run"},
	{"Count distinct shows with unplayed entries.", "queue stats --unplayed --json"},
	{"Summarize how many matching news episodes have saved progress.", "queue stats --search news --json"},
	{"Check progress and missing podcast metadata across Up Next.", "queue stats --json"},
	{"List unfinished episodes matching a title as JSON.", "queue --in-progress --search news --json"},
	{"Read the second page of three queue entries.", "queue --offset 3 --limit 3 --json"},
	{"Count all unplayed entries without printing titles.", "queue --unplayed --count"},
	{"List matching Up Next titles with original queue positions.", "queue --search news --limit 5 --plain"},
	{"Get full episode UUIDs for the first three Up Next entries.", "queue --limit 3 --json"},
	{"Preview playing queue position one in the Web Player.", "web play index:1 --dry-run"},
	{"Preview a numeric title without interpreting it as a queue position.", "play title:2026 --dry-run"},
	{"Choose a matching episode on this Mac.", "play --search science"},
	{"Preview playback in the browser.", "web play 1 --dry-run"},
	{"Preview unfinished episodes for the browser.", "web continue --dry-run"},
	{"Choose an episode for the browser.", "web play --search science"},
	{"Preview local playback from the beginning despite saved progress.", "play 1 --from-start --dry-run"},
	{"Check which local player the CLI is managing.", "now --offline --json"},
	{"Read the current Web Player episode details in Safari.", "web status --browser safari --json"},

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
	{"Run full checks and collect proposed fixes without applying them.", "doctor --json"},
	{"Read check outcomes in a shell without validating the API session.", "doctor --quick --plain"},

	// Session and players
	{"Test the active API session and inspect verification failures.", "auth verify --json"},
	{"Read token lifetime and expiry details without a network request.", "auth status --json"},
	{"Read the next title and unfinished count alongside player state for a script.", "now --plain"},
	{"Check Web Player state without episode details.", "web status --plain"},
	{"Read the Web Player position and duration in seconds.", "web status --json"},
	{"Read local playback state and title as shell key/value pairs.", "now --offline --plain"},
	{"Inspect unfinished choices for local playback before selecting one.", "continue --dry-run"},
	{"Treat a hexadecimal title as text instead of an ID prefix.", "play title:cafe --dry-run"},
	{"Check the resume point and player requirement for the second entry.", "play index:2 --dry-run"},
	{"Check a numeric title against the local player without starting audio.", "play title:1984 --dry-run"},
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

	// Nested report projections
	{"Keep documented queue fields in episode order.", "help --jq-pick cmd.queue"},
	{"Select known dashboard fields without flattening nested records.", "help --jq-pick cmd.now"},
	{"Select the local-only status fields from an offline report.", "help --jq-pick cmd.now --offline"},
	{"Keep documented diagnostic fields in each check.", "help --jq-pick cmd.doctor"},
	{"Keep setup steps in their original list.", "help --jq-pick cmd.setup"},
	{"Project the command catalog with its nested plans.", "help --jq-pick cmd.help --json"},
	{"Keep podcast counts and original queue positions.", "help --jq-pick cmd.queue.shows"},
	{"Keep titles and audio availability from wider JSON Lines rows.", "help --jq-pick cmd.queue --jsonl key.title key.has_audio"},
	{"Extract podcast IDs and totals from grouped rows.", "help --jq-pick cmd.queue.shows --jsonl key.podcast key.total"},

	{"Replace episode titles and audio URLs with blank strings.", "help --jq-mask cmd.queue"},
	{"Empty dashboard metadata while preserving nested field presence.", "help --jq-mask cmd.now"},
	{"Replace offline playback values with placeholders.", "help --jq-mask cmd.now --offline"},
	{"Empty header maps and mask saved configuration values.", "help --jq-mask cmd.config.show --saved"},
	{"Keep check order and hint presence without diagnostic text.", "help --jq-mask cmd.doctor"},
	{"Mask setup results while retaining the number of steps.", "help --jq-mask cmd.setup"},
	{"Replace example arguments with one blank per item.", "help --jq-mask cmd.help --json-examples"},
	{"Keep null positions distinct from masked numbers.", "help --jq-mask cmd.queue --jsonl key.saved_seconds"},
	{"Replace grouped queue counts with zeros.", "help --jq-mask cmd.queue.shows --jsonl key.total key.in_progress"},

	// Synthetic reports and expected diagnostics
	{"Try a queue importer with one synthetic episode.", "help --fixture cmd.queue"},
	{"Preview the dashboard structure with every optional branch.", "help --fixture cmd.now"},
	{"Exercise nested setup steps without starting setup.", "help --fixture cmd.setup"},
	{"Build a synthetic configuration without reading a profile.", "help --fixture cmd.config.show --saved"},
	{"Preview one record from the setting sources array.", "help --fixture cmd.config.sources"},
	{"Try a command plan consumer with a synthetic catalog entry.", "help --fixture cmd.help --json"},
	{"Generate a grouped queue report without listing Up Next.", "help --fixture cmd.queue.shows"},
	{"Generate one JSON Lines row with a title and saved position.", "help --fixture cmd.queue --jsonl key.title key.saved_seconds"},
	{"Generate one row of podcast totals for an import check.", "help --fixture cmd.queue.shows --jsonl key.podcast key.total"},

	{"Check error paths for mistyped fields within Doctor checks.", "help --invalid-fixtures cmd.doctor"},
	{"Exercise each dashboard branch with a single type error.", "help --invalid-fixtures cmd.now"},
	{"Check error handling for one diagnostic explanation.", "help --invalid-fixtures cmd.doctor.explain"},
	{"Exercise indexed failures in the explanation catalog.", "help --invalid-fixtures cmd.doctor.explain --list"},
	{"Test wrong types in flag definitions.", "help --invalid-fixtures cmd.help --json-flags"},
	{"Test type errors in nested field examples.", "help --invalid-fixtures cmd.help --json-fields"},
	{"Check rejection of null queue summary counts.", "help --invalid-fixtures cmd.queue.stats"},
	{"Try a wrong type for the nullable saved position.", "help --invalid-fixtures cmd.queue --jsonl key.saved_seconds"},
	{"Check first and last position errors separately.", "help --invalid-fixtures cmd.queue.shows --jsonl key.first_position key.last_position"},

	// Masked copies of parsed reports
	{"Mask local player details in Python without changing the report.", "help --python-errors cmd.now --offline"},
	{"Mask Web Player titles and playback positions in Python.", "help --python-errors cmd.web.status"},
	{"Mask episode counts while retaining queue summary keys in Python.", "help --python-errors cmd.queue.stats"},
	{"Mask grouped podcast IDs and totals in Python.", "help --python-errors cmd.queue.shows"},
	{"Mask explanation text while preserving the catalog length in Python.", "help --python-errors cmd.doctor.explain --list"},
	{"Mask command usage strings and nested plan values in Python.", "help --python-errors cmd.help --json"},
	{"Mask argument lists and task names in Python.", "help --python-errors cmd.help --json-examples"},
	{"Mask title and audio availability per JSON Lines row in Python.", "help --python-errors cmd.queue --jsonl key.title key.has_audio"},
	{"Mask first and last episode positions per podcast in Python.", "help --python-errors cmd.queue.shows --jsonl key.first_position key.last_position"},

	{"Mask episode URLs and titles in a JavaScript queue copy.", "help --js-errors cmd.queue"},
	{"Mask dashboard fields and empty metadata maps in JavaScript.", "help --js-errors cmd.now"},
	{"Mask diagnostic messages and retain optional hint presence in JavaScript.", "help --js-errors cmd.doctor"},
	{"Mask setup results without changing the step count in JavaScript.", "help --js-errors cmd.setup"},
	{"Mask saved configuration and empty header maps in JavaScript.", "help --js-errors cmd.config.show --saved"},
	{"Mask setting sources in JavaScript while preserving record order.", "help --js-errors cmd.config.sources"},
	{"Mask field descriptions and nested recipe values in JavaScript.", "help --js-errors cmd.help --json-fields"},
	{"Mask IDs and preserve null saved positions per JavaScript row.", "help --js-errors cmd.queue --jsonl key.uuid key.saved_seconds"},
	{"Mask podcast IDs and totals per grouped JavaScript row.", "help --js-errors cmd.queue.shows --jsonl key.podcast key.total"},

	// Runtime checks for parsed JSON
	{"Check a queue array before importing episodes in Python.", "help --python-errors cmd.queue"},
	{"Find mistyped fields in nested dashboard records with Python.", "help --python-errors cmd.now"},
	{"Locate malformed checks in a Doctor report with Python.", "help --python-errors cmd.doctor"},
	{"Validate the saved configuration shape in Python.", "help --python-errors cmd.config.show --saved"},
	{"Check the layers listed for each configuration option in Python.", "help --python-errors cmd.config.sources"},
	{"Validate setup step records by index in Python.", "help --python-errors cmd.setup"},
	{"Check one episode ID and nullable position per Python input row.", "help --python-errors cmd.queue --jsonl key.uuid key.saved_seconds"},
	{"Validate podcast totals from JSON Lines in Python.", "help --python-errors cmd.queue.shows --jsonl key.podcast key.total"},
	{"Check the field directory before processing it in Python.", "help --python-errors cmd.help --json-fields"},

	{"Validate a queue summary before rendering it in JavaScript.", "help --js-errors cmd.queue.stats"},
	{"Check grouped podcast records in JavaScript.", "help --js-errors cmd.queue.shows"},
	{"Check Web Player status fields in JavaScript.", "help --js-errors cmd.web.status"},
	{"Validate an array of diagnostic explanations in JavaScript.", "help --js-errors cmd.doctor.explain --list"},
	{"Check one diagnostic explanation object in JavaScript.", "help --js-errors cmd.doctor.explain"},
	{"Find missing command plan fields in JavaScript.", "help --js-errors cmd.help --json"},
	{"Validate flag definitions before displaying them in JavaScript.", "help --js-errors cmd.help --json-flags"},
	{"Check title and audio availability types per JavaScript input row.", "help --js-errors cmd.queue --jsonl key.title key.has_audio"},
	{"Check first and last queue positions per podcast in JavaScript.", "help --js-errors cmd.queue.shows --jsonl key.first_position key.last_position"},

	// Flat records and bound SQLite queries
	{"Generate a jq filter for one flat record per dashboard snapshot.", "help --jq-rows cmd.now"},
	{"Convert a saved queue array to individual episode objects with jq.", "help --jq-rows cmd.queue"},
	{"Keep diagnostic IDs, outcomes and hints aligned by check index.", "help --jq-rows cmd.doctor"},
	{"Turn setup steps into parallel lists without duplicating the result.", "help --jq-rows cmd.setup"},
	{"Flatten command plans into dotted keys beside each usage string.", "help --jq-rows cmd.help --json"},
	{"Keep the full episode ID and saved position from each JSON Lines row.", "help --jq-rows cmd.queue --jsonl key.uuid key.saved_seconds"},
	{"Project publication day and state without passing through other columns.", "help --jq-rows cmd.queue --jsonl key.published_day key.publication_state"},
	{"Project each podcast ID with its in-progress and conflicting counts.", "help --jq-rows cmd.queue.shows --jsonl key.podcast key.in_progress key.conflicting_progress"},
	{"Flatten worked examples beside their field definitions.", "help --jq-rows cmd.help --json-fields"},

	{"Generate a SQLite query for setting sources in their original order.", "help --sqlite cmd.config.sources"},
	{"Query saved browser settings alongside a count of API headers.", "help --sqlite cmd.config.show --saved"},
	{"Query dashboard queue totals alongside local playback state.", "help --sqlite cmd.now"},
	{"Query aggregate queue counts without expanding individual episodes.", "help --sqlite cmd.queue.stats"},
	{"Query one row per podcast with first and last queue positions.", "help --sqlite cmd.queue.shows"},
	{"Query diagnostic counts and ordered check outcomes in one row.", "help --sqlite cmd.doctor"},
	{"Query the catalog of diagnostic codes and titles.", "help --sqlite cmd.doctor.explain --list"},
	{"Query episode position and audio availability from one bound JSON Lines row.", "help --sqlite cmd.queue --jsonl key.position key.has_audio"},
	{"Query flag descriptions alongside their lists of commands.", "help --sqlite cmd.help --json-flags"},

	// Offline report comparisons
	{"Generate a jq filter for changes in dashboard counts, player state and timestamps.", "help --jq-diff cmd.now"},
	{"Compare settings sources by position and show changed field paths without their values.", "help --jq-diff cmd.config.sources"},
	{"Find changes in authorization and expiry without printing the account ID.", "help --jq-diff cmd.auth.status"},
	{"Compare diagnostic counts and individual checks by index.", "help --jq-diff cmd.doctor"},
	{"See which setup steps changed between two runs in the same mode.", "help --jq-diff cmd.setup"},
	{"Compare aggregate Up Next totals without matching individual episodes.", "help --jq-diff cmd.queue.stats"},
	{"Compare two rows for the same episode using only progress and saved time.", "help --jq-diff cmd.queue --jsonl key.progress key.saved_seconds"},
	{"Compare totals and conflicts for two rows of the same podcast.", "help --jq-diff cmd.queue.shows --jsonl key.total key.conflicting_progress"},
	{"Compare CLI field directories by position to find changed type or presence rules.", "help --jq-diff cmd.help --json-fields"},

	// Offline field counts
	{"Count queue errors and absent next titles separately across dashboards.", "help --jq-profile cmd.now"},
	{"Count local titles and player names separately without listing either.", "help --jq-profile cmd.now --offline"},
	{"Count missing Web Player positions and durations separately.", "help --jq-profile cmd.web.status"},
	{"Count verification errors and partial persistence outcomes separately.", "help --jq-profile cmd.auth.verify"},
	{"Count diagnostic checks with a recovery hint across saved runs.", "help --jq-profile cmd.doctor"},
	{"Count setup steps with hints and runs with next actions.", "help --jq-profile cmd.setup"},
	{"Count numeric, null and missing saved positions in a queue export.", "help --jq-profile cmd.queue --jsonl key.saved_seconds"},
	{"Count publication day and state types separately across exported rows.", "help --jq-profile cmd.queue --jsonl key.published_day key.publication_state"},
	{"Count conflict lists and value hints across flag entries.", "help --jq-profile cmd.help --json-flags"},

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
	{"Find commands exposing a switch to suppress prompts.", "help --json-flags --no-input"},
}

// Keep exact selectors separate from prose. In particular, an example
// searching help for --columns does not itself select any columns.
func exampleSelectors(args []string) []string {
	command := args[0]
	if len(args) > 1 {
		if _, ok := commandSummaries[command+" "+args[1]]; ok {
			command += " " + args[1]
		}
	}
	terms := []string{commandSelector(command)}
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
		available := exampleSelectors(strings.Fields(ex.args))
		for _, term := range selectors {
			if !slices.Contains(available, term) {
				return false
			}
		}
	}
	return len(words) == 0 || matchesHelp(words, ex.task+" "+ex.args, ex.args)
}

type exampleDescription struct {
	Task string   `json:"task"`
	Args []string `json:"args"`
}

func (cli commandHost) printExamples(words []string, export bool) int {
	terms, selectors := splitHelpSelectors(words, "column.")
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
		args := strings.Fields(example.args)
		terms = append(terms, exampleSelectors(args)...)
		for i, word := range args {
			if i == 0 || strings.HasPrefix(word, "--") {
				flag, _, _ := strings.Cut(word, "=")
				terms = append(terms, flag)
			}
		}
	}
	slices.Sort(terms)
	return slices.Compact(terms)
}
