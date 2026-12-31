//go:build darwin || linux

package main

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/creack/pty"

	"pocketcastsctl/internal/config"
)

func (cli *invocation) terminalList(t *testing.T, width uint16, flags ...string) string {
	t.Helper()
	code, out := cli.terminalCommand(t, width, "", append([]string{"queue"}, flags...)...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	return out
}

func (cli *invocation) terminalCommand(t *testing.T, width uint16, input string, args ...string) (int, string) {
	t.Helper()
	return cli.terminalSession(t, width, input, nil, args...)
}

type terminalReply struct{ after, input string }

func (cli invocation) terminalSession(t *testing.T, width uint16, input string, replies []terminalReply, args ...string) (int, string) {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if err := pty.Setsize(slave, &pty.Winsize{Cols: width, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	// Drain concurrently so a listing larger than the PTY buffer cannot
	// block the command before it writes the end marker.
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		reader := bufio.NewReader(master)
		var output strings.Builder

		for {
			b, err := reader.ReadByte()
			if err != nil {
				done <- result{output.String(), err}
				return
			}
			output.WriteByte(b)
			if b == '\x04' {
				done <- result{output.String(), nil}
				return
			}
			if len(replies) > 0 && strings.HasSuffix(output.String(), replies[0].after) {
				if _, err := master.WriteString(replies[0].input); err != nil {
					done <- result{output.String(), err}
					return
				}
				replies = replies[1:]
			}
		}
	}()
	cli.stdin, cli.stdout, cli.stderr = slave, slave, slave
	if _, err := master.WriteString(input); err != nil {
		t.Fatal(err)
	}
	// A prompt change must fail this fixture instead of stalling the suite.
	timeout := time.AfterFunc(12*time.Second, func() { master.WriteString("\n") })
	defer timeout.Stop()
	code := cli.run(args)
	timedOut := !timeout.Stop()
	// Keep the slave open until all bytes have reached the master on macOS.
	if _, err := slave.WriteString("\x04"); err != nil {
		t.Fatal(err)
	}
	read := <-done
	if timedOut {
		t.Fatalf("terminal fixture timed out, output tail: %q", read.out[max(0, len(read.out)-240):])
	}
	if read.err != nil {
		t.Fatal(read.err)
	}
	out := strings.TrimSuffix(read.out, "\x04")
	return code, strings.ReplaceAll(string(out), "\r\n", "\n")
}

func queueFixture(t *testing.T, raw string, batch http.HandlerFunc) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("POCKETCASTS_UP_NEXT_CACHE", "")
	t.Setenv(config.EnvAccessToken, "fixture-token")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /up_next/list", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, raw) })
	mux.HandleFunc("POST /user/episodes", batch)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv(config.EnvAPIBaseURL, srv.URL)
	writeSmokeConfig(t, srv.URL)
}

const firstID = "11111111-1111-4111-8111-111111111111"

func TestQueueTerminalLayout(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	queueFixture(t, `{"episodes":[{"uuid":"`+firstID+`","title":"LEGO","published":"2001-12-20T10:00:00Z"}]}`, func(http.ResponseWriter, *http.Request) { t.Error("missing podcast UUID should skip batch") })
	for _, width := range []uint16{40, 89, 90, 120} {
		if got := cli.terminalList(t, width); got != "Up Next · 1 episode\n\n 1. LEGO\n    Unknown podcast · Dec 20, 2001\n" {
			t.Errorf("%d columns: %q", width, got)
		}
	}
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	if got := cli.terminalList(t, 80); got != "Up Next · 1 episode\n\n\x1b[1m 1. LEGO\x1b[0m\n    \x1b[2mUnknown podcast · Dec 20, 2001\x1b[0m\n" {
		t.Errorf("styled: %q", got)
	}
	t.Setenv("NO_COLOR", "1")
	if got := cli.terminalList(t, 80); strings.Contains(got, "\x1b") {
		t.Errorf("NO_COLOR: %q", got)
	}
}

const (
	showA    = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	showB    = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	secondID = "22222222-2222-4222-8222-222222222222"
	legoRow  = `{"uuid":"` + firstID + `","title":"LEGO","podcast":"` + showA + `"}`
	otherRow = `{"uuid":"` + secondID + `","title":"Other","podcast":"` + showB + `"}`
	// EpisodesResponse with uuid (1), podcast_uuid (11), podcast_title (12).
	acquired = "\x12\x56\x0a\x24" + firstID + "\x5a\x24" + showA + "\x62\x08Acquired"
)

func TestQueueTerminalBatch(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	var calls atomic.Int32
	queueFixture(t, `{"episodes":[`+legoRow+","+otherRow+","+legoRow+"]}", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		want := "\x0a\x24" + showA + "\x0a\x24" + showB + "\x12\x24" + firstID + "\x12\x24" + secondID
		if string(body) != want || r.Header.Get("Authorization") != "Bearer fixture-token" || r.Header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("unexpected batch %q", body)
		}
		io.WriteString(w, "\x08\x02\x12\x52\x0a\x24"+secondID+"\x5a\x24"+showB+"\x62\x04News"+acquired)
	})
	got := cli.terminalList(t, 60)
	if calls.Load() != 1 || got != "Up Next · 3 episodes\n\n 1. LEGO\n    Acquired\n\n 2. Other\n    News\n\n 3. LEGO\n    Acquired\n" {
		t.Fatalf("calls=%d got %q", calls.Load(), got)
	}
}

func TestQueueTerminalScripts(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	raw := `{"episodes":[` + legoRow + "]}"
	queueFixture(t, raw, func(http.ResponseWriter, *http.Request) { t.Error("unexpected enrichment") })
	for flag, want := range map[string]string{"--plain": "1\tLEGO\t11111111\t\n", "--json": `[
  {
    "podcast": "` + showA + `",
    "published": "",
    "title": "LEGO",
    "url": "",
    "uuid": "` + firstID + `"
  }
]
`} {
		if got := cli.terminalList(t, 60, flag); got != want {
			t.Errorf("%s: %q", flag, got)
		}
	}
	if code, out, err := cli.runForTest(t, []string{"queue"}, ""); code != 0 || out != " 1. LEGO  (11111111)\n" || err != "" {
		t.Errorf("%d %q %q", code, out, err)
	}
}

func TestQueueTerminalCache(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	var calls atomic.Int32
	queueFixture(t, `{"episodes":[`+otherRow+","+legoRow+"]}", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch calls.Add(1) {
		case 1:
			if strings.Contains(string(body), showB) {
				t.Error("included filtered row")
			}
			io.WriteString(w, acquired)
		case 2:
			if strings.Contains(string(body), showA) || !strings.Contains(string(body), showB) {
				t.Error("batch should only request uncached show B")
			}
			w.WriteHeader(503)
		default:
			w.WriteHeader(401)
		}
	})
	for _, width := range []uint16{60, 100} {
		got := cli.terminalList(t, width, "--search", "lego", "--limit", "1")
		if !strings.HasPrefix(got, "Up Next · 1 of 2 episodes\n\n 2. ") || !strings.Contains(got, "Acquired") || calls.Load() != 1 {
			t.Errorf("calls=%d got %q", calls.Load(), got)
		}
	}
	if got := cli.terminalList(t, 60); !strings.Contains(got, "Acquired") || !strings.Contains(got, "Unknown podcast") || calls.Load() != 2 {
		t.Errorf("partial cache: %q, calls=%d", got, calls.Load())
	}
	t.Setenv(config.EnvAccessToken, "another-account")
	if got := cli.terminalList(t, 60); strings.Contains(got, "Acquired") || calls.Load() != 3 {
		t.Errorf("other account: %q, calls=%d", got, calls.Load())
	}
}

func TestQueueTerminalLongTitles(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	raw := `{"episodes":[{"uuid":"` + firstID + `","title":"` + strings.Repeat("🎧", 45) + `","published":"2001-12-20"},{"uuid":"` + secondID + `","title":"Other"}]}`
	queueFixture(t, raw, func(http.ResponseWriter, *http.Request) { t.Error("unexpected enrichment") })
	got := cli.terminalList(t, 90)
	if want := "Up Next · 2 episodes\n\n 1. " + strings.Repeat("🎧", 42) + "…\n    Unknown podcast · Dec 20, 2001\n\n 2. Other\n    Unknown podcast\n"; got != want {
		t.Errorf("wide: %q", got)
	}
	if got := cli.terminalList(t, 40, "--limit", "1"); got != "Up Next · 1 of 2 episodes\n\n 1. "+strings.Repeat("🎧", 17)+"…\n    Unknown podcast · Dec 20, 2001\n" {
		t.Errorf("narrow: %q", got)
	}
}

func TestQueueTerminalRejectsBadMetadata(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	for label, body := range map[string]string{
		"invalid tag in group":  acquired + "\x1b\x80\x80\x80\x80\x10\x00\x1c",
		"episode group":         "\x12\x58" + acquired[2:] + "\x1b\x1c",
		"invalid trailing tag":  acquired + "\x80\x80\x80\x80\x10\x00",
		"invalid nested tag":    "\x12\x5c" + acquired[2:] + "\x80\x80\x80\x80\x10\x00",
		"truncated":             acquired + "\x12\x7f",
		"unrelated":             strings.Replace(acquired, firstID, secondID, 1),
		"conflicting":           acquired + strings.Replace(acquired, "Acquired", "Another!", 1),
		"repeat after conflict": acquired + strings.Replace(acquired, "Acquired", "Another!", 1) + acquired,
	} {
		t.Run(label, func(t *testing.T) {
			queueFixture(t, `{"episodes":[`+legoRow+"]}", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
			if got := cli.terminalList(t, 60); !strings.Contains(got, "Unknown podcast") {
				t.Errorf("bad metadata: %q", got)
			}
		})
	}
}

func TestQueueTerminalAdaptiveShowWidth(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	const show = "The Knowledge Project Extended"
	raw := `{"episodes":[{"uuid":"` + firstID + `","podcast":"` + showA + `","title":"` + strings.Repeat("X", 60) + `","published":"2001-12-20"},` + otherRow + "]}"
	queueFixture(t, raw, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "\x12\x6c\x0a\x24"+firstID+"\x5a\x24"+showA+"\x62\x1e"+show)
	})
	for _, width := range []uint16{60, 100, 120} {
		got := cli.terminalList(t, width)
		if !strings.Contains(got, "\n    "+show+" · Dec 20, 2001\n\n 2. Other\n    Unknown podcast\n") {
			t.Errorf("%d columns: %q", width, got)
		}
	}
	if got := cli.terminalList(t, 30); !strings.Contains(got, "\n    The Knowle… · Dec 20, 2001\n") {
		t.Errorf("shortened show: %q", got)
	}
	if got := cli.terminalList(t, 16); !strings.Contains(got, "\n    The Knowled…\n") {
		t.Errorf("omit date: %q", got)
	}
	if got := cli.terminalList(t, 60, "--search", "Other"); got != "Up Next · 1 of 2 episodes\n\n 2. Other\n    Unknown podcast\n" {
		t.Errorf("filtered: %q", got)
	}
}

func TestQueueTerminalEquivalentUUIDs(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	const id = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	mixed := strings.ToUpper(id)
	raw := `{"episodes":[{"uuid":"\n ` + mixed + ` ","title":"Test","podcast":" ` + strings.ToUpper(showA) + ` "},{"uuid":"` + id + `","title":"Again","podcast":"` + showA + `"}]}`
	var calls atomic.Int32
	queueFixture(t, raw, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		if string(data) != "\x0a\x24"+showA+"\x12\x24"+id {
			t.Errorf("unnormalized pairs: %q", data)
		}
		io.WriteString(w, strings.NewReplacer(firstID, mixed, showA, strings.ToUpper(showA)).Replace(acquired))
	})
	for _, width := range []uint16{100, 60} {
		if got := cli.terminalList(t, width); got != "Up Next · 2 episodes\n\n 1. Test\n    Acquired\n\n 2. Again\n    Acquired\n" {
			t.Errorf("wrong show or row count at %d columns: %q", width, got)
		}
	}
	if code, out, err := cli.runForTest(t, []string{"web", "play", "--dry-run", "CCCCCCCC"}, ""); code != 0 || !strings.Contains(out, "Test (") {
		t.Errorf("displayed prefix selected wrong row: %d %q %q", code, out, err)
	}
	if calls.Load() != 1 {
		t.Errorf("got %d batches", calls.Load())
	}
	if got := cli.terminalList(t, 60, "--json"); !strings.Contains(got, `\n `+mixed+" ") || !strings.Contains(got, " "+strings.ToUpper(showA)+" ") {
		t.Errorf("changed scripted IDs: %q", got)
	}
}

func TestQueueTerminalBatchUnknownFields(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	// 128-byte title and 211-byte episode, plus an unknown varint in the
	// episode and an unknown length-delimited field in the envelope.
	title := "Large show " + strings.Repeat("x", 117)
	row := acquired[2:78] + "\x62\x80\x01" + title + "\xa0\x01\xac\x02"
	queueFixture(t, `{"episodes":[`+legoRow+"]}", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "\x1a\x03new\x12\xd3\x01"+row)
	})
	if got := cli.terminalList(t, 60); !strings.Contains(got, "Large show ") {
		t.Fatalf("missing show: %q", got)
	}
}

func TestQueueTerminalRetriesUnusableNames(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	// Each replacement has the same eight-byte wire length as "Acquired".
	for label, bad := range map[string]string{
		"controls":      "\x00\t\x00\n\r\x00\x01 ",
		"invisible":     "\u200b\u200b  ",
		"Hangul filler": "\u1160     ",
		"Braille blank": "\u2800     ",
	} {
		t.Run(label, func(t *testing.T) {
			var calls atomic.Int32
			queueFixture(t, `{"episodes":[`+legoRow+"]}", func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					io.WriteString(w, strings.Replace(acquired, "Acquired", bad, 1))
					return
				}
				io.WriteString(w, acquired)
			})
			if got := cli.terminalList(t, 60); !strings.Contains(got, "Unknown podcast") {
				t.Errorf("unusable name displayed: %q", got)
			}
			for range 2 {
				if got := cli.terminalList(t, 60); !strings.Contains(got, "Acquired") {
					t.Errorf("missing corrected name: %q", got)
				}
			}
			if calls.Load() != 2 {
				t.Errorf("got %d batches, want initial and retry", calls.Load())
			}
		})
	}
}

func TestQueueTerminalNormalizesBeforeComparingNames(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	queueFixture(t, `{"episodes":[`+legoRow+"]}", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Replace(acquired, "Acquired", "My\n\tShow", 1)+strings.Replace(acquired, "Acquired", "My  Show", 1))
	})
	if got := cli.terminalList(t, 60); got != "Up Next · 1 episode\n\n 1. LEGO\n    My Show\n" {
		t.Errorf("normalized title: %q", got)
	}
}

func TestQueueTerminalLargeListing(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	const count = 1024
	raw := `{"episodes":[` + strings.Repeat(legoRow+",", count-1) + legoRow + "]}"
	queueFixture(t, raw, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, acquired) })
	got := cli.terminalList(t, 100)
	if strings.Count(got, "\n") != 3*count+1 || !strings.Contains(got, "1024. LEGO\n      Acquired") {
		t.Fatalf("incomplete terminal listing (%d bytes)", len(got))
	}
}

func TestQueueTerminalFilteredReferences(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pocketcastsctl")

	selectionFixture(t)
	for _, tc := range []struct{ search, position, id string }{
		{"Engineering", " 2. ", "abcdefab-2222-2222-2222-222222222222"},
		{"1984", " 4. ", "00000001-4444-4444-4444-444444444444"},
	} {
		if out := cli.terminalList(t, 80, "--plain", "--search", tc.search); !strings.Contains(out, tc.id) {
			t.Errorf("missing disambiguated ID: %q", out)
		}
		for _, width := range []uint16{60, 100} {
			out := cli.terminalList(t, width, "--search", tc.search, "--limit", "1")
			if !strings.HasPrefix(out, "Up Next · 1 of 6 episodes\n\n"+tc.position) || strings.Contains(out, tc.id[:8]) {
				t.Errorf("%d columns: %q", width, out)
			}
		}
	}
}

func TestQueueRemoveRequiresCompleteConfirmation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/up_next/list" {
			if calls.Load() > 0 {
				io.WriteString(w, `{"episodes":[]}`)
			} else {
				io.WriteString(w, `{"episodes":[{"uuid":"`+firstID+`","title":"Example"}]}`)
			}
			return
		}
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/up_next/remove" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		io.WriteString(w, `{"removed":true}`)
	}))
	defer server.Close()
	writeSmokeConfig(t, server.URL)
	t.Setenv(config.EnvAPIBaseURL, server.URL)
	t.Setenv(config.EnvAccessToken, "fixture-token")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	cli := newInvocation("pocketcastsctl")
	for _, tc := range []struct {
		name, input string
		code        int
		posts       int32
	}{
		// In canonical mode the first Ctrl-D delivers the partial line and the second signals EOF.
		{"partial", "y\x04\x04", 1, 0},
		{"complete", "y\n", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls.Store(0)
			code, out := cli.terminalCommand(t, 80, tc.input, "queue", "rm", firstID)
			if got := calls.Load(); code != tc.code || got != tc.posts || (tc.code != 0 && !strings.Contains(out, "Canceled. No episodes removed.")) {
				t.Fatalf("exit %d, requests %d, want exit %d, requests %d: %q", code, got, tc.code, tc.posts, out)
			}
		})
	}

	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	for _, tc := range []struct {
		name   string
		stderr io.Writer
	}{
		{"closed prompt", writer},
		{"short prompt", &shortWriter{limit: 10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls.Store(0)
			master, slave, err := pty.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer slave.Close()
			defer master.Close()
			if _, err := master.WriteString("y\n"); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			cmd := cli
			cmd.stdin, cmd.stdout, cmd.stderr = slave, &out, tc.stderr
			code := cmd.run([]string{"queue", "rm", firstID})
			// A second line keeps this read from blocking if the command consumed "y".
			if _, err := master.WriteString("n\n"); err != nil {
				t.Fatal(err)
			}
			unread, err := bufio.NewReader(slave).ReadString('\n')
			if code != 1 || calls.Load() != 0 || out.Len() != 0 || unread != "y\n" || err != nil {
				t.Fatalf("exit %d, requests %d, stdout %q, unread %q, err %v", code, calls.Load(), out.String(), unread, err)
			}
			if short, ok := tc.stderr.(*shortWriter); ok {
				want := "1. Example\nqueue rm: failed to write confirmation prompt: short write. No removal request sent.\n"
				if got := short.buf.String(); got != want {
					t.Errorf("stderr %q, want %q", got, want)
				}
			}
		})
	}
}

type confirmationPrompt struct {
	output strings.Builder
	reply  func()
}

func (p *confirmationPrompt) Write(b []byte) (int, error) {
	n, err := p.output.Write(b)
	if strings.HasSuffix(p.output.String(), "[y/N]: ") {
		p.reply()
	}
	return n, err
}

func TestQueueRemoveAllowsTimeForHumanConfirmation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	cli := newInvocation("pocketcastsctl")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/up_next/list" {
			io.WriteString(w, `{"episodes":[{"title":"Test","uuid":"`+firstID+`"}]}`)
			return
		}
		if r.URL.Path != "/up_next/remove" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		io.WriteString(w, `{"removed":true}`)
	}))
	defer server.Close()
	t.Setenv(config.EnvAccessToken, "test-token")
	writeSmokeConfig(t, server.URL)
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	defer master.Close()
	expire := cli.expireQueueOperationsOnInput(t)
	prompt := &confirmationPrompt{reply: func() {
		expire()
		if _, err := master.WriteString("y\n"); err != nil {
			t.Fatal(err)
		}
	}}
	var output strings.Builder
	cli.stdin, cli.stdout, cli.stderr = slave, &output, prompt
	timeout := time.AfterFunc(12*time.Second, func() { master.WriteString("\n") })
	defer timeout.Stop()
	code := cli.run([]string{"queue", "rm", firstID})
	if code != 0 || !strings.Contains(output.String(), `"removed": true`) {
		t.Fatalf("confirmation after API timeout failed: exit=%d output=%q prompt=%q", code, output.String(), prompt.output.String())
	}
}

func TestInteractiveAddChecksResultOnce(t *testing.T) {
	for _, present := range []bool{true, false} {
		var writes, reads atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/up_next/play_next":
				writes.Add(1)
				io.WriteString(w, `{}`)
			case "/up_next/list":
				if writes.Load() != 1 {
					t.Error("unexpected pre-read")
				}
				reads.Add(1)
				if present {
					io.WriteString(w, continueOne)
				} else {
					io.WriteString(w, `{"episodes":[]}`)
				}
			default:
				t.Error(r.URL.Path)
			}
		}))
		defer server.Close()
		t.Setenv(config.EnvAPIBaseURL, server.URL)
		t.Setenv(config.EnvAccessToken, "fixture-token")
		writeSmokeConfig(t, server.URL)
		cli := newInvocation("pc")
		code, out := cli.terminalCommand(t, 80, "", "queue", "add", continueA)
		if (code == 0) != present || writes.Load() != 1 || reads.Load() != 1 || (present && !strings.Contains(out, "position 1")) || (!present && !strings.Contains(out, "before retrying")) {
			t.Fatalf("exit %d: %s", code, out)
		}
	}
}

func TestTerminalPlayerTargets(t *testing.T) {
	cli := newInvocation("pc")
	cli.continueFixture(t, continueOne)
	for _, tc := range []struct{ args, player, detail string }{
		{"web play 1 --dry-run", "Web Player", "Up Next position: 1"},
		{"play 1 --dry-run", "This Mac", "Resume at 1:35 (requires mpv)"},
		{"play 1 --dry-run --from-start", "This Mac", "From start"},
	} {
		code, out := cli.terminalCommand(t, 90, "", strings.Fields(tc.args)...)
		for _, want := range []string{"One", "Player: " + tc.player, tc.detail, continueA} {
			if code != 0 || !strings.Contains(out, want) || strings.Contains(out, "https:") {
				t.Fatalf("%s: %d %q", tc.args, code, out)
			}
		}
	}
	installFakeFZF(t, "#!/bin/sh\nexit 2\n")
	for _, tc := range []struct{ args, detail string }{{"play", "Resume at 1:35"}, {"play --from-start", "From start"}, {"web play", "Web Player"}} {
		code, out := cli.terminalCommand(t, 90, "\n", strings.Fields(tc.args)...)
		if code != 0 || strings.Contains(out, "canceled") || !strings.Contains(out, tc.detail) || !strings.Contains(out, "Enter to cancel") {
			t.Fatal(tc.args, code, out)
		}
	}
}

func TestWebTerminalControlLabel(t *testing.T) {
	for _, tc := range []struct{ action, label string }{{"pause", "Pause"}, {"resume", "Play"}} {
		t.Run(tc.action, func(t *testing.T) {
			cli := newInvocation("pc")
			cli.setupWebActionFakeOsa(t, `{"clicked":true,"clickedLabel":"`+tc.label+`"}`)
			code, out := cli.terminalCommand(t, 90, "", "web", tc.action)
			if code != 0 || strings.TrimSpace(out) != tc.action+" requested (web)" {
				t.Fatal(code, out)
			}
		})
	}
}

func TestShowNamesOnlyForHumanReports(t *testing.T) {
	var calls atomic.Int32
	queueFixture(t, `{"episodes":[`+legoRow+","+otherRow+","+legoRow+"]}", func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, acquired) })
	for _, flag := range []string{"--plain", "--json", "--jsonl", "--columns podcast"} {
		code, out, diag := runForTest(t, strings.Fields("queue shows "+flag), "")
		if code != 0 || !strings.Contains(out, showA) || calls.Load() != 0 {
			t.Fatalf("%s: %d %q %q", flag, code, out, diag)
		}
	}
	code, out, diag := runForTest(t, strings.Fields("queue shows"), "")
	if code != 0 || calls.Load() != 1 || !strings.Contains(out, "Acquired") || !strings.Contains(out, showB) || !strings.Contains(out, "2 missing audio") || strings.Contains(out, "LEGO") {
		t.Fatalf("%d %q %q", code, out, diag)
	}
}

func TestInteractiveRemovalReportsOnlyVerifiedEpisodes(t *testing.T) {
	const untouched = `{"uuid":"` + continueA + `","title":"Untouched"}`
	for _, tc := range []struct {
		name      string
		ids       []string
		remaining string
		code      int
		want      string
	}{
		{"picked", nil, `{"episodes":[` + otherRow + `,` + untouched + `]}`, 0, "“Design Notes” is no longer in Up Next."},
		{"single", []string{firstID}, `{"episodes":[` + otherRow + `,` + untouched + `]}`, 0, "“Design Notes” is no longer in Up Next."},
		{"batch", []string{firstID, secondID}, `{"episodes":[` + untouched + `]}`, 0, "2 episodes are no longer in Up Next."},
		{"incomplete", []string{firstID, secondID}, `{"episodes":[` + untouched + `,` + otherRow + `]}`, 1, "Check Up Next before retrying."},
		{"repeated", []string{firstID, secondID}, `{"episodes":[` + untouched + `,` + otherRow + `,` + otherRow + `]}`, 1, "unexpected number of matches for " + secondID + ": 2). Check Up Next before retrying."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads, writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/up_next/list":
					reads.Add(1)
					if len(tc.ids) == 0 && reads.Load() == 2 {
						io.WriteString(w, `{"episodes":[`+otherRow+`,{"uuid":"`+firstID+`","title":"Design Notes"},`+untouched+`]}`)
					} else if writes.Load() == 0 {
						io.WriteString(w, `{"episodes":[{"uuid":"`+firstID+`","title":"Design\nNotes"},`+otherRow+`,`+untouched+`]}`)
					} else {
						io.WriteString(w, tc.remaining)
					}
				case "/up_next/remove":
					if len(tc.ids) == 0 {
						body, _ := io.ReadAll(r.Body)
						if !strings.Contains(string(body), firstID) || strings.Contains(string(body), secondID) {
							t.Errorf("wrong removal %s", body)
						}
					}
					writes.Add(1)
					io.WriteString(w, `{"removed":true}`)
				default:
					t.Error(r.URL.Path)
				}
			}))
			defer server.Close()
			writeSmokeConfig(t, server.URL)
			t.Setenv(config.EnvAPIBaseURL, server.URL)
			t.Setenv(config.EnvAccessToken, "fixture-token")
			cli := newInvocation("pc")
			args := append([]string{"queue", "rm"}, tc.ids...)
			t.Setenv("PATH", t.TempDir())
			input, wantReads := "", int32(2)
			if len(tc.ids) == 0 {
				input = "1\n"
				wantReads++
			}
			code, out := cli.terminalSession(t, 90, input, []terminalReply{{"[y/N]: ", "y\n"}}, args...)
			if code != tc.code || reads.Load() != wantReads || writes.Load() != 1 || !strings.HasSuffix(out, tc.want+"\n") || (code != 0 && strings.Contains(out, "no longer in Up Next")) {
				t.Fatalf("exit %d, reads %d, writes %d, output %q", code, reads.Load(), writes.Load(), out)
			}
		})
	}
}

func TestRemovalPickerRechecksSelection(t *testing.T) {
	for _, tc := range []struct {
		name, input, second, want string
		args                      []string
		code, reads               int32
	}{
		{"preview", "1\n", continueOne, "No changes made.", []string{"--dry-run"}, 0, 2},
		{"gone", "1\n", `{"episodes":[]}`, "found 0. No episodes removed.", nil, 1, 2},
		{"cancel", "\n", "", "canceled", nil, 1, 1},
		{"force", "", "", "usage:", []string{"--force"}, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli := newInvocation("pc")
			reads := cli.continueFixture(t, continueOne, tc.second)
			code, out := cli.terminalCommand(t, 90, tc.input, append([]string{"queue", "rm"}, tc.args...)...)
			if int32(code) != tc.code || reads.Load() != tc.reads || !strings.Contains(out, tc.want) {
				t.Fatalf("exit %d, reads %d: %s", code, reads.Load(), out)
			}
		})
	}
}

func TestFilteredPlayRetryAndCancelInTerminal(t *testing.T) {
	for _, cmd := range []string{"play", "web play"} {
		cli := newInvocation("pc")
		calls := cli.continueFixture(t, `{"episodes":[{"uuid":"`+continueA+`","title":"Other"},{"uuid":"`+continueB+`","title":"Match"}]}`)
		installFakeFZF(t, "#!/bin/sh\nexit 2\n")
		code, out := cli.terminalCommand(t, 90, "1\n\n", strings.Fields(cmd+" --search Match")...)
		if code != 0 || calls.Load() != 1 || !strings.Contains(out, "2. Match") || strings.Contains(out, "canceled") || strings.Count(out, "Enter to cancel") != 2 {
			t.Fatalf("%s: exit %d, calls %d, %q", cmd, code, calls.Load(), out)
		}
	}
}

func TestQueueTerminalSummary(t *testing.T) {
	t.Setenv("TERM", "dumb")
	cli := newInvocation("pc")
	selectionFixture(t)
	for _, tc := range []struct{ flags, want string }{
		{"", "Up Next · 6 episodes\n\n 1. Weather"},
		{"--search Design", "Up Next · 2 of 6 episodes\n\n 2. Design Engineering"},
		{"--search Design --limit 1 --offset 1", "Up Next · 1 of 6 episodes\n\n 3. Design"},
		{"--search missing", "Up Next · 0 of 6 episodes\n\nNo episodes matched"},
		{"--offset 99", "Up Next · 0 of 6 episodes\n\nNo episodes on this page"},
	} {
		if got := cli.terminalList(t, 80, strings.Fields(tc.flags)...); !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s: %q, want prefix %q", tc.flags, got, tc.want)
		}
	}
}

func TestQueueTerminalEmpty(t *testing.T) {
	cli := newInvocation("pc")
	queueFixture(t, `{"episodes":[]}`, func(http.ResponseWriter, *http.Request) { t.Error("unexpected enrichment") })
	if got := cli.terminalList(t, 80); got != "Up Next is empty.\n" {
		t.Errorf("empty queue: %q", got)
	}
	if got := cli.terminalList(t, 80, "--plain"); got != "" {
		t.Errorf("empty plain: %q", got)
	}
}
