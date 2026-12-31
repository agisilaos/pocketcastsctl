package browsercontrol

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type chromeResponse struct {
	value   string
	err     error
	handled bool
}

func runChrome(ctx context.Context, r browserRequest) (string, error, bool) {
	api := loadEvents()
	if api == nil {
		return "", nil, false
	}
	// AESendMessage blocks until its reply or timeout. Return promptly on
	// cancellation and check the context before every subsequent send.
	done := make(chan chromeResponse, 1)
	go func() { done <- api.chrome(ctx, r) }()
	select {
	case <-ctx.Done():
		return "", ctx.Err(), true
	case out := <-done:
		if err := ctx.Err(); err != nil {
			return "", err, true
		}
		return out.value, out.err, out.handled
	}
}

// Chrome's scripting.sdef exposes tabs as CrTb objects. Get their properties
// in one event, in window/tab order. Keep the stable tab ID with each URL.
const chromeProperties = `'obj '{want:type(prop),form:enum(prop),seld:type(pALL),from:'obj '{want:type(CrTb),form:enum(indx),seld:abso('all '),from:'obj '{want:type(cwin),form:enum(indx),seld:abso('all '),from:null()}}}`

type chromeTab struct {
	window, index, id int
	url               string
}

type chromeInventory struct {
	tabs    []chromeTab
	settled bool
}

type chromeTabMiss struct{ needle string }

func (m chromeTabMiss) Error() string {
	return "No tab found in Google Chrome with URL containing: " + m.needle
}

func (chromeTabMiss) TabMissing() bool { return true }

// Only a complete, non-loading inventory can confirm a previous read
// miss. Keep the tab IDs and order private to this operation.
type settledTabMiss struct {
	chromeTabMiss
	tabs []chromeTab
}

// Do not expose unrelated tab URLs in diagnostic formatting.
func (m *settledTabMiss) GoString() string { return m.Error() }

func (m *settledTabMiss) SameSettledTabs(err error) bool {
	next, ok := err.(*settledTabMiss)
	return ok && next.needle == m.needle && slices.Equal(m.tabs, next.tabs)
}

// Distinguish an initial blank document from Chrome's fully loaded
// New Tab page. The latter must still match on both reads.
func settledChromeURL(url string) bool {
	base, _, _ := strings.Cut(url, "#")
	base, _, _ = strings.Cut(base, "?")
	base = strings.TrimSpace(base)
	return strings.Contains(base, ":") && !strings.EqualFold(base, "about:blank")
}

var errInventoryUnavailable = errors.New("native Chrome tab inventory unavailable")

func (a *eventAPI) tabs(ctx context.Context, checkLoading bool) (chromeInventory, error) {
	var reply, windows descriptor
	defer a.dispose(&reply)
	if err := a.exchange(ctx, "core", "getd", chromeProperties, eventParam{}, &reply); err != nil {
		if _, terminal := err.(terminalEventError); terminal || err == context.Canceled || err == context.DeadlineExceeded {
			return chromeInventory{}, err
		}
		return chromeInventory{}, errInventoryUnavailable
	}
	if a.get(&reply, fourCC("----"), fourCC("list"), &windows) != 0 {
		return chromeInventory{}, errInventoryUnavailable
	}
	defer a.dispose(&windows)
	var tabs []chromeTab
	seen := make(map[int]bool)
	settled := checkLoading
	ok := a.each(&windows, func(w int, window *descriptor) bool {
		start := len(tabs)
		complete := a.each(window, func(i int, item *descriptor) bool {
			url, ok := a.text(item, "URL ")
			if !ok {
				return false
			}
			raw, _ := a.text(item, "ID  ")
			id, err := strconv.Atoi(raw)
			if err != nil || id <= 0 {
				return false
			}
			// Chrome includes ldng in the same properties event. Missing
			// evidence must retain normal retry behavior.
			if settled {
				loading, known := a.text(item, "ldng")
				settled = known && loading == "false" && !seen[id] && settledChromeURL(url)
				seen[id] = true
			}
			tabs = append(tabs, chromeTab{w, i, id, url})
			return true
		})
		settled = settled && len(tabs) > start
		return complete
	})
	if !ok {
		return chromeInventory{}, errInventoryUnavailable
	}
	return chromeInventory{tabs: tabs, settled: settled && len(tabs) > 0}, nil
}

func (a *eventAPI) chrome(ctx context.Context, r browserRequest) chromeResponse {
	inventory, err := a.tabs(ctx, r.op == evaluate)
	if err == errInventoryUnavailable {
		return chromeResponse{}
	}
	if err != nil {
		return chromeResponse{err: err, handled: true}
	}
	tabs := inventory.tabs
	if r.op == listTabs {
		urls := make([]string, len(tabs))
		for i, t := range tabs {
			urls[i] = t.url
		}
		data, err := json.Marshal(urls)
		return chromeResponse{string(data), err, true}
	}
	tab, multiple, found := matchTab(tabs, r.needle, r.destination)
	if !found {
		miss := chromeTabMiss{needle: r.needle}
		if inventory.settled && r.op == evaluate {
			return chromeResponse{err: &settledTabMiss{chromeTabMiss: miss, tabs: tabs}, handled: true}
		}
		return chromeResponse{"", miss, true}
	}
	win := windowSpecifier(tab.window)
	// Preserve Chrome's tab selection and window ordering. A stable tab
	// specifier prevents a reordered tab from receiving the command.
	if multiple {
		if err := a.selectIndex(ctx, win, "acTI", tab.index); err != nil {
			return chromeResponse{"", err, true}
		}
	}
	if tab.window != 1 && r.op != navigate {
		if err := a.selectIndex(ctx, win, "pidx", 1); err != nil {
			return chromeResponse{"", err, true}
		}
		win = windowSpecifier(1)
	}
	target := fmt.Sprintf(`'obj '{want:type(CrTb),form:enum('ID  '),seld:TEXT("%d"),from:%s}`, tab.id, win)
	var reply descriptor
	defer a.dispose(&reply)
	if r.op == navigate {
		// Setting the same URL reloads Chrome and can discard a click on the outgoing page.
		if tab.url == r.payload {
			return chromeResponse{strconv.Itoa(tab.id), nil, true}
		}
		property := `'obj '{want:type(prop),form:enum(prop),seld:type('URL '),from:` + target + "}"
		err := a.exchange(ctx, "core", "setd", property, eventParam{"data", "utf8", []byte(r.payload)}, &reply)
		return chromeResponse{strconv.Itoa(tab.id), err, true}
	}
	if r.op == click && r.destination == nil {
		r.payload = guardClick(r.payload, tab.url)
	}
	if err := a.exchange(ctx, "CrSu", "ExJa", target, eventParam{"JvSc", "utf8", []byte(r.payload)}, &reply); err != nil {
		return chromeResponse{"", err, true}
	}
	value, ok := a.text(&reply, "----")
	if !ok {
		return chromeResponse{"", errors.New("Chrome returned no JavaScript result"), true}
	}
	return chromeResponse{strings.TrimSpace(value), nil, true}
}

func windowSpecifier(index int) string {
	return fmt.Sprintf(`'obj '{want:type(cwin),form:enum(indx),seld:%d,from:null()}`, index)
}

// matchTab returns the first match and whether its window needs tab selection.
func matchTab(tabs []chromeTab, needle string, destination *playDestination) (chromeTab, bool, bool) {
	needle = strings.ToLower(needle)
	for i, tab := range tabs {
		matches := strings.Contains(strings.ToLower(tab.url), needle)
		if destination != nil && destination.chromeTabID != nil {
			matches = matches && tab.id == *destination.chromeTabID
		}
		if matches {
			multiple := tab.index > 1 || (i+1 < len(tabs) && tabs[i+1].window == tab.window)
			return tab, multiple, true
		}
	}
	return chromeTab{}, false, false
}

func (a *eventAPI) selectIndex(ctx context.Context, win, key string, index int) error {
	var reply descriptor
	defer a.dispose(&reply)
	var n [4]byte
	binary.NativeEndian.PutUint32(n[:], uint32(index))
	return a.exchange(ctx, "core", "setd", `'obj '{want:type(prop),form:enum(prop),seld:type(`+key+`),from:`+win+"}", eventParam{"data", "long", n[:]}, &reply)
}
