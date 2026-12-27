package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Keep real Git for the repository and tag checks. A failed status can
// produce the same empty stdout as a clean worktree.
func writeStatusFailingGit(t *testing.T, bin string) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(bin, "git"), `#!/bin/sh
if [ "$1" = status ] && { [ "$FAIL_STATUS" = early ] || [ -f dist/SHA256SUMS ]; }; then
    exit 128
fi
exec "$REAL_GIT" "$@"
`)
	return git
}

func TestReleaseStartup(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("release-check.sh requires Darwin")
	}
	bin := t.TempDir()
	mustWriteFile(t, filepath.Join(bin, "gh"), "#!/bin/sh\nexit 99\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	template := setupReleaseCheckRepo(t)
	mustCopyFile(t, repoRootPath(t, "scripts/release.sh"), filepath.Join(template, "scripts/release.sh"))
	mustRun(t, template, "git", "add", "scripts/release.sh")
	mustRun(t, template, "git", "commit", "-m", "add execution script")
	for _, tc := range []struct {
		name    string
		version string
		prepare func(*testing.T, string)
		want    string
	}{
		{"invalid version", "v1.2", nil, "usage: scripts/release-check.sh"},
		{"outside repository", "v0.1.1", func(t *testing.T, repo string) {
			if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil {
				t.Fatal(err)
			}
		}, "not inside a git work tree"},
		{"unborn repository", "v0.1.1", func(t *testing.T, repo string) {
			mustRun(t, repo, "git", "checkout", "--orphan", "unborn")
		}, "repository has no commits yet"},
		{"status failed", "v0.1.1", func(t *testing.T, repo string) {
			bin := t.TempDir()
			t.Setenv("REAL_GIT", writeStatusFailingGit(t, bin))
			t.Setenv("FAIL_STATUS", "early")
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		}, "cannot determine working tree status"},
		{"untracked file", "v0.1.1", func(t *testing.T, repo string) {
			mustWriteFile(t, filepath.Join(repo, "unexpected.txt"), "untracked\n")
		}, "working tree is not clean"},
		{"staged change", "v0.1.1", func(t *testing.T, repo string) {
			mustWriteFile(t, filepath.Join(repo, "README.md"), "staged\n")
			mustRun(t, repo, "git", "add", "README.md")
		}, "working tree is not clean"},
		{"tracked change", "v0.1.1", func(t *testing.T, repo string) {
			mustWriteFile(t, filepath.Join(repo, "README.md"), "modified\n")
		}, "working tree is not clean"},
		{"existing tag", "v0.1.0", nil, "tag already exists: v0.1.0"},
		{"missing traceability", "v0.1.1", func(t *testing.T, repo string) {
			mustWriteFile(t, filepath.Join(repo, "CHANGELOG.md"), "# Changelog\n\n## [v0.1.1] - 2026-10-07\n\n- No evidence link.\n")
			mustRun(t, repo, "git", "add", "CHANGELOG.md")
			mustRun(t, repo, "git", "commit", "-m", "prepare")
		}, "every changelog list item must link"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Only the failing Git wrapper changes the process environment.
			if tc.name != "status failed" {
				t.Parallel()
			}
			repo := copyReleaseRepo(t, template)
			if tc.prepare != nil {
				tc.prepare(t, repo)
			}
			for _, script := range []string{"scripts/release-check.sh", "scripts/release.sh"} {
				args := []string{script, tc.version}
				if script == "scripts/release.sh" {
					args = append(args, "--dry-run")
				}
				want := tc.want
				if script == "scripts/release.sh" {
					switch tc.name {
					case "invalid version":
						want = "version must match vX.Y.Z"
					case "outside repository":
						want = "must run inside a git repository"
					case "existing tag":
						want = "tag v0.1.0 already exists"
					}
				}
				out, err := runCmd(repo, "bash", args...)
				if err == nil || !strings.Contains(out, want) {
					t.Errorf("%s: expected %q, got %v\n%s", script, want, err, out)
				}
				// The publisher must stop before delegating to release-check.sh,
				// which would emit the same diagnostic for a failed status.
				if tc.name == "status failed" && strings.Contains(out, "stopped during: preflight") {
					t.Errorf("publisher delegated a failed status check to readiness: %s", out)
				}
				if _, err := os.Stat(filepath.Join(repo, "dist")); !os.IsNotExist(err) {
					t.Fatalf("startup failure created dist: %v", err)
				}
			}
		})
	}
}

// The readiness seam and build tools are controlled here to prove execution
// order and conflicts arising after readiness, without any remote writes.
func TestReleaseExecution(t *testing.T) {
	t.Setenv("HOMEBREW_FORMULA_PATH", "")

	template := prepareReleaseExecutionRepo(t)
	t.Run("readiness failure stops before execution", func(t *testing.T) {
		t.Parallel()
		repo := copyReleaseRepo(t, template)
		mustWriteFile(t, filepath.Join(repo, "scripts/release-check.sh"), "#!/bin/bash\necho check:$1 >> \"$RELEASE_TEST_LOG\"\necho readiness rejected >&2\nexit 37\n")
		mustRun(t, repo, "git", "add", "scripts/release-check.sh")
		mustRun(t, repo, "git", "commit", "-m", "inject readiness failure")
		cmd, log := releaseExecutionCommand(t, repo, "--dry-run")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatal("expected readiness failure")
		}
		exitErr, ok := err.(*exec.ExitError)
		if !ok || exitErr.ExitCode() != 37 || !strings.Contains(string(out), "readiness rejected") {
			t.Fatalf("readiness failure was not propagated: %v\n%s", err, out)
		}
		if got := mustReadFile(t, log); got != "check:v0.1.1\n" {
			t.Fatalf("unexpected execution after failed readiness: %s", got)
		}
		if _, err := os.Stat(filepath.Join(repo, "dist")); !os.IsNotExist(err) {
			t.Fatalf("readiness failure created dist: %v", err)
		}
	})

	t.Run("real release refuses wrong branch before building", func(t *testing.T) {
		t.Parallel()
		repo := copyReleaseRepo(t, template)
		cmd, log := releaseExecutionCommand(t, repo)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "release must run from main") {
			t.Fatalf("expected branch refusal: %v\n%s", err, out)
		}
		if _, err := os.Stat(log); !os.IsNotExist(err) {
			t.Fatal("wrong branch reached readiness or build")
		}
	})

	t.Run("dry-run permits detached HEAD and builds after readiness", func(t *testing.T) {
		t.Parallel()
		repo := copyReleaseRepo(t, template)
		mustRun(t, repo, "git", "checkout", "--detach")
		cmd, log := releaseExecutionCommand(t, repo, "--dry-run")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "warning: current branch is detached HEAD") || !strings.Contains(string(out), "dry-run: would create and push tag v0.1.1") {
			t.Fatalf("dry-run failed: %v\n%s", err, out)
		}
		if got := mustReadFile(t, log); got != "check:v0.1.1\nbuild:amd64\nbuild:arm64\n" {
			t.Fatalf("unexpected readiness/build order or remote mutation: %s", got)
		}
		if out, err := runCmd(repo, "git", "tag", "--list", "v0.1.1"); err != nil || out != "" {
			t.Fatalf("dry-run created a tag: %v %s", err, out)
		}
		for _, file := range []string{"pocketcastsctl_0.1.1_darwin_amd64.tar.gz", "pocketcastsctl_0.1.1_darwin_arm64.tar.gz", "SHA256SUMS", "homebrew/Formula/pocketcastsctl.rb"} {
			if _, err := os.Stat(filepath.Join(repo, "dist", file)); err != nil {
				t.Fatalf("missing dry-run output %s: %v", file, err)
			}
		}
	})

	for _, dryRun := range []bool{false, true} {
		name := "publish"
		if dryRun {
			name = "dry-run"
		}
		t.Run(name+" rejects a tag created during build", func(t *testing.T) {
			t.Parallel()
			repo := copyReleaseRepo(t, template)
			mustRun(t, repo, "git", "checkout", "-B", "main")
			cmd, log := releaseExecutionCommand(t, repo)
			cmd.Env = append(cmd.Env, "RELEASE_TEST_TAG_RACE=1")
			if dryRun {
				cmd.Args = append(cmd.Args, "--dry-run")
			}
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "error: tag v0.1.1 already exists") || strings.Contains(string(out), "would create") {
				t.Fatalf("late conflict was not rejected: %v\n%s", err, out)
			}
			if got := mustReadFile(t, log); got != "check:v0.1.1\nbuild:amd64\nbuild:arm64\n" {
				t.Fatalf("unexpected execution or remote mutation: %s", got)
			}
		})
	}
}

func TestReleasePublishesToConfiguredTapBranch(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Release Fixture")
	t.Setenv("GIT_AUTHOR_EMAIL", "release@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Release Fixture")
	t.Setenv("GIT_COMMITTER_EMAIL", "release@example.invalid")

	for _, tc := range []struct {
		name                  string
		divergent, failStatus bool
	}{
		{name: "target behind default branch"},
		{name: "target diverged from default branch", divergent: true},
		{name: "status failed before tagging", failStatus: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo := setupReleaseCheckRepo(t)
			mustRun(t, repo, "git", "checkout", "-B", "main")
			mustCopyFile(t, repoRootPath(t, "scripts/release.sh"), filepath.Join(repo, "scripts/release.sh"))
			// The public readiness command and external build/release tools are
			// controlled to exercise publication using only local Git remotes.
			mustWriteFile(t, filepath.Join(repo, "scripts/release-check.sh"), "#!/bin/sh\nexit 0\n")
			mustWriteFile(t, filepath.Join(repo, "CHANGELOG.md"), "# Changelog\n\n## [v0.1.1] - 2026-10-08\n\n- Fixture ([#15](https://github.com/agisilaos/pocketcastsctl/pull/15)).\n")
			mustRun(t, repo, "git", "add", ".")
			mustRun(t, repo, "git", "commit", "-m", "prepare publication fixture")
			projectRemote := t.TempDir()
			mustRun(t, projectRemote, "git", "init", "--bare")
			mustRun(t, repo, "git", "remote", "add", "origin", projectRemote)

			seed := t.TempDir()
			mustRun(t, seed, "git", "init", "-b", "main")
			mustWriteFile(t, filepath.Join(seed, "README.md"), "tap baseline\n")
			mustRun(t, seed, "git", "add", ".")
			mustRun(t, seed, "git", "commit", "-m", "tap baseline")
			mustRun(t, seed, "git", "checkout", "-b", "stable")
			if tc.divergent {
				mustWriteFile(t, filepath.Join(seed, "stable-only.txt"), "keep target branch content\n")
				mustRun(t, seed, "git", "add", ".")
				mustRun(t, seed, "git", "commit", "-m", "stable branch content")
			}
			stableBefore, err := runCmd(seed, "git", "rev-parse", "stable")
			if err != nil {
				t.Fatal(err)
			}
			mustRun(t, seed, "git", "checkout", "main")
			mustWriteFile(t, filepath.Join(seed, "main-only.txt"), "do not publish to stable\n")
			mustRun(t, seed, "git", "add", ".")
			mustRun(t, seed, "git", "commit", "-m", "main branch content")
			mainBefore, err := runCmd(seed, "git", "rev-parse", "main")
			if err != nil {
				t.Fatal(err)
			}
			tapRemote := filepath.Join(t.TempDir(), "tap.git")
			mustRun(t, seed, "git", "clone", "--bare", seed, tapRemote)

			bin := t.TempDir()
			ghLog := filepath.Join(bin, "gh.args")
			mustWriteFile(t, filepath.Join(bin, "gh"), `#!/bin/sh
printf '%s\n' gh "$@" >> "$GH_LOG"
`)
			cmd := exec.Command("bash", "scripts/release.sh", "v0.1.1")
			cmd.Dir = repo
			cmd.Env = append(cmd.Environ(),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"GH_LOG="+ghLog,
				"GITHUB_REPO=example/release-fixture",
				"HOMEBREW_TAP_URL="+tapRemote,
				"HOMEBREW_TAP_BRANCH=stable",
				"HOMEBREW_FORMULA_PATH=Formula/pocketcastsctl.rb",
			)
			if tc.failStatus {
				cmd.Env = append(cmd.Env,
					"TMPDIR="+t.TempDir(),
					"REAL_GIT="+writeStatusFailingGit(t, bin),
					"FAIL_STATUS=late",
				)
			}
			out, err := cmd.CombinedOutput()
			if tc.failStatus {
				if err == nil || !strings.Contains(string(out), "cannot determine working tree status") {
					t.Errorf("expected final status failure: %v\n%s", err, out)
				}
				if tags, err := runCmd(repo, "git", "tag", "--list", "v0.1.1"); err != nil || tags != "" {
					t.Fatalf("unexpected tag after status failure: %q, %v", tags, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("release to configured tap branch failed: %v\n%s", err, out)
			}
			head, err := runCmd(repo, "git", "rev-parse", "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			if tag, err := runCmd(projectRemote, "git", "rev-parse", "refs/tags/v0.1.1^{commit}"); err != nil || tag != head {
				t.Fatalf("remote tag points to %q, want %q (error %v)", tag, head, err)
			}
			assertReleaseRequest(t, ghLog)
			if parent, err := runCmd(tapRemote, "git", "rev-parse", "stable^"); err != nil || parent != stableBefore {
				t.Fatalf("release must append its formula commit directly to the target branch: parent=%q want=%q err=%v", parent, stableBefore, err)
			}
			if after, err := runCmd(tapRemote, "git", "rev-parse", "main"); err != nil || after != mainBefore {
				t.Fatalf("release changed the default tap branch: before=%q after=%q err=%v", mainBefore, after, err)
			}
			if formula, err := runCmd(tapRemote, "git", "show", "stable:Formula/pocketcastsctl.rb"); err != nil || !strings.Contains(formula, `version '0.1.1'`) {
				t.Fatalf("configured tap branch lacks the released formula: %v\n%s", err, formula)
			}
			if _, err := runCmd(tapRemote, "git", "cat-file", "-e", "stable:main-only.txt"); err == nil {
				t.Fatal("release brought unrelated default-branch content into the target branch")
			}
		})
	}
}

func assertReleaseRequest(t *testing.T, log string) {
	t.Helper()
	args := strings.Split(strings.TrimSuffix(mustReadFile(t, log), "\n"), "\n")
	if len(args) < 4 || !slices.Equal(args[:4], []string{"gh", "release", "create", "v0.1.1"}) {
		t.Fatalf("expected one gh release create v0.1.1, got %q", args)
	}
	assets := args[4:]
	for _, option := range []struct{ name, value string }{
		{"--repo", "example/release-fixture"},
		{"--title", "v0.1.1"},
		{"--notes-file", "dist/NOTES.md"},
	} {
		i := slices.Index(assets, option.name)
		if i < 0 || i+1 >= len(assets) || assets[i+1] != option.value {
			t.Fatalf("expected %s %s in %q", option.name, option.value, assets)
		}
		assets = slices.Delete(assets, i, i+2)
	}
	slices.Sort(assets)
	want := []string{"dist/SHA256SUMS", "dist/pocketcastsctl_0.1.1_darwin_amd64.tar.gz", "dist/pocketcastsctl_0.1.1_darwin_arm64.tar.gz"}
	if !slices.Equal(assets, want) {
		t.Fatalf("release assets = %q, want %q", assets, want)
	}
}

func prepareReleaseExecutionRepo(t *testing.T) string {
	t.Helper()
	repo := setupReleaseCheckRepo(t)
	mustRun(t, repo, "git", "checkout", "-B", "release-fixture")
	mustCopyFile(t, repoRootPath(t, "scripts/release.sh"), filepath.Join(repo, "scripts/release.sh"))
	mustWriteFile(t, filepath.Join(repo, "CHANGELOG.md"), "# Changelog\n\n## [v0.1.1] - 2026-10-07\n\n- Fixture ([#15](https://github.com/agisilaos/pocketcastsctl/pull/15)).\n")
	mustWriteFile(t, filepath.Join(repo, "scripts/release-check.sh"), "#!/usr/bin/env bash\nprintf 'check:%s\\n' \"$1\" >> \"$RELEASE_TEST_LOG\"\n")
	mustRun(t, repo, "git", "add", ".")
	mustRun(t, repo, "git", "commit", "-m", "execution fixture")
	return repo
}

func releaseExecutionCommand(t *testing.T, repo string, flags ...string) (*exec.Cmd, string) {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "commands.log")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(bin, "go"), `#!/usr/bin/env bash
set -euo pipefail
if [[ "$1" != build ]]; then exec "$RELEASE_TEST_GO" "$@"; fi
printf 'build:%s\n' "$GOARCH" >> "$RELEASE_TEST_LOG"
"$RELEASE_TEST_GO" "$@"
if [[ "$RELEASE_TEST_TAG_RACE" == 1 && "$GOARCH" == arm64 ]]; then
  "$RELEASE_TEST_GIT" tag v0.1.1
fi
`)
	mustWriteFile(t, filepath.Join(bin, "git"), `#!/usr/bin/env bash
set -euo pipefail
case "$1" in
  push|clone|commit|add) echo "unexpected git mutation: $*" >> "$RELEASE_TEST_LOG"; exit 99 ;;
  tag) if [[ "${2:-}" != --list ]]; then echo "unexpected tag mutation: $*" >> "$RELEASE_TEST_LOG"; exit 99; fi ;;
esac
exec "$RELEASE_TEST_GIT" "$@"
`)
	mustWriteFile(t, filepath.Join(bin, "gh"), "#!/usr/bin/env bash\necho \"unexpected gh: $*\" >> \"$RELEASE_TEST_LOG\"\nexit 99\n")

	cmd := exec.Command("bash", "scripts/release.sh", "v0.1.1")
	cmd.Args = append(cmd.Args, flags...)
	cmd.Dir = repo
	cmd.Env = append(cmd.Environ(),
		"RELEASE_TEST_GIT="+git,
		"RELEASE_TEST_GO="+realGo,
		"RELEASE_TEST_LOG="+log,
		"RELEASE_TEST_TAG_RACE=0",
		"GITHUB_REPO=example/release-fixture",
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
	return cmd, log
}
