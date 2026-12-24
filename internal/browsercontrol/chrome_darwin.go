package browsercontrol

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

func init() { nativeChrome = runChrome }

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

func (a *eventAPI) tabs(ctx context.Context) ([]chromeTab, bool) {
	var reply, windows descriptor
	defer a.dispose(&reply)
	if a.exchange(ctx, "core", "getd", chromeProperties, eventParam{}, &reply) != nil {
		return nil, false
	}
	if a.get(&reply, fourCC("----"), fourCC("list"), &windows) != 0 {
		return nil, false
	}
	defer a.dispose(&windows)
	var tabs []chromeTab
	ok := a.each(&windows, func(w int, window *descriptor) bool {
		return a.each(window, func(i int, item *descriptor) bool {
			url, ok := a.text(item, "URL ")
			if !ok {
				return false
			}
			raw, _ := a.text(item, "ID  ")
			id, err := strconv.Atoi(raw)
			if err != nil || id <= 0 {
				return false
			}
			tabs = append(tabs, chromeTab{w, i, id, url})
			return true
		})
	})
	return tabs, ok
}

func (a *eventAPI) chrome(ctx context.Context, r browserRequest) chromeResponse {
	tabs, ok := a.tabs(ctx)
	if !ok {
		return chromeResponse{}
	}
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
		return chromeResponse{"", fmt.Errorf("No tab found in Google Chrome with URL containing: %s", r.needle), true}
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
		if destination != nil && destination.tabID != 0 {
			matches = matches && tab.id == destination.tabID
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
