package main

import (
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
		"local status":          localStatusReport{},
		"web status":            browsercontrol.PlaybackSnapshot{},
		"auth status":           authStatusReport{},
	}
	for name, report := range reports {
		want := map[string]string{}
		collectJSONFields(reflect.TypeOf(report), "", want)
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
func collectJSONFields(typ reflect.Type, prefix string, fields map[string]string) {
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
			collectJSONFields(f.Type, prefix, fields)
			continue
		}
		key, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		path := prefix + "." + key
		value := f.Type
		if value.Kind() == reflect.Pointer {
			value = value.Elem()
		}
		kind := map[reflect.Kind]string{reflect.Int: "number", reflect.Int64: "number", reflect.Float64: "number", reflect.String: "string", reflect.Bool: "boolean", reflect.Slice: "array", reflect.Struct: "object", reflect.Map: "object"}[value.Kind()]
		if value == reflect.TypeFor[time.Time]() {
			kind = "string"
		} else if value.Kind() == reflect.Struct {
			collectJSONFields(value, path, fields)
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
			collectJSONFields(value.Elem(), nested, fields)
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
			collectJSONFields(reflect.TypeFor[authErrorReport](), "", fields)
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
