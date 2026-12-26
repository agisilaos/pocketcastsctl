// Package playerentry connects the optional platform player to main after
// Go initialization, when native audio callback threads may enter Go.
package playerentry

import "os"

const Name = "pocketcastsctl-internal-audio"

// Worker records whether this executable handles the private player entry.
// Controllers without that capability use the ordinary external player.
type Worker struct{ enabled bool }

func (w Worker) Enabled() bool { return w.enabled }

// Enable handles the re-exec after Go initialization. A normal invocation
// never interprets command arguments as player control data.
func Enable(run func() error) Worker {
	if run == nil {
		return Worker{}
	}
	if workerInvocation(os.Args) {
		if run() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	return Worker{enabled: true}
}

func workerInvocation(args []string) bool {
	return len(args) == 1 && args[0] == Name
}
