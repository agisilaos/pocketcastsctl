package pocketcasts

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func nameRow(show, episode, title string) []byte {
	var row []byte
	for _, field := range []struct {
		number protowire.Number
		value  string
	}{{1, episode}, {11, show}, {12, title}} {
		row = protowire.AppendString(protowire.AppendTag(row, field.number, protowire.BytesType), field.value)
	}
	return protowire.AppendBytes([]byte{0x12}, row)
}

func TestPodcastNameSelection(t *testing.T) {
	pairs := map[episodePair]bool{{"show", "one"}: true, {"show", "two"}: true, {"other", "three"}: true}
	for _, tc := range []struct {
		name string
		rows []byte
		want string
	}{
		{"wrong pairing", nameRow("show", "three", "Wrong"), ""},
		{"malformed text", nameRow("show", "one", "Oops\xff"), ""},
		{"only marks", nameRow("show", "one", "\u0301\u0300"), ""},
		{"joined emoji and accents", nameRow("show", "one", " Café\r\n👩‍💻 e\u0301 "), "Café 👩‍💻 e\u0301"},
		{"blank cannot erase", append(nameRow("show", "one", "News"), nameRow("show", "two", " ")...), "News"},
		{"repeated conflict", append(append(nameRow("show", "one", "A"), nameRow("show", "two", "B")...), nameRow("show", "one", "A")...), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := decodePodcastNames(append(tc.rows, nameRow("other", "three", "Arts")...), pairs)
			want := map[string]string{"other": "Arts"}
			if tc.want != "" {
				want["show"] = tc.want
			}
			if !maps.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}

func TestInvalidPodcastBatchDiscardsEarlierRows(t *testing.T) {
	for label, tail := range map[string][]byte{
		"bad tag": {0}, "truncated envelope": {0x12, 2, 1}, "truncated title": {0x12, 2, 0x62, 1},
		"truncated unknown fixed32": {0x1d, 0}, "unsupported group": {0x1b, 0x1c},
	} {
		t.Run(label, func(t *testing.T) {
			data := append(nameRow("show", "one", "News"), tail...)
			if got := decodePodcastNames(data, map[episodePair]bool{{"show", "one"}: true}); got != nil {
				t.Fatalf("accepted partial batch: %v", got)
			}
		})
	}
}

type nameTokenSource struct {
	*rotatingTokenSource
	token string
	err   error
}

func (s nameTokenSource) ResolvedAccessToken(context.Context) (string, error) { return s.token, s.err }

func TestPodcastNameRequestReusesResolvedSession(t *testing.T) {
	const id = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const show = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	rows := []UpNextEpisode{{Podcast: show, UUID: id}}
	for _, tc := range []struct {
		name         string
		source       TokenSource
		status       int
		calls        int32
		contentRange string
	}{
		{"refreshable only", &rotatingTokenSource{}, 200, 0, ""},
		{"no resolved token", nameTokenSource{&rotatingTokenSource{}, "", nil}, 200, 0, ""},
		{"resolution failed", nameTokenSource{&rotatingTokenSource{}, "ignored", errors.New("unavailable")}, 200, 0, ""},
		{"rejected", nameTokenSource{&rotatingTokenSource{}, "resolved", nil}, 401, 1, ""},
		{"partial status", nil, 206, 1, ""},
		{"partial header", nil, 200, 1, "bytes 0-3/10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.source != nil && r.Header.Get("Authorization") != "Bearer resolved" {
					t.Error("wrong credential source")
				}
				if tc.contentRange != "" {
					w.Header().Set("Content-Range", tc.contentRange)
				}
				w.WriteHeader(tc.status)
				w.Write(nameRow(show, id, "News"))
			}))
			defer server.Close()
			client := New(Options{BaseURL: server.URL, TokenSource: tc.source})
			got := client.PodcastNames(t.Context(), rows)
			if len(got) != 0 || calls.Load() != tc.calls {
				t.Fatalf("names %v, requests %d", got, calls.Load())
			}
			if source, ok := tc.source.(nameTokenSource); ok && source.refreshes != 0 {
				t.Error("lookup refreshed credentials")
			}
		})
	}
}

func BenchmarkPodcastNameBatchWithUnrelatedRows(b *testing.B) {
	pairs := map[episodePair]bool{{"show", "one"}: true}
	data := nameRow("show", "one", "News")
	for range 100 {
		data = append(data, nameRow("other", "two", strings.Repeat("Unrequested title ", 10))...)
	}
	b.ReportAllocs()
	for b.Loop() {
		if decodePodcastNames(data, pairs)["show"] != "News" {
			b.Fatal("lost requested name")
		}
	}
}

func TestPodcastNamesRejectIncompleteBatch(t *testing.T) {
	const id = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const show = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	for _, tc := range []struct {
		name    string
		values  []string
		trailer bool
	}{
		{"empty", []string{""}, false}, {"repeated", []string{"", "bytes 0-3/10"}, false}, {"trailer", []string{"bytes 0-3/10"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.trailer {
					w.Header().Set("Trailer", "Content-Range")
					w.(http.Flusher).Flush()
				}
				for _, value := range tc.values {
					if tc.trailer {
						w.Header().Add(http.TrailerPrefix+"Content-Range", value)
					} else {
						w.Header().Add("Content-Range", value)
					}
				}
				w.Write(nameRow(show, id, "Partial"))
			}))
			defer server.Close()
			client := New(Options{BaseURL: server.URL})
			if got := client.PodcastNames(t.Context(), []UpNextEpisode{{Podcast: show, UUID: id}}); len(got) != 0 {
				t.Errorf("used names from incomplete response: %v", got)
			}
		})
	}
}
