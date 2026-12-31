package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Compare the private model with the actual parser help, including the options
// accepted only for compatibility. This deliberately does not parse usageText:
// synopsis text omits some accepted options and is owned by a separate task.
func TestCompletionTreeMatchesParsers(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	paths := map[string]bool{}
	walkCompletion(cli.completionTree(), "", func(node completionCommand, path string) {
		paths[path] = true
		if len(node.options) == 0 {
			return
		}
		args := strings.Fields(path)
		if path == "queue" {
			// Bare --help lists the group. A listing flag selects the API parser.
			args = append(args, "--limit", "1")
		}
		code, stdout, stderr := cli.runForTest(t, append(args, "--help"), "")
		if code != 0 {
			t.Fatalf("%s help: exit %d: %s", path, code, stderr)
		}
		found := map[string]bool{}
		for _, match := range regexp.MustCompile(`(?m)^  -([a-z][a-z-]*)([^\n]*)$`).FindAllStringSubmatch(stdout+stderr, -1) {
			found[match[1]] = strings.TrimSpace(match[2]) != ""
		}
		want := map[string]bool{}
		for _, option := range node.options {
			want[option.name] = option.takesValue
		}
		if !reflect.DeepEqual(found, want) {
			t.Errorf("%s options (true = takes value): parser %v, completion %v", path, found, want)
		}
	})
	for path := range usageText {
		if !paths[path] {
			t.Errorf("documented command %q missing from completion tree", path)
		}
	}
}

func (cli *invocation) completionShell(t *testing.T, shell string) (string, string) {
	t.Helper()
	executable, err := exec.LookPath(shell)
	if err != nil {
		t.Skipf("%s unavailable: %v", shell, err)
	}
	code, script, stderr := cli.runForTest(t, []string{"completion", shell}, "")
	if code != 0 || stderr != "" {
		t.Fatalf("%s completion generation: code=%d stderr=%q", shell, code, stderr)
	}
	path := filepath.Join(t.TempDir(), "completion."+shell)
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-n", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s syntax: %v\n%s", shell, err, output)
	}
	return executable, path
}

// Keep one real shell per group of sequential subtests. NUL separates
// literal arguments and terminates each reply, even for an empty match set.
func (cli *invocation) completionQueries(t *testing.T, shell string) func(*testing.T, string, []string) []string {
	t.Helper()
	executable, script := cli.completionShell(t, shell)
	const readQuery = `
read_query() {
  local n word
  IFS= read -r -d '' line || return 1
  IFS= read -r -d '' n || exit 1
  request=(pocketcastsctl)
  while (( n-- > 0 )); do
    IFS= read -r -d '' word || exit 1
    request+=("$word")
  done
}
`
	var cmd *exec.Cmd
	quote := completionQuote
	switch shell {
	case "bash":
		cmd = exec.Command(executable, "--noprofile", "--norc", "-c", readQuery+`
source "$1" || exit 1
LC_ALL=C
while read_query; do
  COMP_LINE="$line"; COMP_POINT=${#COMP_LINE}
  COMP_WORDS=("${request[@]}"); COMP_CWORD=$((${#COMP_WORDS[@]}-1))
  _pocketcastsctl_completions || exit 1
  printf '%s\n' "${COMPREPLY[@]}"
  printf '\0'
done`, "_", script)
	case "zsh":
		// Capture the real adapter's compadd array outside an interactive PTY.
		cmd = exec.Command(executable, "-f", "-c", readQuery+`
compadd() {
  local candidate
  [[ "$1" == -d && "$3" == -a ]] || return 1
  local -a matches labels
  matches=("${(@P)4}")
  labels=("${(@P)2}")
  (( ${#matches} == ${#labels} )) || return 1
  local i=1
  for candidate in "${matches[@]}"; do
    [[ "$labels[i]" == "$candidate"* ]] || return 1
    [[ -n "$candidate" ]] || { print -u2 "empty completion match"; return 1; }
    (( ++i ))
  done
  print -rl -- "${matches[@]}"
}
while read_query; do
  words=("${request[@]}"); CURRENT=${#words[@]}
  if (( $# )); then
    # Sourcing the generated script also runs the first completion.
    source "$1" || exit 1
    shift
  else
    _pocketcastsctl_completions || exit 1
  fi
  printf '\0'
done`, "_", script)
	case "fish":
		quote = completionFishQuote
		cmd = exec.Command(executable, "--no-config", "-c", `
complete -c pocketcastsctl -e
source $argv[1]; or exit 1
while read --null line
  complete -C "$line"; or exit 1
  printf '\0'
end`, script)
	}
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "XDG_CONFIG_HOME="+t.TempDir())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		if err := cmd.Wait(); err != nil || stderr.Len() != 0 {
			t.Errorf("%s completions: %v\n%s", shell, err, stderr.String())
		}
	})
	replies := bufio.NewReader(out)
	return func(t *testing.T, cur string, prior []string) []string {
		t.Helper()
		line := "pocketcastsctl " + completionWords(prior, quote) + " " + cur
		fields := []string{line}
		if shell != "fish" {
			fields = append(fields, strconv.Itoa(len(prior)+1))
			fields = append(fields, prior...)
			fields = append(fields, cur)
		}
		if _, err := in.Write([]byte(strings.Join(fields, "\x00") + "\x00")); err != nil {
			t.Fatalf("%s %v cur=%q: %v", shell, prior, cur, err)
		}
		output, err := replies.ReadString(0)
		if err != nil {
			t.Fatalf("%s %v cur=%q: %v\n%s", shell, prior, cur, err, output)
		}
		var candidates []string
		for _, line := range strings.Split(strings.TrimSpace(strings.TrimSuffix(output, "\x00")), "\n") {
			if line != "" {
				candidates = append(candidates, strings.SplitN(line, "\t", 2)[0])
			}
		}
		sort.Strings(candidates)
		return candidates
	}
}

func assertCandidates(t *testing.T, got, want []string) {
	t.Helper()
	want = append([]string(nil), want...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates = %q, want %q", got, want)
	}
}

func TestCompletionScriptsEveryPath(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			query := cli.completionQueries(t, shell)
			walkCompletion(cli.completionTree(), "", func(node completionCommand, path string) {
				t.Run(path, func(t *testing.T) {
					var want []string
					for _, child := range node.children {
						want = append(want, child.name)
					}
					for _, option := range node.options {
						if path == "pick" && option.name == "from-start" {
							continue
						} // Requires --local first in completion.
						want = append(want, "--"+option.name)
					}
					want = append(want, node.values...)
					assertCandidates(t, query(t, "", strings.Fields(path)), want)
					for _, option := range node.options {
						if !option.takesValue {
							continue
						}
						prior := append(strings.Fields(path), "--"+option.name)
						assertCandidates(t, query(t, "", prior), option.values)
					}
				})
			})
		})
	}
}

func TestCompletionValuesAndScope(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	cases := []struct {
		name  string
		prior []string
		cur   string
		want  []string
	}{
		{"boolean choice", []string{"queue"}, "--plain=", []string{"--plain=false", "--plain=true"}},
		{"partial negative", []string{"now", "--watch"}, "--watch=f", []string{"--watch=false"}},
		{"single dash assignment", []string{"local", "play", "1"}, "-dry-run=t", []string{"-dry-run=true"}},
		{"unknown option assignment", []string{"local", "play"}, "--wat=", nil},
		{"free text assignment", []string{"queue"}, "--search=", nil},
		{"explicit empty field still conflicts", []string{"queue", "add", "--url="}, "--ep", nil},
		{"directory modes", []string{"help"}, "--", []string{"--list", "--plain", "--json", "--examples", "--flags", "--fields", "--json-fields", "--json-flags", "--json-examples", "--layout", "--json-layout", "--schema", "--jq-errors", "--typescript", "--python", "--swift", "--go"}},
		{"schema command", []string{"help", "--schema"}, "cmd.queue.sh", []string{"cmd.queue.shows"}},
		{"swift report", []string{"help", "--swift"}, "cmd.config.s", []string{"cmd.config.show", "cmd.config.sources"}},
		{"go column", []string{"help", "--go"}, "key.saved_", []string{"key.saved_seconds"}},
		{"python report", []string{"help", "--python"}, "cmd.config.s", []string{"cmd.config.show", "cmd.config.sources"}},
		{"typescript column", []string{"help", "--typescript"}, "key.saved_", []string{"key.saved_seconds"}},
		{"diagnostic column", []string{"help", "--jq-errors"}, "key.saved_", []string{"key.saved_seconds"}},
		{"field guards", []string{"help", "--fields"}, "guard.", []string{"guard.all", "guard.optional", "guard.required"}},
		{"column guards", []string{"help", "--json-layout"}, "guard.", []string{"guard.all"}},
		{"field option", []string{"help", "--fields"}, "--l", []string{"--list"}},
		{"layout exact key", []string{"help", "--layout"}, "key.queue_in", []string{"key.queue_in_progress"}},
		{"layout command", []string{"help", "--json-layout"}, "cmd.queue.sh", []string{"cmd.queue.shows"}},
		{"layout formats", []string{"help", "--layout"}, "--json", []string{"--json", "--jsonl"}},
		{"layout key", []string{"help", "--layout"}, "queue_in", []string{"queue_in_progress"}},
		{"layout selector", []string{"help", "--json-layout"}, "--col", []string{"--columns"}},
		{"sample kind", []string{"help", "--fields"}, "sample.n", []string{"sample.none", "sample.null", "sample.number"}},
		{"recipe category", []string{"help", "--fields"}, "jq.co", []string{"jq.convert", "jq.count"}},
		{"field type", []string{"help", "--json-fields"}, "type.n", []string{"type.number"}},
		{"field value", []string{"help", "--fields"}, "value.unv", []string{"value.unverified"}},
		{"field key", []string{"help", "--json-fields"}, "key.token_sec", []string{"key.token_seconds_remaining"}},
		{"field scope", []string{"help", "--fields"}, "cmd.queue.", []string{"cmd.queue.shows", "cmd.queue.stats"}},
		{"field name", []string{"help", "--fields"}, "token_sec", []string{"token_seconds_remaining"}},
		{"export nested field", []string{"help", "--json-fields"}, "in_progress_c", []string{"in_progress_count"}},
		{"field command", []string{"help", "--fields"}, "que", []string{"queue"}},
		{"exact flag command", []string{"help", "--flags"}, "cmd.queue.", []string{"cmd.queue.add", "cmd.queue.rm", "cmd.queue.shows", "cmd.queue.stats"}},
		{"exact JSON flag command", []string{"help", "--json-flags"}, "cmd.local.", []string{"cmd.local.play", "cmd.local.status"}},
		{"flag guide", []string{"help", "--flags"}, "--fo", []string{"--force"}},
		{"export example option", []string{"help", "--json-examples"}, "--dry", []string{"--dry-run"}},
		{"export flag name", []string{"help", "--json-flags"}, "--fo", []string{"--force"}},
		{"example invocation", []string{"help", "--examples"}, "cmd.queue.sh", []string{"cmd.queue.shows"}},
		{"example column", []string{"help", "--json-examples"}, "column.uu", []string{"column.uuid"}},
		{"example command", []string{"help", "--examples"}, "que", []string{"queue"}},
		{"example flag", []string{"help", "--examples"}, "--dry", []string{"--dry-run"}},
		{"example omits unused flags", []string{"help", "--examples"}, "--force", nil},
		{"directory plan", []string{"help", "--list"}, "plan.s", []string{"plan.session", "plan.settings", "plan.shell"}},
		{"directory scope", []string{"help", "--json"}, "cmd.queue.", []string{"cmd.queue.add", "cmd.queue.rm", "cmd.queue.shows", "cmd.queue.stats"}},
		{"directory flag", []string{"help", "--json"}, "--brow", []string{"--browser", "--browser-app"}},
		{"directory command", []string{"help", "--plain"}, "que", []string{"queue"}},
		{"directory nested option", []string{"help", "--list"}, "--epi", []string{"--episode-json"}},
		{"help shortcut", []string{"help"}, "pla", []string{"play"}},
		{"help config leaf", []string{"help", "config", "set"}, "", nil},
		{"help excludes version", []string{"help"}, "ver", nil},
		{"help setup", []string{"help", "setup"}, "", nil},
		{"local status formats", []string{"local", "status", "--json"}, "--p", []string{"--plain"}},
		{"local shortcut formats", []string{"status", "--local", "--plain"}, "--j", []string{"--json"}},
		{"web status formats", []string{"status", "--json"}, "--p", nil},
		{"quick doctor", []string{"doctor", "--quick"}, "--f", []string{"--fix"}},
		{"watch json", []string{"now", "--watch"}, "--j", nil},
		{"watch plain", []string{"now", "--watch"}, "--p", nil},
		{"watch interactive", []string{"now", "--watch"}, "--inter", []string{"--interval"}},
		{"interactive watch", []string{"now", "--interactive"}, "--w", nil},
		{"interactive json", []string{"now", "--interactive"}, "--j", nil},
		{"interactive plain", []string{"now", "--interactive"}, "--p", nil},
		{"json watch", []string{"now", "--json"}, "--w", nil},
		{"json interactive", []string{"now", "--json"}, "--intera", nil},
		{"plain watch", []string{"now", "--plain"}, "--w", nil},
		{"plain interactive", []string{"now", "--plain"}, "--intera", nil},
		{"watch reset", []string{"now", "--watch", "--watch=false"}, "--j", []string{"--json"}},
		{"page excludes raw", []string{"queue", "--offset", "4"}, "--ra", nil},
		{"queue count progress", []string{"queue", "--count"}, "--in", []string{"--in-progress"}},
		{"queue pick unplayed", []string{"pick", "--unplayed"}, "--in", nil},
		{"queue pick in progress", []string{"pick", "--in-progress"}, "--un", nil},
		{"queue filter as search", []string{"pick", "--search", "--unplayed"}, "--in", []string{"--in-progress"}},
		{"pick offers local", []string{"pick"}, "--lo", []string{"--local"}},
		{"pick requires local first", []string{"pick"}, "--from", nil},
		{"pick skips active local", []string{"pick", "--local"}, "--lo", nil},
		{"pick can restart locally", []string{"pick", "--local"}, "--from", []string{"--from-start"}},
		{"pick disabled local", []string{"pick", "--local=false"}, "--from", nil},
		{"pick --local unplayed", []string{"pick", "--local", "--unplayed"}, "--in", nil},
		{"pick --local in progress", []string{"pick", "--local", "--in-progress"}, "--un", nil},
		{"pick --local recent", []string{"pick", "--local", "--in-progress"}, "--r", []string{"--recent"}},
		{"conflict local continue", []string{"continue", "--local"}, "--b", nil},
		{"conflict local URL", []string{"continue", "-local=true"}, "--u", nil},
		{"conflict local web base", []string{"continue", "--local", "--dry-run"}, "--w", nil},
		{"conflict browser continue", []string{"continue", "--browser", "chrome"}, "--l", nil},
		{"conflict local assignment", []string{"continue", "--local"}, "--browser=c", nil},
		{"conflict repeated local", []string{"continue", "--local", "--local=false"}, "--b", []string{"--browser", "--browser-app"}},
		{"conflict repeated json", []string{"queue", "--json", "-json=0"}, "--p", []string{"--plain"}},
		{"conflict app named false", []string{"continue", "--browser-app=false"}, "--l", nil},
		{"conflict disabled local", []string{"continue", "--local=false"}, "--b", []string{"--browser", "--browser-app"}},
		{"conflict queue shortcut", []string{"queue", "--json"}, "--p", nil},
		{"conflict queue plain", []string{"queue", "--plain"}, "--r", nil},
		{"conflict queue value", []string{"queue", "--search", "--json"}, "--p", []string{"--plain"}},
		{"conflict disabled json", []string{"queue", "--json=false"}, "--p", []string{"--plain"}},
		{"browser shortcut", []string{"play", "3", "--browser"}, "c", []string{"chrome"}},
		{"local shortcut", []string{"play", "--local", "3"}, "--f", []string{"--from-start"}},
		{"local rejects browser", []string{"play", "--local"}, "--b", nil},
		{"local only first", []string{"play", "3"}, "--l", nil},
		{"local as value", []string{"play", "--search", "--local"}, "--b", []string{"--browser", "--browser-app"}},
		{"browser prefix", []string{"web", "login", "--browser"}, "c", []string{"chrome"}},
		{"removed auth sync", []string{"auth"}, "sy", nil},
		{"removed auth tabs", []string{"auth"}, "ta", nil},
		{"removed auth clear", []string{"auth"}, "cl", nil},
		{"import safari", []string{"auth", "import-browser", "--browser", "safari"}, "--prof", nil},
		{"import safari inline", []string{"auth", "import-browser", "-browser=Safari"}, "--prof", nil},
		{"import safari overridden", []string{"auth", "import-browser", "--browser=safari", "--browser", "chrome"}, "--prof", []string{"--profile"}},
		{"import profile", []string{"auth", "import-browser", "--profile", "Profile 1", "--browser"}, "", []string{"chrome", "dia"}},
		{"import profile inline", []string{"auth", "import-browser", "--profile=Default"}, "--browser=s", nil},
		{"import profile cleared", []string{"auth", "import-browser", "--profile=Default", "--profile=", "--browser"}, "sa", []string{"safari"}},
		{"import profile looks like browser", []string{"auth", "import-browser", "--profile", "--browser=safari"}, "--prof", []string{"--profile"}},
		{"import sources", []string{"auth", "import-browser", "--browser"}, "", []string{"chrome", "dia", "safari"}},
		{"inline browser", []string{"web", "login"}, "--browser=c", []string{"--browser=chrome"}},
		{"inline browser with single dash", []string{"web", "login"}, "-browser=c", []string{"-browser=chrome"}},
		{"quoted inline browser", []string{"web", "login"}, `--browser="c"`, []string{"--browser=chrome"}},
		{"open quote in inline browser", []string{"web", "login"}, `--browser="c`, []string{"--browser=chrome"}},
		{"whole assignment quoted", []string{"web", "login"}, `"--browser=c"`, []string{"--browser=chrome"}},
		{"quoted browser prefix", []string{"web", "login", "--browser"}, "'c'", []string{"chrome"}},
		{"config browser", []string{"config", "set", "browser"}, "sa", []string{"safari"}},
		{"url value", []string{"web", "login", "--url", "https://play.pocketcasts.com", "--browser"}, "c", []string{"chrome"}},
		{"quoted option value", []string{"web", "login", "--browser-app", "Google Chrome"}, "--u", []string{"--url"}},
		{"empty option value", []string{"web", "login", "--browser-app", ""}, "--u", []string{"--url"}},
		{"unknown path", []string{"queue", "unknown"}, "", nil},
		{"doctor browser codes", []string{"doctor", "explain"}, "doctor.browser.", []string{"doctor.browser.app_missing", "doctor.browser.dia_javascript_disabled", "doctor.browser.dia_not_running", "doctor.browser.dia_unknown", "doctor.browser.invalid_config"}},
		{"doctor config code", []string{"doctor", "explain"}, "doctor.config.", []string{"doctor.config.unreadable"}},
		{"doctor local code", []string{"doctor", "explain"}, "doctor.local_", []string{"doctor.local_player.missing"}},
		{"doctor automation code", []string{"doctor", "explain"}, "doctor.macos.", []string{"doctor.macos.automation.missing"}},
		{"doctor picker code", []string{"doctor", "explain"}, "doctor.picker.", []string{"doctor.picker.fzf_missing"}},
		{"doctor code after separator", []string{"doctor", "explain", "--"}, "doctor.config.", []string{"doctor.config.unreadable"}},
		{"doctor flags suppressed after separator", []string{"doctor", "explain", "--", "doctor.config.unreadable"}, "--", nil},
		{"doctor flags after code", []string{"doctor", "explain", "doctor.auth.invalid"}, "--", []string{"--json", "--plain", "--list"}},
		{"queue play flags after selector", []string{"play", "1"}, "--d", []string{"--dry-run"}},
		{"queue remove flags after selectors", []string{"queue", "rm", "uuid-one", "uuid-two"}, "--d", []string{"--dry-run"}},
		{"browser after selector", []string{"play", "1", "--browser"}, "c", []string{"chrome"}},
		{"local play flags after selector", []string{"local", "play", "1"}, "--f", []string{"--from-start"}},
		{"second column", []string{"queue", "--columns"}, "title,uu", []string{"title,uuid"}},
		{"several columns", []string{"queue", "--columns"}, "position,title,pr", []string{"position,title,progress"}},
		{"selected column", []string{"queue", "--columns"}, "title,ti", nil},
		{"duplicate prefix", []string{"queue", "--columns"}, "title,title,uu", nil},
		{"empty column", []string{"queue", "--columns"}, "title,,uu", nil},
		{"queue columns", []string{"queue", "--columns"}, "uu", []string{"uuid"}},
		{"columns allow json lines", []string{"queue", "--columns", "title"}, "--j", []string{"--jsonl"}},
		{"json lines includes columns", []string{"queue", "shows", "--jsonl"}, "--col", []string{"--columns"}},
		{"stop after unexpected positional", []string{"queue", "add", "extra"}, "--r", nil},
		{"stop after separator following selector", []string{"queue", "rm", "uuid-one", "--"}, "--d", nil},
		{"separator used as option value", []string{"web", "login", "--browser-app", "--"}, "--u", []string{"--url"}},
		{"inline option spelling in a free-form value", []string{"web", "login", "--url"}, "--browser=c", nil},
		{"flag name containing spaces", []string{"web", "login", "--browser --browser-app"}, "--u", nil},
		{"stop after separator", []string{"web", "status", "--"}, "", nil},
		{"no subcommands after flags", []string{"setup", "--json"}, "r", nil},
		{"single dash accepted", []string{"web", "login", "-browser"}, "c", []string{"chrome"}},
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			query := cli.completionQueries(t, shell)
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					want := tc.want
					// Bash's COMP_WORDS can retain the full assignment even though
					// readline replaces only the suffix after its '=' word break.
					if shell == "bash" && strings.HasPrefix(tc.cur, "-") && strings.Contains(tc.cur, "=") {
						want = nil
						for _, value := range tc.want {
							_, suffix, _ := strings.Cut(value, "=")
							want = append(want, suffix)
						}
					}
					assertCandidates(t, query(t, tc.cur, tc.prior), want)
				})
			}
		})
	}
}

func TestCompletionScriptsDeterministic(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	for _, shell := range []string{"bash", "zsh", "fish"} {
		first, ok := cli.completionScript(shell)
		if !ok || first == "" {
			t.Fatalf("missing %s completion", shell)
		}
		for range 5 {
			if got, ok := cli.completionScript(shell); !ok || got != first {
				t.Fatalf("%s completion generation is not deterministic", shell)
			}
		}
	}
}

func TestCompletionQuotesLiteralWords(t *testing.T) {
	words := []string{"Profile 1", "a'b", "$(false); * \" \\"}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			executable, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s unavailable", shell)
			}
			quote := completionQuote
			if shell == "fish" {
				quote = completionFishQuote
			}
			output, err := exec.Command(executable, "-c", "printf '%s\\n' "+completionWords(words, quote)).CombinedOutput()
			if err != nil {
				t.Fatalf("%s quoting: %v: %s", shell, err, output)
			}
			if string(output) != strings.Join(words, "\n")+"\n" {
				t.Fatalf("%s quoted words: %q", shell, output)
			}
		})
	}
}

func TestCompletionBashAssignmentWithoutWordBreak(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	executable, script := cli.completionShell(t, "bash")
	output, err := exec.Command(executable, "--noprofile", "--norc", "-c", `source "$1"; COMP_LINE="pocketcastsctl web login --browser=c"; LC_ALL=C; COMP_POINT=${#COMP_LINE}; COMP_WORDBREAKS=${COMP_WORDBREAKS//=/}; COMP_WORDS=(pocketcastsctl web login --browser=c); COMP_CWORD=3; _pocketcastsctl_completions; printf '%s\n' "${COMPREPLY[@]}"`, "_", script).CombinedOutput()
	if err != nil {
		t.Fatalf("bash assignment completion: %v: %s", err, output)
	}
	if string(output) != "--browser=chrome\n" {
		t.Fatalf("completion without '=' word break: %q", output)
	}
}

func TestCompletionBashWordBreakBoundaries(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	executable, script := cli.completionShell(t, "bash")
	cases := []struct {
		name, line  string
		words, want []string
	}{
		{"split assignment", "pocketcastsctl web login --browser=c", []string{"web", "login", "--browser", "=", "c"}, []string{"chrome"}},
		{"empty assignment", "pocketcastsctl web login --browser=", []string{"web", "login", "--browser", "="}, []string{"safari", "chrome", "dia", "arc", "brave", "edge"}},
		{"empty assignment fragment", "pocketcastsctl web login --browser=", []string{"web", "login", "--browser", "=", ""}, []string{"safari", "chrome", "dia", "arc", "brave", "edge"}},
		{"custom comma break", "pocketcastsctl queue --columns=title,uu", []string{"queue", "--columns", "=", "title", ",", "uu"}, []string{"uuid"}},
		{"completed assignment", "pocketcastsctl web login --browser=chrome --u", []string{"web", "login", "--browser", "=", "chrome", "--u"}, []string{"--url"}},
		{"url", "pocketcastsctl web login --url https://x --browser c", []string{"web", "login", "--url", "https", ":", "//x", "--browser", "c"}, []string{"chrome"}},
		{"UTF-8 URL", "pocketcastsctl web login --url https://x/élan --browser c", []string{"web", "login", "--url", "https", ":", "//x/élan", "--browser", "c"}, []string{"chrome"}},
		{"inline url", "pocketcastsctl web login --url=https://x --browser c", []string{"web", "login", "--url", "=", "https", ":", "//x", "--browser", "c"}, []string{"chrome"}},
		{"spaced equals stays value", "pocketcastsctl web login --browser = c", []string{"web", "login", "--browser", "=", "c"}, nil},
		{"preceding command", "echo pocketcastsctl; pocketcastsctl web login --url https://x --browser c", []string{"web", "login", "--url", "https", ":", "//x", "--browser", "c"}, []string{"chrome"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"--noprofile", "--norc", "-c", `source "$1"; COMP_LINE="$2"; COMP_WORDBREAKS="$COMP_WORDBREAKS,"; if (( BASH_VERSINFO[0] < 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] <= 2) )); then LC_ALL=C; fi; COMP_POINT=${#COMP_LINE}; shift 2; COMP_WORDS=(pocketcastsctl "$@"); COMP_CWORD=$((${#COMP_WORDS[@]}-1)); _pocketcastsctl_completions; printf '%s\n' "${COMPREPLY[@]}"`, "_", script, tc.line}
			output, err := exec.Command(executable, append(args, tc.words...)...).CombinedOutput()
			if err != nil {
				t.Fatalf("bash completion: %v: %s", err, output)
			}
			var got []string
			for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
				if line != "" {
					got = append(got, line)
				}
			}
			sort.Strings(got)
			assertCandidates(t, got, tc.want)
		})
	}
}

func TestCompletionBashWithNounset(t *testing.T) {
	cli := newInvocation("pocketcastsctl")

	executable, script := cli.completionShell(t, "bash")
	output, err := exec.Command(executable, "--noprofile", "--norc", "-uc", `source "$1"; COMP_LINE="pocketcastsctl queue rm one --d"; COMP_POINT=${#COMP_LINE}; COMP_WORDS=(pocketcastsctl queue rm one --d); COMP_CWORD=4; _pocketcastsctl_completions; [[ $- == *u* ]] || exit 1; printf '%s\n' "${COMPREPLY[@]}"`, "_", script).CombinedOutput()
	if err != nil || string(output) != "--dry-run\n" {
		t.Fatalf("Bash completion with nounset: %v: %s", err, output)
	}
}

func TestZshColumnDescriptions(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	zsh, script := cli.completionShell(t, "zsh")
	cmd := exec.Command(zsh, "-f", "-c", `
compadd() { print -rl -- "${(@P)2}"; }
words=(pocketcastsctl queue --columns title,uu)
CURRENT=4
source "$1"`, "_", script)
	got, err := cmd.CombinedOutput()
	if err != nil || !strings.HasPrefix(string(got), "title,uuid  --  Full episode UUID") {
		t.Fatalf("Zsh column description: %v %q", err, got)
	}
}

func TestLayoutKeyDescriptions(t *testing.T) {
	notes := layoutKeyNotes()
	tables := helpDescriptionTables()
	for _, term := range layoutTerms() {
		key, ok := strings.CutPrefix(term, "key.")
		if !ok {
			continue
		}
		for _, mode := range []string{"--layout", "--json-layout"} {
			if !slices.ContainsFunc(tables, func(table helpDescriptionTable) bool {
				return slices.Contains(table.paths, "help "+mode) && table.notes[term] != "" && table.notes[term] == notes[key]
			}) {
				t.Errorf("missing %s %s description", mode, term)
			}
		}
	}
}

func TestHelpSelectorDescriptions(t *testing.T) {
	tables := helpDescriptionTables()
	walkCompletion(completionTreeFor(nil), "", func(node completionCommand, path string) {
		for _, table := range tables {
			if !slices.Contains(table.paths, path) {
				continue
			}
			for word, note := range table.notes {
				if note == "" || strings.ContainsAny(note, "\n\t") || !slices.Contains(node.values, word) {
					t.Errorf("%s: invalid note for %s", path, word)
				}
			}
			for _, word := range node.values {
				prefix, _, _ := strings.Cut(word, ".")
				switch prefix {
				case "value", "type", "sample", "jq", "plan", "column", "guard":
					if strings.Contains(word, ".") && table.notes[word] == "" {
						t.Errorf("%s: missing %s", path, word)
					}
				}
				if strings.HasSuffix(path, "fields") && strings.HasPrefix(word, "--") && table.notes[word] == "" {
					t.Errorf("%s missing %s", path, word)
				}
			}
		}
	})
}

func TestZshHelpSelectorDescriptions(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	zsh, script := cli.completionShell(t, "zsh")
	for _, tc := range []struct{ mode, word, note string }{
		{"--fields", "key.token_seconds_remaining", "In auth status."},
		{"--json-examples", "column.position", "Original one-based"},
		{"--json-flags", "cmd.queue.rm", "Choose an episode"},
		{"--layout", "guard.all", "Check selected"},
		{"--fields", "value.empty", "A confirmed empty queue"},
		{"--json-fields", "sample.none", "Examples that emit no row"},
		{"--plain", "plan.queue", "Review Up Next"},
		{"--json-layout", "key.id", "Doctor check ID"},
	} {
		cmd := exec.Command(zsh, "-f", "-c", `
compadd() { print -rl -- "${(@P)2}"; }
words=(pocketcastsctl help "$2" "$3")
CURRENT=4
source "$1"`, "_", script, tc.mode, tc.word)
		got, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(got), tc.word+"  --  "+tc.note) {
			t.Errorf("%s: %v %q", tc.word, err, got)
		}
	}
}
