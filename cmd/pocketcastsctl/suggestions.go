package main

import (
	"flag"
	"fmt"
	"iter"
	"slices"
	"strings"
)

// Only compare short ASCII command words. Never correct or replay input.
func spellingHint(word string, candidates iter.Seq[string]) string {
	if len(word) < 3 || len(word) > 64 || strings.ContainsAny(word, " \t\r\n") || !printableASCII(word) {
		return ""
	}
	word = strings.ToLower(word)
	match := ""
	ambiguous := false
	for candidate := range candidates {
		if word == candidate {
			return candidate
		}
		if oneEdit(word, candidate) {
			if match != "" && match != candidate {
				ambiguous = true
			}
			match = candidate
		}
	}
	if ambiguous {
		return ""
	}
	return match
}

// One insertion, deletion, substitution or adjacent transposition.
func oneEdit(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	for len(a) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	if len(a) != len(b) {
		return a == b[1:]
	}
	if len(a) == 0 {
		return false
	}
	return a[1:] == b[1:] || (len(a) > 1 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:])
}

func (cli commandHost) suggestTopic(parent, word string) {
	prefix := ""
	if parent != "" {
		prefix = parent + " "
	}
	if suggestion := spellingHint(word, slices.Values(helpChildren()[parent])); suggestion != "" && suggestion != word {
		cli.errf("hint: See pocketcastsctl help %s%s\n", prefix, suggestion)
	}
}

func (cli commandHost) unknownSubcommand(parent, word string) int {
	cli.errf("unknown %s subcommand: %s\n", parent, word)
	cli.suggestTopic(parent, word)
	return 2
}

func suggestFlag(fs *flag.FlagSet, err error) {
	// Parse has already separated the option from any assigned value.
	word, ok := strings.CutPrefix(err.Error(), "flag provided but not defined: -")
	if !ok {
		return
	}
	var names []string
	fs.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
	if match := spellingHint(word, slices.Values(names)); match != "" {
		fmt.Fprintf(fs.Output(), "hint: Did you mean --%s?\n", match)
	}
}

func helpChildren() map[string][]string {
	children := make(map[string][]string)
	add := func(topic string) {
		parent, word := "", topic
		if split := strings.LastIndexByte(topic, ' '); split >= 0 {
			parent, word = topic[:split], topic[split+1:]
		}
		children[parent] = append(children[parent], word)
	}
	for topic := range usageText {
		add(topic)
	}
	for shortcut := range playbackShortcuts {
		add(shortcut)
	}
	for _, alias := range compatibilityAliases {
		if !alias.deprecated {
			add(strings.Join(alias.name, " "))
		}
	}
	return children
}
