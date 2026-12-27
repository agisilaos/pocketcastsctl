package browsercontrol

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

func TestDiaApplicationOverrideVerifiesPlay(t *testing.T) {
	const script = `#!/bin/sh
if [ "$6" = click ]; then
 echo '{"clicked":true,"clickedLabel":"Play","before":"paused","documentID":"same"}'
else
 echo '{"state":"paused","documentID":"same"}'
fi
`
	installFakeOsa(t, script)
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
