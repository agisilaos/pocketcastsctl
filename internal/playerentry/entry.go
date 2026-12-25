// Package playerentry connects the optional platform player to main after
// Go initialization, when native audio callback threads may enter Go.
package playerentry

import "os"

const Name = "pocketcastsctl-internal-audio"

var run func() error
var enabled bool

// Register is called by the platform backend during initialization.
func Register(worker func() error) { run = worker }

// Enabled is false in programs that do not dispatch the internal worker.
func Enabled() bool { return enabled }

// Enable dispatches only the re-exec with a private argv[0]. A normal
// invocation never interprets command arguments as player control data.
func Enable() {
	enabled = run != nil
	if enabled && len(os.Args) == 1 && os.Args[0] == Name {
		if run() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}
