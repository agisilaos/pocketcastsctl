package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"pocketcastsctl/internal/config"
)

func TestLocalStatusShowsNativePlayer(t *testing.T) {
	cli := newInvocation("pocketcastsctl")
	cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"One","url":"https://example.invalid/a"}]}`)
	cli.startSilentPlayer(t)

	// Retain the helper's real process identity while simulating a native stream.
	path := config.StatePath()
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer os.WriteFile(path, original, 0600)
	var state map[string]json.RawMessage
	if err := json.Unmarshal(original, &state); err != nil {
		t.Fatal(err)
	}
	state["version"] = json.RawMessage("2")
	state["player"] = json.RawMessage(`"audioqueue"`)
	native, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, native, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ command, want string }{
		{"now --offline", "audioqueue"},
		{"now --offline --plain", "player\taudioqueue\n"},
		{"now --offline --json", `"player": "audioqueue"`},
	} {
		code, out, err := cli.runForTest(t, strings.Fields(tc.command), "")
		if code != 0 || !strings.Contains(out, tc.want) || !strings.Contains(out, "One") {
			t.Errorf("%s: %d %q %q", tc.command, code, out, err)
		}
	}
}
