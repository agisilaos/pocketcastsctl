package main

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pocketcastsctl/internal/app"
	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/config"
	"pocketcastsctl/internal/pocketcasts"
)

func TestHelpFieldTypes(t *testing.T) {
	reports := map[string]any{
		"help --json-layout":   []layoutEntry{},
		"help --json":          []helpEntry{},
		"help --json-flags":    []flagDescription{},
		"help --json-examples": []exampleDescription{},
		"help --json-fields":   []fieldDescription{},
		"auth login":           authSuccessReport{},
		"auth refresh":         authSuccessReport{},
		"auth import-browser":  authSuccessReport{},
		"auth logout":          logoutReport{},
		"config sources":       []sourceRow{},
		"config show --saved":  config.SavedConfig{},

		"doctor":                doctorReport{},
		"doctor explain":        doctorExplanation{},
		"doctor explain --list": []doctorListing{},
		"setup":                 setupReport{},
		"auth verify":           verificationReport{},
		"now":                   app.NowSnapshot{},
		"queue shows":           []showStats{},
		"queue stats":           queueStats{},
		"queue":                 []pocketcasts.UpNextEpisode{},
		"now --offline":         localStatusReport{},
		"web status":            browsercontrol.PlaybackSnapshot{},
		"auth status":           authStatusReport{},
	}
	for name, report := range reports {
		want := map[string]string{}
		collectJSONFields(t, reflect.TypeOf(report), "", want)
		got := map[string]string{}
		for _, section := range fieldGuide {
			for _, cmd := range section.commands {
				key := strings.TrimSpace(cmd + " " + section.modifier)
				supported := strings.Contains(usageText[cmd], "--json")
				if cmd == "help" {
					supported = slices.Contains(helpListModes, section.modifier) && section.modes() == section.modifier
				}
				if reports[key] == nil || !supported {
					t.Fatalf("unrecognized report %s", cmd)
				}
				if name != key {
					continue
				}
				for _, field := range section.fields {
					if got[field.path] != "" || field.note == "" {
						t.Errorf("%s: duplicate or empty note %s", name, field.path)
					}
					got[field.path] = field.kind
				}
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s field guide: got %v, want %v", name, got, want)
		}
	}
}

// Follow embedded structs and the slice paths used by this guide.
func collectJSONFields(t *testing.T, typ reflect.Type, prefix string, fields map[string]string) {
	if typ.Kind() == reflect.Slice {
		prefix = ".[]"
		typ = typ.Elem()
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		if !f.IsExported() && !(f.Anonymous && f.Type.Kind() == reflect.Struct) {
			continue
		}
		if f.Anonymous {
			collectJSONFields(t, f.Type, prefix, fields)
			continue
		}
		key, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		path := prefix + "." + key
		value := f.Type
		if value.Kind() == reflect.Pointer {
			value = value.Elem()
		}
		// The type exporters refine the guide's number, array and object kinds.
		switch value.Kind() {
		case reflect.Float64, reflect.Int, reflect.Int64:
			if (value.Kind() == reflect.Float64) != (key == "progress_percent") {
				t.Errorf("update Python numeric mapping for %s (%s)", path, value)
			}
		case reflect.Map:
			if value.Key().Kind() != reflect.String || value.Elem().Kind() != reflect.String {
				t.Errorf("update report map types for %s (%s)", path, value)
			}
		case reflect.Slice:
			if value.Elem().Kind() != reflect.Struct && value.Elem().Kind() != reflect.String {
				t.Errorf("update report array types for %s (%s)", path, value)
			}
		}
		kind := map[reflect.Kind]string{reflect.Int: "number", reflect.Int64: "number", reflect.Float64: "number", reflect.String: "string", reflect.Bool: "boolean", reflect.Slice: "array", reflect.Struct: "object", reflect.Map: "object"}[value.Kind()]
		if value == reflect.TypeFor[time.Time]() {
			kind = "string"
		} else if value.Kind() == reflect.Struct {
			collectJSONFields(t, value, path, fields)
		}
		if opts == "omitempty" {
			kind += "?"
		}
		if path == ".removed_uuids" || (f.Type.Kind() == reflect.Pointer && opts != "omitempty") {
			kind += "|null"
		}
		fields[path] = kind
		if value.Kind() == reflect.Slice && value.Elem().Kind() == reflect.Struct {
			nested := path + "[]"
			if opts == "omitempty" {
				nested += "?"
			}
			collectJSONFields(t, value.Elem(), nested, fields)
		}
	}
}

func TestLayoutJSONFilters(t *testing.T) {
	for _, row := range layoutMatches([]string{"--json"}) {
		path := strings.TrimSuffix(row.JQ, "[]?")
		known := false
		for _, section := range fieldGuide {
			if !slices.Contains(section.commands, row.Command) {
				continue
			}
			if row.Command == "help" && section.modifier != "--json" {
				continue
			}
			if row.Command == "doctor explain" && slices.Contains(row.Options, "--list") != (section.modifier == "--list") {
				continue
			}
			for _, f := range section.fields {
				if f.path == path {
					known = true
				}
			}
		}
		if !known && slices.Contains([]string{"auth login", "auth logout", "auth refresh", "auth import-browser"}, row.Command) {
			fields := map[string]string{}
			collectJSONFields(t, reflect.TypeFor[authErrorReport](), "", fields)
			_, known = fields[path]
		}
		if !known {
			t.Errorf("unknown JSON path %+v", row)
		}
	}
	for query, want := range map[string]string{
		"cmd.queue key.title":              ".[].title",
		"cmd.queue key.id":                 "",
		"cmd.now key.auth_present":         ".auth.authorization_present",
		"cmd.now .queue.in_progress_count": ".queue.in_progress_count",
		"cmd.doctor.explain key.hint":      ".fix",
		"cmd.setup key.step_n_hint":        ".steps[].hint",
		"--jsonl":                          "",
	} {
		got := layoutMatches(strings.Fields("--json " + query))
		if want == "" && len(got) == 0 {
			continue
		}
		if len(got) != 1 || got[0].JQ != want {
			t.Errorf("%s: %+v", query, got)
		}
	}
}

func queryFields(t *testing.T, terms ...string) []fieldDescription {
	t.Helper()
	code, out, diag := runForTest(t, append([]string{"help", "--json-fields"}, terms...), "")
	var rows []fieldDescription
	if code != 0 || diag != "" || json.Unmarshal([]byte(out), &rows) != nil {
		t.Fatalf("%v: %d %q %q", terms, code, out, diag)
	}
	return rows
}

func TestFieldRecipes(t *testing.T) {
	rows := queryFields(t, "jq.all")
	if len(rows) != len(fieldRecipes) || len(rows) == 0 {
		t.Fatal(len(rows))
	}
	seen := map[string]bool{}
	terms := fieldTerms()
	for _, row := range rows {
		r := row.Recipe
		if row.Sample != nil || r == nil || r.Task == "" || r.Filter == "" || seen[r.Filter] || strings.ContainsAny(r.Filter, "'\n") || !slices.Contains(terms, "jq."+r.Category) {
			t.Fatalf("%+v", r)
		}
		seen[r.Filter] = true
	}
	for _, tc := range []struct{ terms, path string }{
		{"JQ.count cmd.queue copies", ".[].uuid"},
		{"jq.select cmd.now type.number key.total", ".queue.total"},
		{"jq.all value.unverified cmd.auth.verify", ".status"},
		{"jq.check jq.summary", ""}, {"jq.unknown", ""}, {"type.number type.string", ""}, {"type.boolean cmd.queue", ""},
	} {
		rows := queryFields(t, strings.Fields(tc.terms)...)
		if tc.path == "" && len(rows) > 0 || tc.path != "" && (len(rows) != 1 || rows[0].Path != tc.path) {
			t.Errorf("%s: %+v", tc.terms, rows)
		}
	}
	code, out, diag := runForTest(t, []string{"help", "--fields", "jq.check", "cmd.now", "key.status", "confirm", "empty"}, "")
	if code != 0 || diag != "" || !strings.Contains(out, `jq '.queue.status == "empty"'`) {
		t.Fatalf("%d %q %q", code, out, diag)
	}
}

func TestFieldValueLookup(t *testing.T) {
	query := func(terms ...string) []fieldDescription { return queryFields(t, terms...) }
	for _, r := range query() {
		if r.Values != nil || r.Recipe != nil {
			t.Fatal(r)
		}
	}
	for _, r := range query("value.all") {
		if r.Type != "string" || len(r.Values) == 0 {
			t.Fatal(r)
		}
		for value, note := range r.Values {
			if value == "" || note == "" {
				t.Error(r)
			}
		}
	}
	for _, tc := range []struct {
		terms, path string
		count       int
	}{
		{"CMD.now key.status .queue.status value.ALL", ".queue.status", 4},
		{"cmd.web.status value.loading", ".state", 1},
		{"cmd.now --offline value.all", ".status", 3},
		{"cmd.now .auth.status value.configured", ".auth.status", 1},
		{"cmd.auth.verify value.unverified", ".status", 1},
		{"--json-layout value.number|null", ".[].value_type", 1},
		{"cmd.config.sources key.setting value.all", ".[].setting", 9},
		{"cmd.doctor key.id value.all", ".checks[].id", 9},
	} {
		rows := query(strings.Fields(tc.terms)...)
		if len(rows) != 1 || rows[0].Path != tc.path || len(rows[0].Values) != tc.count {
			t.Errorf("%s: %+v", tc.terms, rows)
		}
	}
	for _, term := range []string{"value.", "value.unknown_state", "cmd.now cmd.queue", "key.title key.id", "value.playing value.paused", "cmd.now --offline value.error"} {
		if rows := query(term); len(rows) != 0 {
			t.Errorf("%s: %+v", term, rows)
		}
	}
}

func TestFieldSamples(t *testing.T) {
	rows := queryFields(t, "sample.all")
	if len(rows) != len(fieldRecipes) || len(rows) != len(fieldSamples) {
		t.Fatal(len(rows))
	}
	terms := fieldTerms()
	for _, row := range rows {
		s := row.Sample
		if s == nil || row.Recipe == nil || s.Note == "" || !json.Valid([]byte(s.Input)) || strings.ContainsAny(s.Input, "'\n") || !slices.Contains(terms, "sample."+s.Kind) {
			t.Fatalf("%s: %+v", row.Path, s)
		}
		if s.Kind == "none" {
			if s.Output != "" {
				t.Fatal(s)
			}
		} else if !json.Valid([]byte(s.Output)) {
			t.Fatal(s)
		}
	}
	for _, tc := range []struct{ terms, path, want string }{
		{"sample.none cmd.now key.in_progress_count", ".queue.in_progress_count", ""},
		{"sample.null cmd.queue.stats denominator", ".shows", "null"},
		{"sample.number cmd.now jq.select key.total", ".queue.total", "0"},
		{"sample.object cmd.now key.authorization_present", ".auth.authorization_present", `{"authorization_present":true,"status":"configured"}`},
		{"sample.boolean cmd.now key.status rejected session", ".queue.status", "false"},
		{"sample.all sample.none", "", ""}, {"sample.unknown", "", ""}, {"sample.none jq.check", "", ""},
	} {
		rows := queryFields(t, strings.Fields(tc.terms)...)
		if tc.path == "" {
			if len(rows) != 0 {
				t.Errorf("%s: %+v", tc.terms, rows)
			}
		} else if len(rows) != 1 || rows[0].Path != tc.path || rows[0].Sample == nil || rows[0].Sample.Output != tc.want {
			t.Errorf("%s: %+v", tc.terms, rows)
		}
	}
	code, out, diag := runForTest(t, []string{"help", "--fields", "sample.none", "key.in_progress_count"}, "")
	if code != 0 || diag != "" || !strings.Contains(out, "(no output)") || !strings.Contains(out, `printf '%s\n'`) {
		t.Fatalf("%d %q %q", code, out, diag)
	}
}

func TestNowCredentialGuide(t *testing.T) {
	rows := queryFields(t, "cmd.now", ".auth.status", "value.all", "sample.boolean")
	if len(rows) != 1 || rows[0].Recipe == nil || rows[0].Sample == nil {
		t.Fatal(rows)
	}
	row := rows[0]
	if len(row.Values) != 3 || row.Values["configured"] == "" || row.Values["missing"] == "" || row.Values["unavailable"] == "" {
		t.Errorf("dashboard credential states: %v", row.Values)
	}
	if row.Sample.Output != "true" || !strings.Contains(row.Recipe.Task, "local") {
		t.Errorf("recipe %+v sample %+v", row.Recipe, row.Sample)
	}
	for _, args := range [][]string{{"--fields", "cmd.now", ".auth.status", "jq.check"}, {"--schema", "cmd.now"}} {
		code, out, diag := runForTest(t, append([]string{"help"}, args...), "")
		if code != 0 || diag != "" || !strings.Contains(out, "auth verify --json") || strings.Contains(out, "requested verification") {
			t.Errorf("%v: expected local status and explicit verification guidance, exit %d: %s", args, code, diag)
		}
	}
}

func TestNowCredentialRecipe(t *testing.T) {
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq unavailable")
	}
	rows := queryFields(t, "cmd.now", ".auth.status", "jq.check")
	if len(rows) != 1 || rows[0].Recipe == nil {
		t.Fatal(rows)
	}
	for _, tc := range []struct {
		status, output string
		exit           int
	}{
		{"configured", "true", 0},
		{"missing", "false", 1},
		{"unavailable", "false", 1},
	} {
		cmd := exec.Command(jq, "-e", rows[0].Recipe.Filter)
		cmd.Stdin = strings.NewReader(`{"auth":{"status":"` + tc.status + `"}}`)
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != tc.exit || strings.TrimSpace(string(out)) != tc.output {
			t.Errorf("%s: %s returned %q (%v)", tc.status, rows[0].Recipe.Filter, out, err)
		}
	}
}
