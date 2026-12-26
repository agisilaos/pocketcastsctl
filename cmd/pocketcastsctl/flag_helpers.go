package main

import (
	"errors"
	"flag"
	"strings"
)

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

// The CLI documents flags after selectors. Move flags ahead of operands before
// using Go's parser, retaining flag values and an explicit -- boundary.
func interspersedFlagArgs(fs *flag.FlagSet, args []string) []string {
	flags := make([]string, 0, len(args))
	operands := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			operands = append(operands, args[i+1:]...)
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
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

func (cli commandHost) requireNoPositionalArgsOrExit(fs *flag.FlagSet, usage string) (bool, int) {
	if fs.NArg() != 0 {
		cli.errln(usage)
		return false, 2
	}
	return true, 0
}

func (cli commandHost) requireExactPositionalArgsOrExit(fs *flag.FlagSet, n int, usage string) (bool, int) {
	if fs.NArg() != n {
		cli.errln(usage)
		return false, 2
	}
	return true, 0
}

func (cli commandHost) requireMinPositionalArgsOrExit(fs *flag.FlagSet, min int, usage string) (bool, int) {
	if fs.NArg() < min {
		cli.errln(usage)
		return false, 2
	}
	return true, 0
}
