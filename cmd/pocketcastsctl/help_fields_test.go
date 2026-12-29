package main

import (
	"reflect"
	"strings"
	"testing"

	"pocketcastsctl/internal/browsercontrol"
	"pocketcastsctl/internal/har"
	"pocketcastsctl/internal/pocketcasts"
)

func TestHelpFieldTypes(t *testing.T) {
	reports := map[string]any{
		"queue api stats":  queueStats{},
		"queue api ls":     []pocketcasts.UpNextEpisode{},
		"queue ls":         []browsercontrol.QueueItem{},
		"queue api bump":   reorderPreview{},
		"queue api move":   reorderPreview{},
		"queue api dedupe": reorderPreview{},
		"local status":     localStatusReport{},
		"web status":       browsercontrol.PlaybackSnapshot{},
		"har summarize":    har.Summary{},
		"har graphql":      har.GraphQLOpsSummary{},
		"auth status":      authStatusReport{},
	}
	for name, report := range reports {
		want := map[string]string{}
		collectJSONFields(reflect.TypeOf(report), "", want)
		got := map[string]string{}
		for _, section := range fieldGuide {
			for _, cmd := range section.commands {
				if reports[cmd] == nil || !strings.Contains(usageText[cmd], "--json") {
					t.Fatalf("unrecognized report %s", cmd)
				}
				if name != cmd {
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
		kind := map[reflect.Kind]string{reflect.Int: "number", reflect.Int64: "number", reflect.Float64: "number", reflect.String: "string", reflect.Bool: "boolean", reflect.Slice: "array"}[value.Kind()]
		if opts == "omitempty" {
			kind += "?"
		}
		if path == ".removed_uuids" {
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
