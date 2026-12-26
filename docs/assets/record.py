"""Record a released pocketcastsctl binary with an isolated queue and silent mpv."""
import io
import json
import os
import pty
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont


def capture(binary, home):
    audio = io.BytesIO()
    with wave.open(audio, "wb") as stream:
        stream.setparams((1, 2, 8000, 0, "NONE", ""))
        stream.writeframes(bytes(30 * 16000))

    class Queue(BaseHTTPRequestHandler):
        def send(self, mime, body):
            self.send_response(200)
            self.send_header("Content-Type", mime)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            self.send("audio/wav", audio.getvalue())

        def do_POST(self):
            titles = ["Cities After Dark", "The Sound of Design", "A History of Maps"]
            episodes = [
                dict(title=title, uuid=prefix + "-ab01-4100-8100-000000000001",
                     published=f"2026-12-{24-i}T09:00:00Z", url=base + "/silence.wav")
                for i, (title, prefix) in enumerate(zip(titles, ["a82f31bc", "b391da82", "c481fb21"]))
            ]
            self.send("application/json", json.dumps(dict(episodes=episodes)).encode())

    with ThreadingHTTPServer(("127.0.0.1", 0), Queue) as server:
        base = f"http://127.0.0.1:{server.server_port}"
        threading.Thread(target=server.serve_forever, daemon=True).start()
        env = dict(PATH=os.environ["PATH"], HOME=home, POCKETCASTS_ACCESS_TOKEN="fixture",
                   POCKETCASTS_API_BASE_URL=base, POCKETCASTS_CONFIG=home + "/config.json")
        # Use a null audio output even for the silent recording.
        config = Path(home, ".config/mpv")
        config.mkdir(parents=True)
        (config / "mpv.conf").write_text("ao=null\n")

        def run(args):
            master, slave = pty.openpty()
            try:
                subprocess.run([binary, *args.split()], env=env, stdout=slave,
                               stdin=subprocess.DEVNULL, check=True, timeout=10)
                return os.read(master, 8192).decode().splitlines()
            finally:
                os.close(master)
                os.close(slave)

        try:
            for args in ["queue api ls", "local play 2", "local pause", "local resume"]:
                lines = run(args)
                print("$ pocketcastsctl " + args, *lines, sep="\n")
                yield "pocketcastsctl " + args, lines
                time.sleep(0.5)
        finally:
            subprocess.run([binary, "local", "stop"], env=env, timeout=10, check=True)
            server.shutdown()


def render(session):
    font = ImageFont.truetype("/System/Library/Fonts/Menlo.ttc", 26)
    label = ImageFont.truetype("/System/Library/Fonts/Menlo.ttc", 21)
    y, line_step, command_step = 93, 38, 61
    last_line = y + command_step * (len(session) - 1) + line_step * sum(len(lines) for _, lines in session)
    canvas = Image.new("RGB", (1100, max(610, last_line + 64)), "#10151e")
    pen = ImageDraw.Draw(canvas)
    pen.rectangle((0, 0, 1100, 67), fill="#1e2633")
    for x, color in zip([38, 70, 102], ["#ff6159", "#ffbe2f", "#28c940"]):
        pen.ellipse((x-9, 24, x+9, 42), fill=color)
    pen.text((550, 33), "pocketcastsctl  —  zsh", font=label, anchor="mm", fill="#c6cedb")
    frames, durations = [], []

    def frame(ms, typed=None):
        image = canvas.copy()
        if typed is not None:
            draw = ImageDraw.Draw(image)
            draw.text((75, y), typed, font=font, fill="#ffffff")
            x = 76 + font.getlength(typed)
            draw.rectangle((x, y+3, x+13, y+31), fill="#7ce7cd")
        frames.append(image)
        durations.append(ms)

    for index, (command, output) in enumerate(session):
        pen.line([(40, y+7), (50, y+17), (40, y+27)], fill="#7ce7cd", width=4)
        if index:
            for n in range(1, len(command)):
                frame(60, command[:n])
            frame(450, command)
        pen.text((75, y), command, font=font, fill="#ffffff")
        for line in output:
            y += line_step
            if font.getlength(line) > 1020:
                raise ValueError("Transcript exceeds the frame")
            pen.text((40, y), line, font=font, fill="#c4d2e7" if not index else "#8cd9ff")
        frame([3750, 2100, 1700, 3000][index])
        y += command_step

    frames[0].save(Path(__file__).with_name("terminal.gif"), save_all=True,
                   append_images=frames[1:], duration=durations, loop=0, optimize=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not shutil.which("mpv"):
        sys.exit("Install mpv and run python3 docs/assets/record.py /path/to/pocketcastsctl")
    with tempfile.TemporaryDirectory() as home:
        render(list(capture(sys.argv[1], home)))
