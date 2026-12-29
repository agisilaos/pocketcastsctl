package main

import (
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
		{"queue api ls", "--json --plain --raw --search --limit"},
		{"queue api pick", "--search --limit --recent --unplayed --in-progress --no-play --browser --browser-app --url-contains --web-base"},
		{"auth status", "--json --plain"},
		{"auth refresh", "--json --plain"},
		{"auth verify", "--json --plain"},
		{"auth logout", "--json --plain"},
		{"queue ls", "--json --plain --search --limit --browser --browser-app --url-contains"},
		{"local pick", "--search --limit --recent --unplayed --in-progress --from-start"},
		{"local status", "--json --plain"},
		{"har summarize", "--host --json --method --min-count --path-prefix --plain --stdin --top"},
		{"har graphql", "--host --json --method --min-count --path-prefix --plain --stdin --top"},
		{"config show", "--json --saved --reveal-secrets"},
		{"config init", "--force"},
		{"queue api add", "--episode-json --uuid --podcast --title --published --url --raw"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			assertCandidates(t, query(t, "--", strings.Fields(tc.command)), strings.Fields(tc.want))
		})
	}
}
