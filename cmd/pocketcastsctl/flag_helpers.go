package main

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
)

func (cli commandHost) commandFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(cli.stderr)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage of %s:\n", name)
		if usage, ok := usageText[name]; ok {
			fmt.Fprintf(fs.Output(), "  %s\n", usage)
		}
		if guidance := playbackGuidance[name]; guidance != "" {
			fmt.Fprintln(fs.Output(), "\n"+guidance)
		}
		fs.PrintDefaults()
	}
	return fs
}

type flagHelpProbeState struct {
	output    strings.Builder
	requested bool
}

func looksLikeFlag(s string) bool { return len(s) > 1 && s[0] == '-' }

// The CLI documents flags after selectors. Move flags ahead of operands before
// using Go's parser, retaining flag values and an explicit -- boundary.
func interspersedFlagArgs(fs *flag.FlagSet, args []string) []string {
	// A flag following an operand must appear after the first argument.
	if len(args) < 2 || !slices.ContainsFunc(args[1:], looksLikeFlag) {
		return args
	}
	var flags, operands []string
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
			if flags == nil {
				// All preceding arguments were flags and their values.
				if !slices.ContainsFunc(args[i+1:], looksLikeFlag) {
					return args
				}
				flags = make([]string, i, len(args)+1)
				copy(flags, args[:i])
			}
			operands = append(operands, arg)
			continue
		}
		if flags != nil {
			flags = append(flags, arg)
		}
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
			if flags == nil {
				return args
			}
			return flags // Preserve Parse's missing-value error, not an operand as its value.
		}
		i++
		if flags != nil {
			flags = append(flags, args[i])
		}
	}
	if len(operands) == 0 {
		return args
	}
	return append(append(flags, "--"), operands...)
}

func (cli invocation) parseFlagsOrExit(fs *flag.FlagSet, args []string) (bool, int) {
	args = interspersedFlagArgs(fs, args)
	if probe := cli.helpProbe; probe != nil {
		// Stop after parsing even if a flag consumed the help token as its value.
		fs.SetOutput(&probe.output)
		probe.requested = errors.Is(fs.Parse(args), flag.ErrHelp)
		return false, 0
	}
	// Go writes usage before Parse tells us whether it was requested or an error.
	var output strings.Builder
	fs.SetOutput(&output)
	defer fs.SetOutput(cli.stderr)
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return false, cli.writeFlagHelp(output.String())
	}
	if err != nil {
		suggestFlag(fs, err)
		cli.checkedStderr().WriteString(output.String())
		return false, 2
	}
	return true, 0
}

func (cli commandHost) writeFlagHelp(help string) int {
	_, err := cli.checkedStdout().WriteString(help)
	return cli.outputStatus("help", err)
}

func (cli commandHost) requireExactPositionalArgsOrExit(fs *flag.FlagSet, n int) (bool, int) {
	if fs.NArg() != n {
		cli.errln("usage: " + usageText[fs.Name()])
		return false, 2
	}
	return true, 0
}

func registerExportShow(fs *flag.FlagSet, dst *string, usage string) {
	fs.Func("show-id", usage, func(value string) error {
		*dst = strings.ToLower(strings.TrimSpace(value))
		if *dst == "" {
			return fmt.Errorf("provide a nonempty podcast UUID")
		}
		return nil
	})
}
