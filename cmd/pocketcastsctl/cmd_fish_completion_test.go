package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestFishCompletionUsesExactCommandFlags(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	query := cli.completionQueries(t, "fish")
	for _, tc := range []struct {
		command string
		want    string
	}{
		{"queue shows", "--json --plain --search --since --before --unplayed --in-progress --jsonl --header --columns --min-count --top"},
		{"queue stats", "--json --search --show-id --since --before --unplayed --in-progress"},
		{"queue", "--jsonl --header --columns --json --plain --search --limit --offset --show-id --since --before --unplayed --in-progress --count"},
		{"pick", "--local --search --limit --recent --unplayed --in-progress --id-only --browser --browser-app --url-contains --web-base"},
		{"auth status", "--json --plain"},
		{"auth refresh", "--json --plain"},
		{"auth verify", "--json --plain"},
		{"auth logout", "--json --plain"},
		{"pick --local", "--search --limit --recent --unplayed --in-progress --from-start"},
		{"local status", "--json --plain"},
		{"config show", "--json --saved"},
		{"queue add", "--episode-json --dry-run"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			assertCandidates(t, query(t, "--", strings.Fields(tc.command)), strings.Fields(tc.want))
		})
	}
}

func TestFishCompletionDescriptions(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	fish, script := cli.completionShell(t, "fish")
	for _, tc := range []struct{ line, word, note string }{
		{"queue --columns title,uu", "title,uuid", "Full episode UUID"},
		{"config set browser br", "brave", "Default macOS app: Brave Browser"},
		{"completion z", "zsh", "Generate an autoload"},
		{"alias f", "fish", "Define pc as a Fish wrapper"},
		{"queue rm --fo", "--force", "Remove without"},
		{"doctor explain doctor.auth.session_m", "doctor.auth.session_missing", ""},
		{"play --lo", "--local", "Start local playback"},
		{"help --fields key.token_sec", "key.token_seconds_remaining", "In auth status."},
		{"help --examples column.pos", "column.position", "Original one-based"},
		{"help --json-flags cmd.queue.r", "cmd.queue.rm", "Choose an episode"},
		{"help --json-fields guard.op", "guard.optional", "Check optional"},
		{"help --fields value.em", "value.empty", "A confirmed empty queue"},
		{"help --fields sample.no", "sample.none", "Examples that emit no row"},
		{"help --json-fields jq.ch", "jq.check", "Test a condition"},
		{"help --json-fields type.n", "type.number", "Numeric input"},
		{"help --json-fields --json-ex", "--json-examples", "Task descriptions"},
		{"help --list plan.qu", "plan.queue", "Review Up Next"},
		{"help --plain plan.se", "plan.session", "Review setup"},
		{"help --json plan.sh", "plan.shell", "Generate shell"},
		{"help --fields token_sec", "token_seconds_remaining", ".token_seconds_remaining (number?)"},
		{"help --json-fields queue", "queue", ".queue (object)"},
		{"help --layout key.queue_in", "key.queue_in_progress", "Distinct episode IDs"},
		{"help --json-layout key.id", "key.id", "Doctor check ID or displayed queue episode ID."},
		{"help --fl", "--flags", "Compare flag"},
	} {
		cmd := exec.Command(fish, "--no-config", "-c", "complete -c pocketcastsctl -e; source $argv[1]; complete -C $argv[2]", script, "pocketcastsctl "+tc.line)
		cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "XDG_CONFIG_HOME="+t.TempDir())
		got, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(strings.TrimSpace(string(got)), tc.word+"\t"+tc.note) {
			t.Errorf("%s: %v %q", tc.line, err, got)
		}
	}
}
