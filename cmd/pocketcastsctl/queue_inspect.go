package main

import (
	"cmp"
	"math"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

type inspectionOptions struct {
	area, metric, show     string
	minCount, top, samples int
}

type inspectionReport struct {
	Total   int             `json:"total"`
	Matched int             `json:"matched"`
	Rows    []inspectionRow `json:"rows"`
}

type inspectionRow struct {
	Area        string   `json:"area"`
	Metric      string   `json:"metric"`
	Count       int      `json:"count"`
	Percent     *float64 `json:"percent"`
	First       *int     `json:"first"`
	Last        *int     `json:"last"`
	Positions   []int    `json:"positions"`
	Description string   `json:"description"`
}

type episodeVariants struct{ title, audio, show, date bool }

type queueObservation struct {
	*exportEntry
	prev, next                                             *queueObservation
	copies, showSize, previousCopy, previousShow           int
	show, title, audio, published, state, ext              string
	date                                                   time.Time
	dateOnly                                               bool
	url                                                    *url.URL
	variants                                               *episodeVariants
	multipleIDs, sharedAudio, sharedTitle, sharedShowTitle bool
	crossShowTitle                                         bool
}

func (o *queueObservation) web() bool {
	return o.url != nil && (o.url.Scheme == "http" || o.url.Scheme == "https")
}
func (o *queueObservation) hosted() bool { return o.web() && o.url.Hostname() != "" }
func (o *queueObservation) timed() bool  { return o.state == "dated" && !o.dateOnly }

func (o *queueObservation) dayOrderIs(order int) bool {
	if o.state != "dated" || o.prev == nil || o.prev.state != "dated" {
		return false
	}
	return order == o.date.Truncate(24*time.Hour).Compare(o.prev.date.Truncate(24*time.Hour))
}

type sharedKeys[K comparable] map[K]string

func (m sharedKeys[K]) record(key K, id string) {
	// Export validation requires nonempty IDs, so empty marks multiple owners.
	if owner, seen := m[key]; !seen {
		m[key] = id
	} else if owner != id {
		m[key] = ""
	}
}

func observeQueue(q queueExport) []queueObservation {
	type showTitle struct{ show, title string }
	shows, titles, addresses := sharedKeys[string]{}, sharedKeys[string]{}, sharedKeys[string]{}
	byShow := sharedKeys[showTitle]{}
	titleShows := sharedKeys[string]{}
	lastShow, lastCopy := map[string]int{}, map[string]int{}
	first := map[string]*queueObservation{}
	rows := make([]queueObservation, len(q.entries))
	for i := range q.entries {
		o := &rows[i]
		o.exportEntry = &q.entries[i]
		if i > 0 {
			o.prev = &rows[i-1]
			o.prev.next = o
		}
		id := o.key.id
		o.copies = q.copies[id]
		o.show = o.episode.PodcastKey()
		o.showSize = q.shows[o.show]
		o.previousCopy, lastCopy[id] = lastCopy[id], o.position
		if o.show != "" {
			o.previousShow, lastShow[o.show] = lastShow[o.show], o.position
			shows.record(o.show, id)
		}
		o.title = strings.ToLower(strings.Join(strings.Fields(o.episode.Title), " "))
		if o.title != "" {
			titles.record(o.title, id)
			if o.show != "" {
				byShow.record(showTitle{o.show, o.title}, id)
				titleShows.record(o.title, o.show)
			}
		}
		o.audio = strings.TrimSpace(o.episode.URL)
		if o.audio != "" {
			addresses.record(o.audio, id)
			if u, err := url.Parse(o.audio); err == nil {
				o.url = u
				o.ext = strings.ToLower(path.Ext(u.Path))
			}
		}
		o.published = strings.TrimSpace(o.episode.Published)
		o.date, o.state, o.dateOnly = publicationDate(o.published)
		if base := first[id]; base != nil {
			v := base.variants
			v.title = v.title || base.episode.Title != o.episode.Title
			v.audio = v.audio || base.episode.URL != o.episode.URL
			v.show = v.show || base.show != o.show
			v.date = v.date || base.episode.Published != o.episode.Published
			o.variants = v
		} else {
			o.variants = &episodeVariants{}
			first[id] = o
		}
	}
	for i := range rows {
		o := &rows[i]
		o.multipleIDs = shows[o.show] == ""
		o.sharedAudio = o.audio != "" && addresses[o.audio] == ""
		o.sharedTitle = o.title != "" && titles[o.title] == ""
		o.crossShowTitle = o.title != "" && o.show != "" && titleShows[o.title] == ""
		o.sharedShowTitle = o.title != "" && o.show != "" && byShow[showTitle{o.show, o.title}] == ""
	}
	return rows
}

func inspectQueue(q queueExport, opts inspectionOptions) inspectionReport {
	report := inspectionReport{Total: len(q.entries), Rows: []inspectionRow{}}
	var rules []inspectionRule
	for _, rule := range inspectionRules {
		if (opts.area == "" || rule.area == opts.area) && (opts.metric == "" || opts.metric == rule.name) {
			rules = append(rules, rule)
			report.Rows = append(report.Rows, inspectionRow{Area: rule.area, Metric: rule.name, Description: rule.description, Positions: []int{}})
		}
	}
	// Select counted positions only after computing full-export relationships.
	observations := observeQueue(q)
	for i := range observations {
		o := &observations[i]
		if opts.show != "" && o.show != opts.show {
			continue
		}
		report.Matched++
		for j, rule := range rules {
			if !rule.matches(o) {
				continue
			}
			r := &report.Rows[j]
			r.Count++
			if r.First == nil {
				r.First = new(o.position)
				r.Last = new(o.position)
			}
			*r.Last = o.position
			if len(r.Positions) < opts.samples {
				r.Positions = append(r.Positions, o.position)
			}
		}
	}
	report.Rows = slices.DeleteFunc(report.Rows, func(r inspectionRow) bool { return r.Count < opts.minCount })
	if report.Matched > 0 {
		for i := range report.Rows {
			r := &report.Rows[i]
			r.Percent = new(math.Round(1e8*float64(r.Count)/float64(report.Matched)) / 1e6)
		}
	}
	if opts.top > 0 {
		slices.SortStableFunc(report.Rows, func(a, b inspectionRow) int { return cmp.Compare(b.Count, a.Count) })
		report.Rows = report.Rows[:min(opts.top, len(report.Rows))]
	}
	return report
}
