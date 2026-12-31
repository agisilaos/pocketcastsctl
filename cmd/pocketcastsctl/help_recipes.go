package main

// Each filter consumes one complete JSON report. The key combines the
// canonical report name and the primary field used to find the recipe.
type fieldRecipe struct {
	Category string `json:"category"`
	Task     string `json:"task"`
	Filter   string `json:"filter"`
}

var fieldRecipes = map[string]*fieldRecipe{
	"queue .[].uuid":      {"count", "Count extra copies of nonblank episode IDs.", `[.[] | .uuid | gsub("^\\s+|\\s+$"; "") | ascii_downcase | select(length > 0)] | length - (unique | length)`},
	"queue .[].podcast":   {"summary", "Rank normalized nonblank podcast IDs by frequency in this page.", `map(.podcast | gsub("^\\s+|\\s+$"; "") | ascii_downcase | select(length > 0)) | group_by(.) | map({id:.[0], episodes:length}) | sort_by(-.episodes)`},
	"queue .[].published": {"select", "Find page row numbers with no publication text.", `to_entries | map(select(.value.published | test("^\\s*$")) | .key + 1)`},
	"queue .[].title":     {"count", "Count titles repeated verbatim, ignoring blank titles.", `map(.title | select(test("\\S"))) | group_by(.) | map(select(length > 1)) | length`},
	"queue .[].url":       {"summary", "Summarize audio link schemes without printing URLs.", `map(.url | gsub("^\\s+|\\s+$"; "") | ascii_downcase | if startswith("https://") then "https" elif startswith("http://") then "http" else "other or missing" end) | group_by(.) | map({scheme:.[0], count:length})`},

	"queue shows .[].podcast":              {"count", "Count entries grouped under an unknown podcast.", `[.[] | select(.podcast == "") | .total] | add // 0`},
	"queue shows .[].total":                {"select", "Show the five largest returned groups with counts.", `sort_by(-.total)[:5] | map({podcast,total})`},
	"queue shows .[].unplayed":             {"select", "Find known shows where every matching episode is unplayed.", `map(select(.podcast != "" and .total > 0 and .total == .unplayed) | .podcast)`},
	"queue shows .[].in_progress":          {"count", "Count known shows with multiple entries with saved progress.", `map(select(.podcast != "" and .in_progress > 1)) | length`},
	"queue shows .[].conflicting_progress": {"select", "List affected groups in descending order of progress conflicts.", `map(select(.conflicting_progress > 0) | {podcast,conflicting_progress}) | sort_by(-.conflicting_progress)`},
	"queue shows .[].missing_audio_url":    {"select", "Find groups where every entry lacks an audio link.", `map(select(.total > 0 and .missing_audio_url == .total) | {podcast,total})`},
	"queue shows .[].missing_published":    {"count", "Total missing publication dates across returned groups.", `map(.missing_published) | add // 0`},
	"queue shows .[].first_position":       {"summary", "Rebuild the order of first appearances in Up Next.", `sort_by(.first_position) | map({first_position,podcast})`},
	"queue shows .[].last_position":        {"summary", "Count intervening positions outside each matching group.", `map({podcast,gaps:(.last_position - .first_position + 1 - .total)})`},

	"queue stats .total":                {"check", "Check that progress categories account for every entry.", `.total == (.unplayed + .in_progress + .conflicting_progress)`},
	"queue stats .shows":                {"convert", "Compute entries per known show or null without known shows.", `if .shows > 0 then (.total - .missing_show) / .shows else null end`},
	"queue stats .missing_show":         {"count", "Count entries attributable to known shows.", `.total - .missing_show`},
	"queue stats .unplayed":             {"convert", "Calculate the unplayed percentage or null for no matches.", `if .total > 0 then 100 * .unplayed / .total else null end`},
	"queue stats .in_progress":          {"check", "Check whether entries with progress outnumber unplayed ones.", `.in_progress > .unplayed`},
	"queue stats .conflicting_progress": {"count", "Count entries eligible for either progress filter.", `.total - .conflicting_progress`},
	"queue stats .missing_audio_url":    {"check", "Check that matches exist and all have audio links.", `.total > 0 and .missing_audio_url == 0`},
	"queue stats .missing_published":    {"summary", "Compare publication coverage with audio link coverage.", `{with_publication_text:(.total - .missing_published), linked:(.total - .missing_audio_url)}`},
	"queue stats .first_position":       {"check", "Check whether matches form a contiguous block in Up Next.", `.total > 0 and (.last_position - .first_position + 1 == .total)`},
	"queue stats .last_position":        {"convert", "Return the original position range or null for no matches.", `if .total > 0 then [.first_position,.last_position] else null end`},

	"now .generated_at": {"summary", "Attach the snapshot time to the local player state.", `{generated_at,local:.local.status}`},

	"now .local": {"check", "Detect a paused local player.", `.local.status == "paused"`},

	"now .local.status": {"check", "Check for active local playback.", `.local.status == "playing"`},

	"now .local.title":                {"check", "Check for a title without printing it.", `.local.title != null`},
	"now .local.error":                {"check", "Distinguish an explicit local error from a stopped player.", `.local | .status == "error" or .error != null`},
	"now .queue":                      {"summary", "Show queue state with a count only for successful reads.", `.queue | {status,total:(if .status == "ready" or .status == "empty" then .total else null end)}`},
	"now .queue.status":               {"check", "Confirm an empty queue using the lookup outcome.", `.queue.status == "empty"`},
	"now .queue.total":                {"select", "Return a usable queue count and omit failed reads.", `.queue | select(.status == "ready" or .status == "empty") | .total`},
	"now .queue.next_title":           {"check", "Detect a populated queue with a missing first title.", `.queue | .status == "ready" and .next_title == null`},
	"now .queue.in_progress_count":    {"select", "Find ready queues with resumable episode IDs.", `.queue | select(.status == "ready" and .in_progress_count > 0) | .in_progress_count`},
	"now .queue.error":                {"summary", "Pair the queue outcome with error presence for redacted logs.", `.queue | {status,has_error:has("error")}`},
	"now .auth":                       {"check", "Detect a loaded credential with an unauthorized queue response.", `.auth.authorization_present and .queue.status == "unauthorized"`},
	"now .auth.status":                {"check", "Require successful API verification in this snapshot.", `.auth.status == "verified"`},
	"now .auth.authorization_present": {"summary", "Compare credential presence with the reported authentication state.", `.auth | {authorization_present,status}`},
	"now .auth.source":                {"select", "Return the selected source only for loaded credentials.", `.auth | select(.authorization_present) | .source // empty`},
	"now .auth.method":                {"summary", "Group sign-in method and credential source with unknown fallbacks.", `.auth | {method:(.method // "unknown"),source:(.source // "unknown")}`},
	"now .auth.token_expiry_known":    {"check", "Detect a loaded credential without a known expiry.", `.auth | .authorization_present and (.token_expiry_known | not)`},
	"now .auth.token_expiry_unix":     {"convert", "Format a known snapshot expiry in UTC, returning null outside the date range.", `.auth | if .token_expiry_known and .token_expiry_unix != null then try (.token_expiry_unix | todateiso8601) catch null else null end`},
	"now .auth.error":                 {"count", "Count reported errors across the account and queue probes.", `[.auth.error,.queue.error] | map(select(. != null)) | length`},
	"now .actions":                    {"count", "Count distinct suggested actions without executing them.", `.actions | unique | length`},
	"now .warnings":                   {"check", "Detect any warnings even when the list is omitted.", `(.warnings | length) > 0`},

	"doctor .mode":             {"summary", "Pair the diagnostic mode with its overall outcome.", `{mode,status}`},
	"doctor .status":           {"check", "Check the overall outcome against the most severe check count.", `.status == (if .counts.fail > 0 then "fail" elif .counts.warn > 0 then "warn" else "ok" end)`},
	"doctor .checks":           {"summary", "Group check IDs by outcome.", `.checks | group_by(.status) | map({status:.[0].status,ids:map(.id)})`},
	"doctor .checks[].id":      {"select", "Find the first failing check in report order.", `first(.checks[] | select(.status == "fail") | .id) // null`},
	"doctor .checks[].status":  {"select", "List warning IDs without the messages.", `[.checks[] | select(.status == "warn") | .id]`},
	"doctor .checks[].code":    {"select", "Collect distinct diagnostic codes for nonpassing checks.", `[.checks[] | select(.status != "ok") | .code // empty] | unique`},
	"doctor .checks[].message": {"count", "Count distinct messages across failed checks without displaying them.", `[.checks[] | select(.status == "fail") | .message] | unique | length`},
	"doctor .checks[].hint":    {"select", "Find problems without recovery guidance.", `[.checks[] | select(.status != "ok" and .hint == null) | .id]`},
	"doctor .counts":           {"check", "Verify the counts add up to the number of checks.", `(.counts | .ok + .warn + .fail) == (.checks | length)`},
	"doctor .counts.ok":        {"convert", "Compute the pass rate as a percentage when checks ran.", `if (.checks | length) > 0 then 100 * .counts.ok / (.checks | length) else null end`},
	"doctor .counts.warn":      {"check", "Detect warnings without failures.", `.counts.warn > 0 and .counts.fail == 0`},
	"doctor .counts.fail":      {"count", "Count checks needing attention across both severities.", `.counts.warn + .counts.fail`},
	"doctor .suggested_fixes":  {"check", "Detect failed checks without suggested commands.", `.counts.fail > 0 and (.suggested_fixes | length) == 0`},

	"setup .mode":            {"summary", "Pair setup mode with API verification and outcome.", `{mode,status,api_verified}`},
	"setup .status":          {"check", "Detect a successful setup report without positive API verification.", `.status == "ok" and (.api_verified | not)`},
	"setup .api_verified":    {"check", "Require both a passing setup and verified API access.", `.status == "ok" and .api_verified`},
	"setup .steps":           {"count", "Count attempted steps excluding skips.", `[.steps[] | select(.status != "skip")] | length`},
	"setup .steps[].id":      {"summary", "Build an ordered step and outcome checklist.", `.steps | map([.id,.status])`},
	"setup .steps[].status":  {"select", "Find skipped setup steps in execution order.", `[.steps[] | select(.status == "skip") | .id]`},
	"setup .steps[].message": {"select", "Show the first failing setup message for local review.", `first(.steps[] | select(.status == "fail") | .message) // null`},
	"setup .steps[].hint":    {"select", "Collect unique recovery hints from nonpassing steps.", `[.steps[] | select(.status != "ok") | .hint // empty] | unique`},
	"setup .next":            {"count", "Count suggested follow-ups when the list may be omitted.", `.next | length`},
	"setup .error":           {"check", "Check whether a failed setup included a failure message.", `.status == "fail" and .error != null`},

	"config sources .[].setting":     {"summary", "Build a setting to source dictionary without values.", `map({key:.setting,value:.source}) | from_entries`},
	"config sources .[].source":      {"select", "List settings supplied by environment overrides.", `[.[] | select(.source == "environment") | .setting]`},
	"config sources .[].saved":       {"select", "Find stored fields marked empty rather than absent.", `[.[] | select(.saved == "empty") | .setting]`},
	"config sources .[].environment": {"select", "List distinct environment variable names without their contents.", `[.[] | .environment | select(length > 0)] | unique`},

	"auth status .api_headers_count":       {"check", "Detect configured headers without a loaded API credential.", `.api_headers_count > 0 and (.authorization_present | not)`},
	"auth status .authorization_present":   {"summary", "Distinguish a credential loading error from an absent credential.", `if .error != null then "error" elif .authorization_present then "present" else "absent" end`},
	"auth status .email":                   {"check", "Check whether personal identifiers need redaction.", `has("email") or has("account_id")`},
	"auth status .source":                  {"summary", "Report credential origin and expiry availability without identifiers.", `{source,token_expiry_known}`},
	"auth status .token_seconds_remaining": {"convert", "Calculate remaining full minutes, clamping expired lifetimes to zero.", `.token_seconds_remaining | if . == null then null else ([0,.] | max / 60 | floor) end`},
	"auth status .token_expiry_known":      {"check", "Check for a known expiry at or before inspection time.", `.token_expiry_known and .token_seconds_remaining != null and .token_seconds_remaining <= 0`},

	"auth verify .status":              {"check", "Identify a temporary verification failure for later retry.", `.status == "unverified"`},
	"auth verify .verified":            {"check", "Require a verified result without a reported persistence problem.", `.verified and .persistence_outcome == null`},
	"auth verify .error":               {"summary", "Report verification outcome and error presence without private text.", `{status,verified,has_error:has("error")}`},
	"auth verify .persistence_outcome": {"select", "Show partial persistence outcomes for manual follow-up.", `select(.persistence_outcome != null) | {status,persistence_outcome}`},

	"web status .state":            {"check", "Identify a player state that warrants another observation.", `.state == "loading" or .state == "transition" or .state == "unknown"`},
	"web status .position_seconds": {"summary", "Report position with the state, distinguishing a missing time from zero.", `{state,measured:has("position_seconds"),seconds:.position_seconds}`},
}
