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
	"pocketcastsctl/internal/har"
	"pocketcastsctl/internal/pocketcasts"
)

func TestHelpFieldTypes(t *testing.T) {
	reports := map[string]any{
		"help --json-values":   []valueDescription{},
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

		"doctor":                     doctorReport{},
		"doctor explain":             doctorExplanation{},
		"doctor explain --list":      []doctorListing{},
		"setup":                      setupReport{},
		"setup run":                  setupReport{},
		"setup auth":                 setupReport{},
		"setup check":                setupReport{},
		"setup verify":               setupReport{},
		"auth verify":                verificationReport{},
		"now":                        app.NowSnapshot{},
		"queue inspect":              inspectionReport{},
		"queue compare":              queueComparison{},
		"queue api shows":            []showStats{},
		"queue api periods":          []periodStats{},
		"queue api repeats":          []repeatStats{},
		"queue api stats":            queueStats{},
		"queue api ls":               []pocketcasts.UpNextEpisode{},
		"queue ls":                   []browsercontrol.QueueItem{},
		"queue api bump --dry-run":   reorderPreview{},
		"queue api move --dry-run":   reorderPreview{},
		"queue api dedupe --dry-run": reorderPreview{},
		"local status":               localStatusReport{},
		"web status":                 browsercontrol.PlaybackSnapshot{},
		"har summarize":              har.Summary{},
		"har statuses":               har.StatusReport{},
		"har compare":                har.Comparison{},
		"har stats":                  har.StatsReport{},
		"har timeline":               har.TimelineReport{},
		"har measures":               har.MeasureReport{},
		"har hosts":                  har.HostReport{},
		"har graphql":                har.GraphQLOpsSummary{},
		"auth status":                authStatusReport{},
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
