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
		{"queue api shows", "--json --plain --search --limit --offset --show-id --audio --since --before --publication --occurrence --unplayed --in-progress --jsonl --header --columns --min-count --top"},
		{"queue api stats", "--json --plain --search --limit --offset --show-id --audio --since --before --publication --occurrence --unplayed --in-progress"},
		{"queue api ls", "--jsonl --header --columns --json --plain --raw --search --limit --offset --show-id --audio --since --before --publication --occurrence --unplayed --in-progress --count"},
		{"queue api pick", "--search --limit --recent --unplayed --in-progress --no-play --browser --browser-app --url-contains --web-base"},
		{"auth status", "--json --plain"},
		{"auth refresh", "--json --plain"},
		{"auth verify", "--json --plain"},
		{"auth logout", "--json --plain"},
		{"queue ls", "--jsonl --header --columns --json --plain --search --limit --offset --count --browser --browser-app --url-contains"},
		{"local pick", "--search --limit --recent --unplayed --in-progress --from-start"},
		{"local status", "--json --plain"},
		{"har summarize", "--jsonl --header --columns --host --json --method --min-count --path-prefix --plain --status --stdin --top"},
		{"har statuses", "--by-host --by-method --jsonl --header --columns --host --json --method --min-count --path-prefix --plain --status --stdin --top"},
		{"har hosts", "--jsonl --header --columns --host --json --method --min-count --path-prefix --plain --status --stdin --top"},
		{"har graphql", "--jsonl --header --columns --host --json --method --min-count --path-prefix --plain --status --stdin --top"},
		{"config show", "--json --saved --reveal-secrets"},
		{"config init", "--force"},
		{"queue api add", "--episode-json --uuid --podcast --title --published --url --raw"},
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
		{"queue ls --columns=ti", "--columns=title", "Trimmed link title"},
		{"har hosts --status 3", "3xx", "Redirection responses"},
		{"har hosts --columns un", "unknown", "Count with missing"},
		{"har hosts --status=un", "--status=unknown", "Missing response"},
		{"har statuses --method PA", "PATCH", "Requests to apply"},
		{"config set browser br", "brave", "Default macOS app: Brave Browser"},
		{"web tabs --browser ch", "chrome", "Default macOS app: Google Chrome"},
		{"completion z", "zsh", "Generate an autoload"},
		{"alias f", "fish", "Define pc as a Fish wrapper"},
		{"config init --fo", "--force", "Replace an existing"},
		{"queue api remove --fo", "--force", "Remove without"},
		{"queue --ra", "--raw", "Fetch the full"},
		{"help queue api bu", "bump", "Preview moving"},
		{"doctor explain doctor.auth.session_m", "doctor.auth.session_missing", ""},
		{"play --lo", "--local", "Start local playback"},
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
