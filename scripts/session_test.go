package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionStartsFromRemoteAndLandsReviewedCommit(t *testing.T) {
	primary, upstream := setupSessionRepo(t)
	before := sessionOutput(t, primary, "git", "rev-parse", "HEAD")
	mustRun(t, upstream, "git", "commit", "--allow-empty", "-m", "advance main")
	mustRun(t, upstream, "git", "push", "origin", "main")
	base := sessionOutput(t, upstream, "git", "rev-parse", "HEAD")

	session := sessionOutput(t, primary, "scripts/session", "start", "queue-check")
	if got := sessionOutput(t, session, "git", "rev-parse", "HEAD"); got != base {
		t.Fatalf("session started at %s, want current origin/main %s", got, base)
	}
	if got := sessionOutput(t, primary, "git", "rev-parse", "HEAD"); got != before {
		t.Fatalf("start moved the primary checkout from %s to %s", before, got)
	}
	mustRun(t, session, "git", "commit", "--allow-empty", "-m", "session change")
	head := sessionOutput(t, session, "git", "rev-parse", "HEAD")
	land := []string{"land", "--base", base, "--reviewed", head}

	mustWriteFile(t, filepath.Join(session, "unrelated.txt"), "keep this")
	requireSessionRefusal(t, session, "must be clean", land...)
	if err := os.Remove(filepath.Join(session, "unrelated.txt")); err != nil {
		t.Fatal(err)
	}
	requireSessionRefusal(t, session, "commit SHA that were reviewed", "land", "--base", base, "--reviewed", before)
	requireSessionRefusal(t, session, "origin/main moved", "land", "--base", before, "--reviewed", head)
	t.Setenv("MAKEFLAGS", "-n")
	for _, gate := range []string{"release-check-ci", "test-race-local", "bench-local-ci"} {
		t.Setenv("SESSION_TEST_FAIL", gate)
		requireSessionRefusal(t, session, "validation exited", land...)
		assertSessionRemote(t, session, base)
	}

	t.Setenv("SESSION_TEST_FAIL", "")
	mustRun(t, session, "scripts/session", append(land, "--dry-run")...)
	assertSessionRemote(t, session, base)
	mustRun(t, session, "scripts/session", land...)
	assertSessionRemote(t, session, head)
	if got := sessionOutput(t, session, "git", "ls-remote", "--heads", "origin"); strings.Count(got, "refs/heads/") != 1 {
		t.Fatalf("landing published another branch: %s", got)
	}
}

func TestSessionDoesNotPushWhenCheckoutChangesDuringValidation(t *testing.T) {
	primary, _ := setupSessionRepo(t)
	session := sessionOutput(t, primary, "scripts/session", "start", "checkout-race")
	base := sessionOutput(t, session, "git", "rev-parse", "HEAD")
	mustWriteFile(t, filepath.Join(session, "Makefile"), `release-check-ci test-race-local:
	@true
bench-local-ci:
	@echo "keep this" > during-validation.txt
`)
	mustRun(t, session, "git", "commit", "-m", "leave a file during the last check", "--", "Makefile")
	head := sessionOutput(t, session, "git", "rev-parse", "HEAD")

	requireSessionRefusal(t, session, "must be clean", "land", "--base", base, "--reviewed", head)
	assertSessionRemote(t, session, base)
	if got := mustReadFile(t, filepath.Join(session, "during-validation.txt")); got != "keep this\n" {
		t.Fatalf("validation file changed: %q", got)
	}
}

func TestSessionDoesNotPushWhenMainMovesDuringValidation(t *testing.T) {
	primary, upstream := setupSessionRepo(t)
	session := sessionOutput(t, primary, "scripts/session", "start", "landing-race")
	base := sessionOutput(t, session, "git", "rev-parse", "HEAD")
	mustRun(t, session, "git", "commit", "--allow-empty", "-m", "session change")
	head := sessionOutput(t, session, "git", "rev-parse", "HEAD")
	mustRun(t, upstream, "git", "commit", "--allow-empty", "-m", "other session")
	moved := sessionOutput(t, upstream, "git", "rev-parse", "HEAD")
	t.Setenv("SESSION_TEST_MOVE_REMOTE_FROM", upstream)
	requireSessionRefusal(t, session, "push destination's main moved", "land", "--base", base, "--reviewed", head)
	assertSessionRemote(t, session, moved)
}

func setupSessionRepo(t *testing.T) (primary, upstream string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("POCKETCASTSCTL_SESSION_LOG_ROOT", t.TempDir())
	t.Setenv("SESSION_TEST_FAIL", "")
	t.Setenv("SESSION_TEST_MOVE_REMOTE_FROM", "")
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	primary = filepath.Join(root, "primary checkout")
	upstream = filepath.Join(root, "another checkout")
	mustRun(t, root, "git", "init", "--bare", "-b", "main", remote)
	mustRun(t, root, "git", "clone", remote, primary)
	mustRun(t, primary, "git", "config", "user.name", "Session Fixture")
	mustRun(t, primary, "git", "config", "user.email", "session@example.invalid")
	mustCopyFile(t, repoRootPath(t, "scripts/session"), filepath.Join(primary, "scripts/session"))
	mustWriteFile(t, filepath.Join(primary, "Makefile"), `release-check-ci:
	@test -n "$$POCKETCASTSCTL_RELEASE_CHECK_OUT_DIR"
	@case "$$POCKETCASTSCTL_RELEASE_CHECK_OUT_DIR" in "$(CURDIR)"/*) exit 1;; esac
	@test "$$SESSION_TEST_FAIL" != "$@"
	@if [ -n "$$SESSION_TEST_MOVE_REMOTE_FROM" ]; then git -C "$$SESSION_TEST_MOVE_REMOTE_FROM" push origin main; fi
test-race-local bench-local-ci:
	@test "$$SESSION_TEST_FAIL" != "$@"
`)
	mustRun(t, primary, "git", "add", "scripts/session", "Makefile")
	mustRun(t, primary, "git", "commit", "-m", "session fixture")
	mustRun(t, primary, "git", "push", "origin", "main")
	mustRun(t, root, "git", "clone", remote, upstream)
	mustRun(t, upstream, "git", "config", "user.name", "Session Fixture")
	mustRun(t, upstream, "git", "config", "user.email", "session@example.invalid")
	return primary, upstream
}

func sessionOutput(t *testing.T, dir string, command string, args ...string) string {
	t.Helper()
	out, err := runCmd(dir, command, args...)
	if err != nil {
		t.Fatalf("%s %v failed: %v\n%s", command, args, err, out)
	}
	return strings.TrimSpace(out)
}

func requireSessionRefusal(t *testing.T, dir, diagnostic string, args ...string) {
	t.Helper()
	out, err := runCmd(dir, "scripts/session", args...)
	if err == nil || !strings.Contains(out, diagnostic) {
		t.Fatalf("expected refusal %q; got %v\n%s", diagnostic, err, out)
	}
}

func assertSessionRemote(t *testing.T, dir, head string) {
	t.Helper()
	if got := sessionOutput(t, dir, "git", "ls-remote", "origin", "refs/heads/main"); got != head+"\trefs/heads/main" {
		t.Fatalf("remote main = %s, want %s", got, head)
	}
}

func ciFixture(t *testing.T) (primary, bin, head string) {
	t.Helper()
	primary, bin, head = t.TempDir(), t.TempDir(), strings.Repeat("a", 40)
	mustRun(t, primary, "git", "init", "-q")
	mustCopyFile(t, repoRootPath(t, "scripts/session"), filepath.Join(primary, "scripts/session"))
	t.Setenv("POCKETCASTSCTL_SESSION_LOG_ROOT", t.TempDir())
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("EXPECTED_SHA", head)
	return primary, bin, head
}

func TestSessionCIChecksOnlyTheReviewedPush(t *testing.T) {
	primary, bin, head := ciFixture(t)
	mustWriteFile(t, filepath.Join(bin, "gh"), `#!/bin/sh
set -eu
test "$1" = api
test "$2" = "repos/agisilaos/pocketcastsctl/actions/workflows/ci.yml/runs?event=push&branch=main&head_sha=$EXPECTED_SHA&per_page=1"
printf '%s\n' "$CI_FIXTURE"
`)
	args := []string{"ci", "--reviewed", head}
	requireSessionRefusal(t, primary, "full", "ci", "--reviewed", head[:8])
	run := `{"workflow_runs":[{"id":123,"head_sha":"` + head + `","head_branch":"main","event":"push","status":"completed","conclusion":"success","run_attempt":2}]}`
	pending := func(status string) string {
		return strings.Replace(run, `"status":"completed","conclusion":"success"`, `"status":"`+status+`","conclusion":null`, 1)
	}
	for _, tc := range []struct {
		name, fixture, want string
		wantExit            int
	}{
		{"missing", `{"workflow_runs":[]}`, "waiting", 2},
		{"invalid JSON", "not-json", "invalid GitHub", 1},
		{"wrong SHA", strings.Replace(run, head, strings.Repeat("0", 40), 1), "unexpected", 1},
		{"wrong event", strings.Replace(run, "push", "pull_request", 1), "unexpected", 1},
		{"wrong branch", strings.Replace(run, "main", "elsewhere", 1), "unexpected", 1},
		{"queued", pending("queued"), "queued", 2},
		{"in progress", pending("in_progress"), "in_progress", 2},
		{"failure", strings.Replace(run, "success", "failure", 1), "failure", 1},
		{"cancelled", strings.Replace(run, "success", "cancelled", 1), "cancelled", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI_FIXTURE", tc.fixture)
			out, err := runCmd(primary, "scripts/session", args...)
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != tc.wantExit || !strings.Contains(out, tc.want) {
				t.Fatalf("want exit %d and %q, got %v %q", tc.wantExit, tc.want, err, out)
			}
		})
	}
	t.Setenv("CI_FIXTURE", run)
	got := sessionOutput(t, primary, "scripts/session", args...)
	for _, want := range []string{head, "success", "actions/runs/123/attempts/2"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}

func TestSessionCIBackgroundSharesWatcher(t *testing.T) {
	primary, bin, head := ciFixture(t)
	t.Setenv("WATCH_DIR", bin)
	mustWriteFile(t, filepath.Join(bin, "gh"), `#!/bin/sh
set -eu
echo called >> "$WATCH_DIR/calls"
while [ -d "$WATCH_DIR" ] && [ ! -f "$WATCH_DIR/release" ]; do sleep 0.05; done
echo '{"workflow_runs":[{"id":123,"head_sha":"'"$EXPECTED_SHA"'","head_branch":"main","event":"push","status":"completed","conclusion":"success","run_attempt":1}]}'
`)
	mustWriteFile(t, filepath.Join(bin, "osascript"), `#!/bin/sh
echo "$2" > "$WATCH_DIR/notice"
`)
	args := []string{"ci", "--reviewed", head, "--background"}
	release := filepath.Join(bin, "release")
	defer os.WriteFile(release, nil, 0600)
	for _, want := range []string{"Started", "Already watching"} {
		if out := sessionOutput(t, primary, "scripts/session", args...); !strings.Contains(out, want) {
			t.Fatalf("expected %s, got %s", want, out)
		}
	}
	mustWriteFile(t, release, "")
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		b, _ := os.ReadFile(filepath.Join(bin, "notice"))
		if strings.Contains(string(b), head[:10]+" passed") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s := mustReadFile(t, filepath.Join(bin, "notice")); !strings.Contains(s, head[:10]+" passed") {
		t.Fatal(s)
	}
	if s := mustReadFile(t, filepath.Join(bin, "calls")); s != "called\n" {
		t.Fatalf("duplicate calls: %q", s)
	}
	log := filepath.Join(os.Getenv("POCKETCASTSCTL_SESSION_LOG_ROOT"), "ci", head+".log")
	if s := mustReadFile(t, log); !strings.Contains(s, head+" success") {
		t.Fatal(s)
	}
}

func TestSessionCIWatchStopsAtDeadline(t *testing.T) {
	mustRun(t, repoRootPath(t, "."), "python3", "-c", `
import runpy
from types import SimpleNamespace
from unittest.mock import patch

check_ci = runpy.run_path("scripts/session")["check_ci"]
now = 0

def advance(seconds):
    global now
    now += seconds

def pending(*args, timeout, **kwargs):
    if not 0 < timeout <= min(30, 3600 - now):
        raise AssertionError((now, timeout))
    if now == 0:
        advance(29)
    return SimpleNamespace(stdout='{"workflow_runs":[]}')

with patch("time.monotonic", lambda: now), patch("time.sleep", advance), patch("subprocess.run", pending):
    try:
        check_ci("a" * 40, True)
    except ValueError as error:
        if now != 3600 or "pending after one hour" not in str(error):
            raise
    else:
        raise AssertionError("watch did not time out")
`)
}
