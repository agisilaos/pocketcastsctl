package localplayback

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// No audio device, user configuration, real media or account is used.
func TestMPVBookmarkInterruptionAndEOF(t *testing.T) {
	if os.Getenv("POCKETCASTS_TEST_MPV") != "1" {
		t.Skip("set POCKETCASTS_TEST_MPV=1 to run the silent mpv fixture")
	}
	player, err := exec.LookPath("mpv")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	audio := filepath.Join(dir, "silent.pcm")
	if err := os.WriteFile(audio, make([]byte, 8*2*8000), 0600); err != nil {
		t.Fatal(err)
	}
	b := BookmarkFor(filepath.Join(dir, "state"), "fixture", "podcast", "episode")
	play := func(offset int, interrupt bool) {
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		p, err := (darwinProcessBackend{}).Prepare(ctx, StartRequest{URL: audio, StartAt: offset, Bookmark: b}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		args := []string{"--no-config", "--load-scripts=no", "--ao=null", "--demuxer=rawaudio", "--demuxer-rawaudio-rate=8000", "--demuxer-rawaudio-channels=mono", "--demuxer-rawaudio-format=s16le"}
		cmd := exec.CommandContext(ctx, player, append(args, p.args...)...)
		cmd.Env = []string{"HOME=" + dir, "PATH=/usr/bin:/bin"}
		if !interrupt {
			if data, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, data)
			}
			return
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		for ctx.Err() == nil {
			got, err := b.Read()
			if err != nil {
				t.Fatal(err)
			}
			if got.Seconds() >= offset && got.Seconds() < 8 {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("no checkpoint")
	}
	play(2, true)
	if got, err := b.Read(); err != nil || got.Seconds() < 2 {
		t.Fatal("lost checkpoint", err)
	}
	play(6, false)
	if got, err := b.Read(); err != nil || got.Seconds() != 0 {
		t.Fatal("EOF left stale checkpoint", err)
	}
}
