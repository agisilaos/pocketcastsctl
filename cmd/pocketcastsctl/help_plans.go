package main

import (
	"slices"
	"strings"
)

// Plans describe the selected command, never the state of this machine.
type commandPlan struct {
	Topic  string `json:"topic"`
	Before string `json:"before"`
	Effect string `json:"effect"`
	Check  string `json:"check,omitempty"`
}

var commandPlans = map[string]*commandPlan{
	"alias": {Topic: "shell",
		Before: "Choose bash, zsh or fish to match the shell that will load the function.",
		Effect: "Prints a definition to stdout. Loading it leaves an existing pc command alone.",
	},
	"completion": {Topic: "shell",
		Before: "Choose the target shell and a writable destination if saving the script.",
		Effect: "Prints shell code without installing it. A loaded script keeps its embedded suggestions until regenerated.",
	},
	"auth import-browser": {Topic: "session",
		Before: "Sign in to the Web Player first. Select a Chrome or Dia profile if several match, and omit --profile for Safari.",
		Effect: "Validates the imported session against the API before saving it in Keychain. An active environment credential blocks replacement.",
		Check:  "Check the source and account with auth status before relying on the imported profile.",
	},
	"auth login": {Topic: "session",
		Before: "Use the hidden password prompt or supply --email with --password-stdin for scripts.",
		Effect: "Validates the new API session and saves tokens in Keychain. Replacing a different or unknown account may require confirmation.",
		Check:  "If saving reports a partial failure, inspect auth status before attempting another login.",
	},
	"auth logout": {Topic: "session",
		Before: "Check which profile is active. Profiles for the same account can share Keychain items.",
		Effect: "Clears the saved CLI session. The Web Player and any process-level access token remain independent.",
		Check:  "If auth status still reports environment, check POCKETCASTS_ACCESS_TOKEN in the invoking process.",
	},
	"auth refresh": {Topic: "session",
		Before: "A saved refresh token is required. A process-only access token cannot be refreshed.",
		Effect: "Requests new API credentials and can update both Keychain items and saved session metadata.",
		Check:  "Inspect token_expiry_known with auth status --json before interpreting a missing expiration time.",
	},
	"auth status": {Topic: "session",
		Before: "Run under the same environment as the command whose credentials you want to inspect.",
		Effect: "Resolves local credential sources, potentially consulting Keychain, without testing server acceptance.",
	},
	"auth verify": {Topic: "session",
		Before: "Use a configured API session with network access. Local credential presence alone is insufficient.",
		Effect: "Contacts the API and may refresh the stored session. A transient failure can leave verification inconclusive.",
		Check:  "Check verified and status in JSON. Distinguish unverified from unauthorized before replacing credentials.",
	},
	"config path": {Topic: "settings",
		Before: "Use the same POCKETCASTS_CONFIG override as the process you are diagnosing.",
		Effect: "Prints the resolved location even when no file exists. The path may identify your home directory.",
	},
	"config set": {Topic: "settings",
		Before: "Supply the browser setting and a supported name. Check config path before editing a shared profile.",
		Effect: "Writes the browser preference to the selected configuration. Environment overrides can still determine the effective choice.",
		Check:  "Compare config show --saved with config sources if the active browser differs.",
	},
	"config show": {Topic: "settings",
		Before: "Use --saved to isolate the file from defaults and environment overrides.",
		Effect: "Displays settings without editing the profile. Header masking does not hide every account identifier.",
	},
	"config sources": {Topic: "settings",
		Before: "Use the environment of the process you want to trace. A missing profile can still have effective settings.",
		Effect: "Reports the selected layers without opening Keychain or testing credential availability.",
	},
	"continue": {Topic: "playback",
		Before: "Needs live Up Next and saved progress. Use mpv for --local or a signed-in Web Player for web playback.",
		Effect: "One match can start immediately. Multiple matches prompt for an original position. Use --dry-run to list candidates only.",
		Check:  "If playback is uncertain, check local status or web status --details before trying again.",
	},
	"doctor": {Topic: "diagnostics",
		Before: "Choose --quick for local checks. Full validation can need network access and a configured session.",
		Effect: "The full check can refresh credentials. The --fix option previews suggestions instead of applying them.",
		Check:  "Look up a reported code with doctor explain before acting on its suggested repair.",
	},
	"doctor explain": {Topic: "diagnostics",
		Before: "Provide one diagnostic code or use --list followed by optional search terms.",
		Effect: "Reads the diagnostic catalog without rerunning the failing check or applying a fix.",
	},
	"local pause": {Topic: "playback",
		Before: "Target playback managed by this CLI on this Mac. A Web Player tab is a separate session.",
		Effect: "Pauses the local player while keeping the session available to resume.",
		Check:  "Look for paused in local status before assuming an interruption preserved the session.",
	},
	"local play": {Topic: "playback",
		Before: "Choose an Up Next episode with an audio link. Starting at a saved position requires mpv.",
		Effect: "Starts local playback unless --dry-run is set. Use --from-start to ignore progress for this start.",
		Check:  "Check local status for the selected title. A preview alone cannot confirm the audio started.",
	},
	"local resume": {Topic: "playback",
		Before: "An existing paused local session is needed. A saved queue position alone cannot restore the player.",
		Effect: "Continues the existing local session without choosing a different Up Next entry.",
		Check:  "If local status reports stopped, preview unfinished episodes with continue --dry-run.",
	},
	"local status": {Topic: "playback",
		Before: "Run on the Mac that owns the CLI playback session. No episode selector is needed.",
		Effect: "Reports managed local state independently of the Web Player. An inactive player can have no title.",
	},
	"local stop": {Topic: "playback",
		Before: "Identify the active local episode with local status before ending it.",
		Effect: "Requests termination of the managed player and waits for shutdown. This ends the session that local resume would use.",
		Check:  "Check for stopped in local status if shutdown times out.",
	},
	"now": {Topic: "diagnostics",
		Before: "Browser automation, local playback and API access are probed separately. One can be unavailable while others work.",
		Effect: "Reads multiple sources. --verify-auth requests API validation and --interactive can run a chosen suggestion.",
		Check:  "Inspect queue.status before trusting a zero count and check each failed probe separately.",
	},
	"pick": {Topic: "playback",
		Before: "Needs an account queue and an interactive choice. Filters narrow the candidate set before selection.",
		Effect: "The default choice targets the Web Player. --local selects this Mac and --id-only prints the selected UUID without starting playback.",
		Check:  "For --id-only, discard partial output on failure before passing an ID to another command.",
	},
	"play": {Topic: "playback",
		Before: "Choose by position, UUID or title from Up Next. Web playback also needs browser access.",
		Effect: "Resolves the selector before starting web playback. --dry-run prints the match without opening the player.",
		Check:  "Compare web status --details with the intended title. Recheck a transition before repeating the action.",
	},
	"queue": {Topic: "queue",
		Before: "Use an API session. Position numbers refer to the original queue, even after filtering or paging.",
		Effect: "Lists account episodes without reordering them. An opted-in display cache can supply recent results.",
		Check:  "Before using a position for playback, confirm its current match with play --dry-run and the selector.",
	},
	"queue add": {Topic: "queue",
		Before: "Supply either a full episode UUID or --episode-json and use an account with queue access.",
		Effect: "Can change account Up Next. The --dry-run preview reads a fresh queue without sending an add request.",
		Check:  "After a confirmation write error, inspect Up Next before retrying to avoid another addition.",
	},
	"queue rm": {Topic: "queue",
		Before: "Use full episode UUIDs for scripts. Without IDs, choose interactively. Noninteractive removal requires --force.",
		Effect: "Can remove multiple entries from account Up Next. --dry-run checks targets without removing them, even with --force.",
		Check:  "After an uncertain result, check the remaining UUIDs before retrying any part of the removal.",
	},
	"queue shows": {Topic: "queue",
		Before: "Use a readable account queue. Apply episode filters before interpreting group sizes or --min-count.",
		Effect: "Groups matches by podcast ID. Human output can look up show names, while structured output skips that lookup.",
	},
	"queue stats": {Topic: "queue",
		Before: "Use a readable queue and match the listing filters when comparing counts.",
		Effect: "Reports all matches without episode titles. Conflicting progress is counted separately from both progress filters.",
	},
	"setup": {Topic: "session",
		Before: "Use an interactive terminal for guided sign-in. Noninteractive setup can skip authentication.",
		Effect: "Can save credentials and check API access. A successful process exit does not guarantee verification.",
		Check:  "Check api_verified and the individual steps in setup JSON before scheduling account commands.",
	},
	"web login": {Topic: "playback",
		Before: "Choose a browser or application that can open the Web Player sign-in page.",
		Effect: "Opens the page and can save the browser preference. Browser sign-in does not itself configure CLI API access.",
		Check:  "After signing in, use web status to check tab access and auth status separately for API credentials.",
	},
	"web pause": {Topic: "playback",
		Before: "Use an accessible Web Player tab. Narrow the URL match if multiple pages could be selected.",
		Effect: "Requests pause in the selected tab without pausing CLI-managed local audio.",
		Check:  "Read web status with the same browser and URL selection to check for paused.",
	},
	"web play": {Topic: "playback",
		Before: "Use a Web Player tab with a current episode. This command accepts no Up Next selector.",
		Effect: "Requests playback in the selected tab rather than resolving a new queue position.",
		Check:  "If web status shows no_episode, use play with an episode selector to choose a target.",
	},
	"web status": {Topic: "playback",
		Before: "Needs a matching Web Player tab and browser automation access. API sign-in alone is insufficient.",
		Effect: "Reads player state without requesting playback. Details can include private episode and podcast titles.",
		Check:  "When the state is transition, wait for a stable observation before relying on the displayed title.",
	},
	"web toggle": {Topic: "playback",
		Before: "Select the intended Web Player tab and check its current state when the desired outcome matters.",
		Effect: "Switches playback direction according to current state. Repeating the request can undo the first action.",
		Check:  "After an uncertain response, read web status first and use web play or web pause for a specific outcome.",
	},
}

func directoryTerms(terms []string) []string {
	result := slices.Clone(terms)
	result = append(result, "plan.all")
	for name, plan := range commandPlans {
		result = append(result, commandSelector(name), "plan."+plan.Topic)
	}
	slices.Sort(result)
	return slices.Compact(result)
}

type directoryQuery struct {
	text, flags    []string
	command, topic string
	invalid        bool
}

func parseDirectoryQuery(words []string) directoryQuery {
	var q directoryQuery
	for _, word := range words {
		switch {
		case strings.HasPrefix(word, "cmd."):
			if word == "cmd." || q.command != "" && q.command != word {
				q.invalid = true
			}
			q.command = word
		case strings.HasPrefix(word, "plan."):
			topic := strings.TrimPrefix(word, "plan.")
			if topic == "" || q.topic != "" && q.topic != topic {
				q.invalid = true
			}
			q.topic = topic
		case strings.HasPrefix(word, "--"):
			q.flags = append(q.flags, word)
		default:
			q.text = append(q.text, word)
		}
	}
	return q
}

func (entry helpEntry) matches(q directoryQuery) bool {
	if len(q.flags) > 0 {
		syntax, _, _ := strings.Cut(entry.Usage, "\n")
		if len(entry.Aliases) > 0 {
			syntax += " " + strings.Join(entry.Aliases, " ")
		}
		if !matchesHelp(q.flags, "", syntax) {
			return false
		}
	}
	if len(q.text) == 0 {
		return true
	}
	summary := entry.Command + " " + entry.Summary + " " + strings.Join(entry.Aliases, " ")
	if p := entry.Plan; p != nil {
		summary += " " + p.Before + " " + p.Effect + " " + p.Check
	}
	return matchesHelp(q.text, summary, "")
}
