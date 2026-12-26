package scripts_test

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestReadmeDemoFitsTwoLineQueueEntries(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the recorder uses the macOS Menlo font")
	}
	if err := exec.Command("python3", "-c", "import PIL").Run(); err != nil {
		t.Skip("the recorder requires Pillow")
	}
	dir := t.TempDir()
	mustCopyFile(t, "../docs/assets/record.py", filepath.Join(dir, "record.py"))
	// Render a captured transcript without starting a player or overwriting the README asset.
	cmd := exec.Command("python3", "-c", `
from PIL import Image, ImageChops
from record import render

render([
    ("queue", [" 1. Cities After Dark", "    Unknown podcast   a82f31bc  2026-12-24",
               " 2. The Sound of Design", "    Unknown podcast   b391da82  2026-12-23",
               " 3. A History of Maps", "    Unknown podcast   c481fb21  2026-12-22"]),
    ("play", ["playing (local): The Sound of Design"]),
    ("pause", ["paused (local)"]),
    ("resume", ["resumed (local)"]),
])
with Image.open("terminal.gif") as gif:
    gif.seek(gif.n_frames - 1)
    frame = gif.convert("RGB")
    background = Image.new("RGB", frame.size, frame.getpixel((0, frame.height - 1)))
    # The last status must fit in full, with margin below it.
    bounds = ImageChops.difference(frame, background).getbbox()
    assert bounds[3] < frame.height - 10, bounds
`)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("record README demo: %v\n%s", err, out)
	}
}
