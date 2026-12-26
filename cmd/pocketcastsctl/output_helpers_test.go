package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintJSONSuccess(t *testing.T) {
	var buf bytes.Buffer
	if err := (commandHost{stdout: &buf}).printJSON(map[string]string{"status": "ok"}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "\"status\": \"ok\"") {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestPrintJSONError(t *testing.T) {
	err := (commandHost{}).printJSON(make(chan int))
	if err == nil {
		t.Fatalf("expected printJSON error for unsupported type")
	}
}

func TestPrintRawOrPrettyJSON(t *testing.T) {
	t.Run("raw", func(t *testing.T) {
		out := captureStdout(t, func(cli commandHost) {
			cli.printRawOrPrettyJSON([]byte(`{"ok":true}`), true)
		})
		if !strings.Contains(out, `{"ok":true}`) {
			t.Fatalf("unexpected raw output: %q", out)
		}
	})

	t.Run("empty body", func(t *testing.T) {
		out := captureStdout(t, func(cli commandHost) {
			cli.printRawOrPrettyJSON(nil, false)
		})
		if !strings.Contains(out, "ok") {
			t.Fatalf("unexpected empty-body output: %q", out)
		}
	})

	t.Run("pretty json", func(t *testing.T) {
		out := captureStdout(t, func(cli commandHost) {
			cli.printRawOrPrettyJSON([]byte(`{"status":"ok"}`), false)
		})
		if !strings.Contains(out, `"status": "ok"`) {
			t.Fatalf("unexpected pretty output: %q", out)
		}
	})
}

func captureStdout(t *testing.T, fn func(commandHost)) string {
	t.Helper()
	var out bytes.Buffer
	fn(commandHost{stdout: &out})
	return out.String()
}
