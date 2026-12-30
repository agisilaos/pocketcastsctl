package main

import (
	"fmt"
	"slices"
	"strings"
)

// These are displayed as text only. Keep the arguments literal so examples
// can be checked against the CLI without shell expansion.
var helpExamples = []struct{ task, args string }{
	{"List active configuration overrides without showing their values.", "config sources --overrides --header"},
	{"Check the credential source without opening Keychain.", "config sources --setting credential --json"},
	{"Compare ways to count queue occurrences.", "help --values --occurrence"},
	{"Inspect effective browser settings including environment overrides.", "config show --json"},
	{"Locate the configuration file before editing it.", "config path"},
	{"Inspect saved settings without defaults or environment overrides.", "config show --saved --json"},
	{"Check the active credential source without calling the API.", "auth status --plain"},
	{"Check setup requirements without offering sign-in prompts.", "setup check --no-input --json"},
	{"List diagnostic codes related to browser setup.", "doctor explain --list browser --json"},
	{"Preview suggested repairs without API verification or applying changes.", "doctor --quick --fix"},
	{"Find network diagnostics by code or description.", "doctor explain --list network --plain"},
	{"Look up recovery advice for a missing API session.", "doctor explain doctor.auth.session_missing --json"},
	{"Find columns that can be exported as true or false.", "help --layout --jsonl boolean"},
	{"Find the minimum entry count filter for shows.", "help --flags --min-count"},
	{"List commands that support both column selection and JSON Lines.", "help --plain --columns --jsonl"},
	{"Export dashboard paths related to playback.", "help --json-fields now .web."},
	{"Find the field for repeated queue entries.", "help --fields stats repeated_entries"},
	{"Compare the effects of raw output across queue commands.", "help --flags queue --raw"},
	{"Find commands that can preview a queue change.", "help --plain queue --dry-run"},
	{"Export the first ten original positions and full IDs without titles.", "queue api ls --limit 10 --columns position,uuid --jsonl"},
	{"Spot later copies of episodes in a title search.", "queue api ls --search news --columns position,is_repeat,occurrences --header"},
	{"Compare saved seconds for unfinished episodes without printing names.", "queue api ls --in-progress --columns uuid,saved_seconds --jsonl"},
	{"Check which unplayed entries have an audio address without printing it.", "queue api ls --unplayed --columns position,has_audio --header"},
	{"Compare podcast representation for entries on the second page.", "queue api ls --offset 3 --limit 3 --columns position,podcast,show_entries --jsonl"},
	{"Find the span of repeated episodes without reordering anything.", "queue api ls --columns uuid,occurrences,first_position,last_position --header"},
	{"Extract just the matching Web Player links as JSON Lines.", "queue ls --search news --columns href --jsonl"},
	{"Count episodes published in January 2026 using UTC bounds.", "queue --since 2026-01-01 --before 2026-02-01 --count"},
	{"Find original positions with missing audio links.", "queue --audio missing --columns position,has_time --header"},
	{"Inspect malformed dates without printing titles.", "queue --publication invalid --columns position,published --jsonl"},
	{"Count entries without publication text.", "queue --publication missing --count"},
	{"Compare the first and last positions of later copies.", "queue --occurrence repeat --columns position,first_position,last_position --header"},
	{"List episodes that occur exactly once without printing IDs.", "queue --occurrence unique --columns position,title --plain"},
	{"Select the final appearance of each ID with its position from the end.", "queue --occurrence last --columns position,position_from_end --header"},
	{"Count distinct IDs with saved progress.", "queue --occurrence first --in-progress --count"},
	{"Compare conflicting and saved progress by podcast.", "queue api shows --columns podcast,conflicting_progress,in_progress --header"},
	{"Find the three largest groups of unplayed entries.", "queue api shows --unplayed --top 3 --json"},
	{"Compare missing audio and publication metadata across shows.", "queue api shows --columns podcast,missing_audio_url,missing_published --jsonl"},
	{"Identify podcasts with repeats among the first twenty entries.", "queue api shows --limit 20 --columns podcast,repeated_entries --header"},
	{"Count visible Web Player links matching a title.", "queue ls --search news --count"},
	{"Preview an original queue position after narrowing by title.", "queue api play index:3 --search news --dry-run"},
	{"Count distinct shows in the first five unplayed entries.", "queue api stats --unplayed --limit 5 --json"},
	{"Summarize how many matching news episodes have saved progress.", "queue api stats --search news --plain"},
	{"Check repeated IDs and missing podcast metadata across Up Next.", "queue api stats --json"},
	{"List unfinished episodes matching a title as JSON.", "queue api ls --in-progress --search news --json"},
	{"Read the second page of three queue entries.", "queue api ls --offset 3 --limit 3 --json"},
	{"Count all unplayed entries without printing titles.", "queue api ls --unplayed --count"},
	{"List matching Up Next titles with original queue positions.", "queue api ls --search news --limit 5 --plain"},
	{"Get full episode UUIDs for the first three Up Next entries.", "queue api ls --limit 3 --json"},
	{"Preview playing queue position one in the Web Player.", "queue api play index:1 --dry-run"},
	{"Preview a numeric title without interpreting it as a queue position.", "queue api play title:2026 --dry-run"},
	{"Choose a recent unplayed episode and print its UUID without playback.", "queue api pick --recent --unplayed --limit 10 --no-play"},
	{"Choose from episodes with saved progress and print the selected UUID.", "queue api pick --in-progress --no-play"},
	{"Preview moving the third episode to the front of Up Next.", "queue api bump 3 --dry-run"},
	{"Inspect a move from position five to two as JSON.", "queue api move 5 2 --dry-run --json"},
	{"Find repeated episode IDs without editing Up Next.", "queue api dedupe --dry-run --json"},
	{"Preview local playback from the beginning despite saved progress.", "local play 1 --from-start --dry-run"},
	{"List unfinished episodes and saved positions for local playback.", "continue --local --dry-run"},
	{"Check which local player the CLI is managing.", "local status --json"},
	{"Read the current Web Player episode details in Safari.", "web status --browser safari --details --plain"},
	{"Find visible episode links in the Web Player tab by title.", "queue ls --search news --limit 5 --json"},
	{"Watch three dashboard updates at a five-second interval.", "now --watch --interval 5s --max-updates 3"},
}

type exampleDescription struct {
	Task string   `json:"task"`
	Args []string `json:"args"`
}

func (cli commandHost) printExamples(words []string, export bool) int {
	rows := make([]exampleDescription, 0)
	out := cli.checkedStdout()
	found := false
	for _, example := range helpExamples {
		if !matchesHelp(words, example.task+" "+example.args, example.args) {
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
