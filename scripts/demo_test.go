package scripts_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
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
from unittest import TestCase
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
    # The captured transcript puts the resume status in the row starting at y=618.
    ink = ImageChops.difference(frame, background)
    check = TestCase()
    check.assertIsNotNone(ink.crop((0, 618, frame.width, 656)).getbbox(), "missing resume status")
    check.assertLess(ink.getbbox()[3], frame.height - 10)
`)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("record README demo: %v\n%s", err, out)
	}
}

func TestReadmeDemoCapture(t *testing.T) {
	runDemoFixture(t, `
from contextlib import closing
from record import capture

with closing(capture("/usr/bin/true", ".")) as session:
    assert next(session) == ("pocketcastsctl queue api ls", [])
`)
}

func TestReadmeDemoTerminal(t *testing.T) {
	runDemoFixture(t, `
import os, subprocess, sys
from unittest import TestCase
from record import terminal_lines

# Exceed both one read and the PTY buffer. Leave the final line unterminated.
script = """
import sys
assert sys.stdout.isatty()
print("é" * 32768, flush=True)
print("end", end="")
"""
assert terminal_lines([sys.executable, "-c", script], {}) == ["é" * 32768, "end"]

# A child can stall either before or after it closes stdout.
for prefix in ["", "exec 1>&-; "]:
    with TestCase().assertRaises(subprocess.TimeoutExpired):
        terminal_lines(["/bin/sh", "-c", prefix + "exec /bin/sleep 3"], {}, timeout=0.2)
    with TestCase().assertRaises(ChildProcessError):
        os.waitpid(-1, os.WNOHANG)
`)
}

func TestReadmeDemoCleanup(t *testing.T) {
	runDemoFixture(t, `
import io, subprocess
from contextlib import redirect_stderr
from unittest import TestCase
from unittest.mock import patch
from record import capture, ThreadingHTTPServer

# Both queue and stop fail. Keep the queue failure and still stop the server.
errors = io.StringIO()
with patch.object(ThreadingHTTPServer, "shutdown", autospec=True,
                  side_effect=ThreadingHTTPServer.shutdown) as shutdown:
    with redirect_stderr(errors), TestCase().assertRaises(subprocess.CalledProcessError) as failure:
        next(capture("/usr/bin/false", "."))
    assert failure.exception.cmd[1:] == ["queue", "api", "ls"]
    assert "stop" in errors.getvalue()
    shutdown.assert_called_once()
`)
}

func runDemoFixture(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	mustCopyFile(t, "../docs/assets/record.py", filepath.Join(dir, "record.py"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-E", "-S", "-c", script)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			t.Fatalf("capture demo fixture: %v\n%s", ctx.Err(), out)
		}
		t.Fatalf("capture demo fixture: %v\n%s", err, out)
	}
}
