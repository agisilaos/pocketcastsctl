package browsercontrol

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
)

func TestDiaApplicationOverrideVerifiesPlay(t *testing.T) {
	dir := t.TempDir()
	const script = `#!/bin/sh
if [ "$6" = click ]; then
 echo '{"clicked":true,"clickedLabel":"Play","before":"paused","documentID":"same"}'
else
 echo '{"state":"paused","documentID":"same"}'
fi
`
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	controller, err := New(Options{Browser: "chrome", BrowserApp: "Dia", URLContains: "pocketcasts.com"})
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		_, err := controller.Do(context.Background(), ActionPlay)
		var ignored *ActionNotAppliedError
		if !errors.As(err, &ignored) || ignored.Application != "Dia" {
			t.Fatalf("expected verification failure for paused Dia, got %v", err)
		}
	})
}
