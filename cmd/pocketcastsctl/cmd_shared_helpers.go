package main

import (
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type doctorCheck struct {
	ID      string `json:"id"`
	Status  string `json:"status"` // ok|warn|fail
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

func redactUserPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+"/") {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

func (cli browserEnvironment) cliCommand(args string) string {
	command := strings.TrimSpace(cli.invokedCommand)
	if command == "" {
		command = "pocketcastsctl"
	}
	return command + " " + args
}

// Keep externally supplied values on one human-readable terminal row.
// Machine formats have separate escaping and delimiter rules.
func displayField(s string) string {
	if printableASCII(s) {
		return s
	}
	return collapseFields(s, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' })
}

// Join fields with one space. Keep the original substring for already
// normalized text and allocate only when an internal gap needs rewriting.
func collapseFields(s string, separator func(rune) bool) string {
	var b strings.Builder
	start, gap := 0, -1
	for i, r := range s {
		if separator(r) {
			if gap < 0 {
				gap = i
			}
			continue
		}
		if gap < 0 {
			continue
		}
		if gap == 0 {
			start = i
		} else if i != gap+1 || s[gap] != ' ' {
			if b.Len() == 0 {
				b.Grow(len(s))
			}
			b.WriteString(s[start:gap])
			b.WriteByte(' ')
			start = i
		}
		gap = -1
	}
	if gap >= 0 {
		s = s[:gap]
	}
	if b.Len() == 0 {
		return s[start:]
	}
	b.WriteString(s[start:])
	return b.String()
}

func formatHMS(total int64) string {
	total = max(total, 0)
	var buf [24]byte
	hours, minutes, seconds := total/3600, total/60%60, total%60
	out := buf[:0]
	if hours > 0 {
		out = strconv.AppendInt(out, hours, 10)
		out = append(out, ':', byte(minutes/10)+'0', byte(minutes%10)+'0')
	} else {
		out = strconv.AppendInt(out, minutes, 10)
	}
	return string(append(out, ':', byte(seconds/10)+'0', byte(seconds%10)+'0'))
}

func formatRelativeExpiry(unix int64) string {
	if unix <= 0 {
		return ""
	}
	d := time.Until(time.Unix(unix, 0))
	if d <= 0 {
		return "expired"
	}
	if d < time.Minute {
		return "in <1m"
	}
	d = d.Round(time.Minute)
	if d < time.Hour {
		return "in " + strconv.FormatInt(int64(d/time.Minute), 10) + "m"
	}
	return "in " + strconv.FormatInt(int64(d/time.Hour), 10) + "h"
}
