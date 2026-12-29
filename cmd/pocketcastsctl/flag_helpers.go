package main

import (
	"errors"
	"flag"
	"slices"
	"strings"
)

func (cli commandHost) commandFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	return fs
}

type flagHelpProbeState struct {
	output    strings.Builder
	requested bool
}

func (cli invocation) parseCommandFlags(fs *flag.FlagSet, args []string) error {
	args = interspersedFlagArgs(fs, args)
	if cli.helpProbe == nil {
		return fs.Parse(args)
	}
	fs.SetOutput(&cli.helpProbe.output)
	err := fs.Parse(args)
	cli.helpProbe.requested = errors.Is(err, flag.ErrHelp)
	// Stop the leaf command after parsing, regardless of whether help was
	// reached. The caller uses requested to distinguish help from invalid or
	// positional input without executing the command against default config.
	return flag.ErrHelp
}

func looksLikeFlag(s string) bool { return len(s) > 1 && s[0] == '-' }

// The CLI documents flags after selectors. Move flags ahead of operands before
// using Go's parser, retaining flag values and an explicit -- boundary.
func interspersedFlagArgs(fs *flag.FlagSet, args []string) []string {
	// A flag following an operand must appear after the first argument.
	if len(args) < 2 || !slices.ContainsFunc(args[1:], looksLikeFlag) {
		return args
	}
	flags := make([]string, 0, len(args)+1)
	var operands []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if len(operands) == 0 {
				return args
			}
			flags = append(flags, "--")
			flags = append(flags, operands...)
			return append(flags, args[i+1:]...)
		}
		if !looksLikeFlag(arg) {
			operands = append(operands, arg)
			continue
		}
		flags = append(flags, arg)
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue // Let flag.Parse report unknown flags and handle help.
		}
		if value, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && value.IsBoolFlag() {
			continue
		}
		if i+1 == len(args) {
			return flags // Preserve Parse's missing-value error, not an operand as its value.
		}
		i++
		flags = append(flags, args[i])
	}
	if len(operands) == 0 {
		return args
	}
	return append(append(flags, "--"), operands...)
}

func (cli invocation) parseFlagsOrExit(fs *flag.FlagSet, args []string) (bool, int) {
	if err := cli.parseCommandFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return false, 0
		}
		cli.errf("failed to parse flags: %v\n", err)
		return false, 2
	}
	return true, 0
}

func (cli commandHost) requireExactPositionalArgsOrExit(fs *flag.FlagSet, n int) (bool, int) {
	if fs.NArg() != n {
		cli.errln("usage: " + usageText[fs.Name()])
		return false, 2
	}
	return true, 0
}
