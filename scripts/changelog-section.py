#!/usr/bin/env python3
"""Run the pinned common helper from this consumer repository."""
import os
from pathlib import Path
import sys
import subprocess

root = Path(__file__).resolve().parents[1]
os.chdir(root)
# Notes extraction follows both architecture builds. Keep the late tag
# check for dry runs as well as publication, before any tap operation.
if os.environ.get("POCKETCASTSCTL_PUBLISHING") == "1" and "--extract" in sys.argv and "--version" in sys.argv:
    version = sys.argv[sys.argv.index("--version") + 1]
    result = subprocess.run(["git", "show-ref", "--verify", "--quiet", f"refs/tags/{version}"])
    if result.returncode == 0:
        sys.exit(f"error: tag {version} already exists")
    if result.returncode != 1:
        sys.exit("error: unable to inspect release tags")
helper = root / 'scripts/cli-shared' / Path(__file__).name
os.execv(sys.executable, [sys.executable, str(helper), *sys.argv[1:]])
