package playerentry

import "testing"

func TestWorkerSupportIsExplicit(t *testing.T) {
	var disabled Worker
	enabled := Enable(func() error { t.Fatal("ordinary invocation started the worker"); return nil })
	if disabled.Enabled() || Enable(nil).Enabled() || !enabled.Enabled() {
		t.Fatal("worker support leaked between independent callers")
	}
	if !workerInvocation([]string{Name}) {
		t.Fatal("private re-exec was not recognized")
	}
	for _, args := range [][]string{nil, {"pocketcastsctl"}, {"pocketcastsctl", Name}, {Name, "play"}} {
		if workerInvocation(args) {
			t.Errorf("unexpected worker dispatch for %q", args)
		}
	}
}
