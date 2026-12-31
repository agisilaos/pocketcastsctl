package browsercontrol

import (
	"fmt"
	"strings"
)

type browserKind int

const (
	kindChromium browserKind = iota
	kindSafari
	kindDia
)

// Target describes a Web Player automation target, independent of session import.
type Target struct {
	Name      string
	AppName   string
	Dedicated bool
	kind      browserKind
}

var browsers = [...]Target{
	{Name: "safari", AppName: "Safari", Dedicated: true, kind: kindSafari},
	{Name: "chrome", AppName: "Google Chrome", Dedicated: true, kind: kindChromium},
	{Name: "dia", AppName: "Dia", Dedicated: true, kind: kindDia},
	{Name: "arc", AppName: "Arc", kind: kindChromium},
	{Name: "brave", AppName: "Brave Browser", kind: kindChromium},
	{Name: "edge", AppName: "Microsoft Edge", kind: kindChromium},
}

// BrowserNames lists the browsers that work without an application override.
func BrowserNames() []string {
	names := make([]string, 0, len(browsers))
	for _, b := range browsers {
		names = append(names, b.Name)
	}
	return names
}

func IsStandardApp(app string) bool {
	for _, b := range browsers {
		if app == b.AppName {
			return true
		}
	}
	return false
}

var browserAliases = func() map[string]Target {
	aliases := make(map[string]Target, 2*len(browsers))
	for _, b := range browsers {
		aliases[b.Name] = b
		aliases[normalize(b.AppName)] = b
	}
	return aliases
}()

// ResolveBrowser accepts short names and macOS application names as aliases.
// Custom apps retain their spelling and use Chromium-style scripting.
func ResolveBrowser(name, override string) Target {
	app := strings.TrimSpace(override)
	if app != "" {
		// A known application determines the scripting dictionary and
		// playback checks even when the configured browser differs.
		for _, b := range browsers {
			if strings.EqualFold(app, b.AppName) {
				return b
			}
		}
	}
	name = strings.TrimSpace(name)
	key := normalize(name)
	if key == "" {
		key = "chrome"
	}
	target, known := browserAliases[key]
	if !known {
		if key == "chromium" {
			target = Target{Name: "chromium", kind: kindChromium}
		} else {
			target = Target{Name: name, AppName: name, kind: kindChromium}
		}
	}
	if app != "" {
		target.AppName = app
	}
	return target
}

func (t Target) Validate() error {
	if t.AppName == "" {
		return fmt.Errorf("browser=chromium requires an application name; use --browser chrome or pass the app name directly")
	}
	return nil
}

func parseBrowser(name, appOverride string) (browser, error) {
	t := ResolveBrowser(name, appOverride)
	if err := t.Validate(); err != nil {
		return browser{}, err
	}
	return browser{kind: t.kind, appName: t.AppName}, nil
}

func normalize(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '_' {
			return -1
		}
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}
