package main

import (
	"fmt"
	"slices"
	"strings"
)

// These are displayed as text only. Keep the arguments literal so examples
// can be checked against the CLI without shell expansion.
var helpExamples = []struct{ task, args string }{
	{"Find seconds with the most usable duration samples.", "har timeline capture.har --window 1s --min-count 1 --rank count --top 5 --header"},
	{"Compare minute-by-minute errors and partial transfers.", "har timeline capture.har --columns key,requests,errors,partial_content,range_error --header"},
	{"Find slow response waits with at least twenty samples per interval.", "har timeline capture.har --measure wait --min-count 20 --rank p95 --top 5 --json"},
	{"Inspect one UTC hour of captured request starts.", "har timeline capture.har --from 2026-01-02T10:00:00Z --until 2026-01-02T11:00:00Z --json"},
	{"Export hourly response sizes from a piped capture.", "har timeline --stdin --window 1h --measure response_body --columns key,count,missing,p50,p95 --jsonl"},
	{"Check audio link structure without revealing addresses.", "queue inspect saved.json --area audio --min-count 1"},
	{"Find the first three publication date errors.", "queue inspect saved.json --metric date_invalid --samples 3 --json"},
	{"Find disagreements across repeated IDs in a piped export.", "queue inspect --stdin --area consistency --min-count 1 --header"},
	{"Rank media suffix counts for a saved queue.", "queue inspect saved.json --area format --top 5 --columns metric,count,percent --jsonl"},
	{"Locate neighboring copies by export position.", "queue inspect saved.json --metric adjacent_copy --samples 10 --columns count,positions --header"},
	{"Find queue entries shifted by at least five positions.", "queue compare --baseline before.json after.json --min-shift 5 --sort-by shift --header"},
	{"Separate retained rank changes from insertions.", "queue compare --baseline before.json after.json --kind reordered --columns old_rank,new_rank,rank_shift --jsonl"},
	{"Find additional queue copies in a piped export.", "queue compare --baseline before.json --stdin --kind extra-copy --columns new_position,copy,new_copies --header"},
	{"Identify entries that lost audio links without printing addresses.", "queue compare --baseline before.json after.json --kind audio-lost --json"},
	{"Inspect publication date repairs by export position.", "queue compare --baseline before.json after.json --kind date-fixed --columns new_position,old_publication,new_publication --header"},
	{"List active configuration overrides without showing their values.", "config sources --overrides --header"},
	{"Check the credential source without opening Keychain.", "config sources --setting credential --json"},
	{"Compare ways to count queue occurrences.", "help --values --occurrence"},
	{"Export percentile choices for HAR ranking.", "help --json-values --rank p9"},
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
	{"Inspect which status fields are optional in a capture summary.", "help --fields har .statuses"},
	{"Compare the effect of minimum counts on shows and requests.", "help --flags --min-count"},
	{"List commands that support both column selection and JSON Lines.", "help --plain --columns --jsonl"},
	{"Find commands that can read a capture from standard input.", "help --plain --stdin"},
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
	{"Compare publication years for unplayed episodes.", "queue api periods --period year --unplayed --header"},
	{"Find the three busiest publication months.", "queue api periods --publication dated --top 3 --json"},
	{"Compare missing audio metadata across quarters.", "queue api periods --period quarter --columns period,total,missing_audio_url --header"},
	{"Find ISO weeks with at least five entries.", "queue api periods --period week --publication dated --min-count 5 --jsonl"},
	{"Compare the number of shows by weekday.", "queue api periods --period weekday --publication dated --columns period,shows --header"},
	{"Compare saved progress by publication hour.", "queue api periods --period hour --columns period,in_progress,unplayed --plain"},
	{"Review the positions of every repeated episode without UUIDs.", "queue api repeats --columns positions,total --jsonl"},
	{"Find IDs with at least three copies.", "queue api repeats --min-count 3 --json"},
	{"Compare adjacent runs and gaps between copies.", "queue api repeats --columns positions,longest_run,largest_gap --header"},
	{"Compare title and podcast variation without printing their values.", "queue api repeats --columns positions,title_variants,shows --plain"},
	{"Review repeated IDs with saved progress.", "queue api repeats --in-progress --columns positions,saved_seconds --jsonl"},
	{"Find the most frequent repeated ID among the first fifty entries.", "queue api repeats --limit 50 --top 1 --json"},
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
	{"Inspect elapsed time without listing request addresses.", "har measures capture.har --json"},
	{"Compare connection slot delays across response classes.", "har measures capture.har --measure blocked --group class --header"},
	{"Rank hosts by tail DNS latency after excluding sparse samples.", "har measures capture.har --measure dns --group host --rank p95 --min-count 5 --top 10"},
	{"Compare median connection times by method.", "har measures capture.har --measure connect --group method --columns key,count,p50 --header"},
	{"Check the coverage of TLS timings.", "har measures capture.har --measure ssl --columns count,missing,zero --plain"},
	{"Inspect send time for POST requests.", "har measures capture.har --measure send --method POST --json"},
	{"Compare response waits for server errors.", "har measures capture.har --measure wait --status 5xx --group status --rank mean --header"},
	{"Find slow downloads for partial responses.", "har measures capture.har --measure receive --status 206 --group path --rank p99 --top 5 --json"},
	{"Compare request header sizes across methods.", "har measures capture.har --measure request_headers --group method --columns key,mean,max --jsonl"},
	{"Find large upload bodies for one domain.", "har measures capture.har --measure request_body --host pocketcasts.com --group path --rank max --top 5"},
	{"Compare response header sizes by exact status.", "har measures capture.har --measure response_headers --group status --columns key,p50,p95 --header"},
	{"Check response body sizes for audio paths.", "har measures capture.har --measure response_body --path-prefix /audio/ --json"},
	{"Report decoded content sizes for successful requests.", "har measures capture.har --measure content --status 2xx --columns count,mean,max --jsonl"},
	{"Inspect complete request sizes for PUT uploads.", "har measures capture.har --measure request --method PUT --json"},
	{"Rank hosts by the upper quartile of response sizes.", "har measures capture.har --measure response --group host --rank p75 --header"},
	{"Compare combined body sizes by response class.", "har measures capture.har --measure bodies --group class --columns key,count,max --header"},
	{"Estimate the median measured exchange size for GET requests.", "har measures capture.har --measure exchange --method GET --columns count,missing,p50 --plain"},
	{"Find hosts with the most missing wait samples.", "har measures capture.har --measure wait --group host --rank missing --top 3 --jsonl"},
	{"Find methods with the most zero-length response bodies.", "har measures capture.har --measure response_body --group method --rank zero --columns key,count,zero --header"},
	{"Compare tail latency for paths with at least twenty samples.", "har measures capture.har --group path --rank p90 --min-count 20 --columns key,count,p90,p95,p99 --jsonl"},
	{"Check URL structure without printing any addresses.", "har stats capture.har --section url --header"},
	{"Compare methods that received server errors.", "har stats capture.har --section method --status 5xx --min-count 1"},
	{"Inspect media delivery responses for audio paths.", "har stats capture.har --section status --path-prefix /audio/ --json"},
	{"List body formats used for POST requests.", "har stats capture.har --method POST --section body --min-count 1 --columns metric,count"},
	{"Check conditional request headers on GET requests.", "har stats capture.har --section request --method GET --jsonl"},
	{"Inspect response headers on partial transfers.", "har stats capture.har --section response --status 206 --min-count 1"},
	{"Count retry guidance on rate-limited requests.", "har stats capture.har --section response --status 429 --json"},
	{"See method counts for entries with missing or invalid statuses.", "har stats capture.har --status unknown --section method --plain"},
	{"Rank the three most frequent response header indicators.", "har stats capture.har --section response --top 3 --min-count 1 --header"},
	{"Export definitions for URL indicators without counts.", "har stats capture.har --section url --columns metric,description --jsonl"},
	{"Find request indicators present on at least five entries.", "har stats capture.har --section request --min-count 5 --columns metric,count --header"},
	{"Check response classes and selected codes for one domain.", "har stats capture.har --host pocketcasts.com --section status --min-count 1"},
	{"List body indicators for requests rejected with a client error.", "har stats capture.har --section body --status 4xx --columns count,metric --header"},
	{"Inspect request headers associated with cache revalidation responses.", "har stats capture.har --status 304 --section request --min-count 1 --json"},
	{"Export nonzero indicators across all sections for a dashboard.", "har stats capture.har --min-count 1 --columns section,metric,count --jsonl"},
	{"Count exact statuses for POST requests without listing destinations.", "har statuses capture.har --method POST --columns status,count --jsonl"},
	{"Compare request paths per status without printing path text.", "har statuses capture.har --columns status,paths --header"},
	{"Break down responses by both destination and HTTP method.", "har statuses capture.har --by-host --by-method --json"},
	{"Export endpoint methods and counts without exposing request paths.", "har summarize capture.har --host= --columns method,count --jsonl"},
	{"Inspect GraphQL variable names without operation names or paths.", "har graphql capture.har --host= --columns variables --jsonl"},
	{"Find HTTP indicators that appeared in the second recording.", "har compare --baseline before.har after.har --section status --change appeared --header"},
	{"Rank shifts in traffic share across recordings of different lengths.", "har compare --baseline before.har after.har --order share --top 5 --json"},
	{"Inspect request header changes and follow-up checks.", "har compare --baseline before.har after.har --section request --change changed --columns metric,delta,check --header"},
	{"Export decreases in response indicators from a piped capture.", "har compare --baseline before.har --stdin --section response --change decreased --jsonl"},
	{"Rank named GraphQL operations in a capture by frequency.", "har graphql capture.har --host= --top 5 --json"},
	{"List GraphQL operations under an escaped path prefix.", "har graphql capture.har --host= --path-prefix /g --plain"},
	{"Find endpoints with repeated HTTP 429 responses.", "har summarize capture.har --host= --status 429 --min-count 2 --json"},
	{"Check for client errors across subdomains without listing paths.", "har hosts capture.har --host pocketcasts.com --status 4xx --json"},
	{"Rank the five busiest hosts for POST requests.", "har hosts capture.har --method POST --top 5"},
	{"Identify hosts with a missing or invalid response status.", "har hosts capture.har --status unknown --json"},
	{"Count endpoints across all hosts in a saved capture.", "har summarize capture.har --host= --plain"},
	{"Inspect GraphQL operations for a domain and its subdomains.", "har graphql capture.har --host pocketcasts.com --json"},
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
