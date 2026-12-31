package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	scriptspkg "pocketcastsctl/scripts"
)

func TestMain(m *testing.M) {
	// Git hooks can point fixture commands at the caller's repository or index.
	// Clear repository-local settings before any parallel subtests start.
	keys, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		panic("git rev-parse --local-env-vars: " + err.Error())
	}
	// A nested release check must never write to the caller's build directory.
	for _, key := range append(strings.Fields(string(keys)), "POCKETCASTSCTL_RELEASE_CHECK_OUT_DIR") {
		if err := os.Unsetenv(key); err != nil {
			panic(err)
		}
	}
	m.Run()
}

func TestScriptFixturesIgnoreCallerIndex(t *testing.T) {
	// Run through TestMain again with an index the fixture cannot write.
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "missing", "index"))
	out, err := runCmd(".", os.Args[0], "-test.v", "-test.run=^TestDefaultMakeStillBuildsCLI$")
	if err != nil || !strings.Contains(out, "--- PASS: TestDefaultMakeStillBuildsCLI ") {
		t.Fatalf("build fixture with caller index: %v\n%s", err, out)
	}
}

func TestReleaseFixturePreservesCallerBinary(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("release-check.sh requires Darwin")
	}

	dir := t.TempDir()
	binary := filepath.Join(dir, "pocketcastsctl")
	checked := mustReadFile(t, os.Args[0])
	mustWriteFile(t, binary, checked)
	t.Setenv("POCKETCASTSCTL_RELEASE_CHECK_OUT_DIR", dir)
	out := mustRun(t, ".", os.Args[0], "-test.v", "-test.run=^TestReleaseCheckModes$")
	if !strings.Contains(out, "--- PASS: TestReleaseCheckModes ") {
		t.Fatalf("release check fixture did not run:\n%s", out)
	}
	if mustReadFile(t, binary) != checked {
		t.Fatal("release fixture overwrote the caller's checked binary")
	}
}

func TestReleaseCheckModes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("release-check.sh requires Darwin")
	}

	template := setupReleaseCheckRepo(t)
	t.Run("release mode rejects an existing tag", func(t *testing.T) {
		repo := copyReleaseRepo(t, template)
		out, err := runCmd(repo, "bash", "scripts/release-check.sh", "v0.1.0")
		if err == nil {
			t.Fatalf("expected failure when release tag exists")
		}
		if !strings.Contains(out, "tag already exists: v0.1.0") {
			t.Fatalf("unexpected output: %s", out)
		}
	})

	t.Run("CI mode accepts the changelog version when its tag exists", func(t *testing.T) {
		repo := copyReleaseRepo(t, template)
		out, err := runCmd(repo, "bash", "scripts/release-check.sh", "--ci")
		if err != nil {
			t.Fatalf("CI mode failed: %v\n%s", err, out)
		}
		if strings.Contains(out, "tag already exists") {
			t.Fatalf("CI mode unexpectedly enforced release tag uniqueness: %s", out)
		}
		if !strings.Contains(out, "[release-check] ok") || !strings.Contains(out, "version: v0.1.0") {
			t.Fatalf("CI mode did not validate the changelog version: %s", out)
		}
	})
}

func TestReleaseCheckPrivateUmask(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("release-check.sh requires Darwin")
	}
	// A umask is process-wide. Exercise the release checks in a child so
	// concurrent file creation in this test binary keeps its usual mode.
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := runCmd(".", "sh", "-c", `umask 077; exec "$1" -test.v -test.run '^TestReleaseCheckModes$'`, "sh", binary)
	if err != nil || !strings.Contains(out, "--- PASS: TestReleaseCheckModes ") {
		t.Fatalf("release check with private umask: %v\n%s", err, out)
	}
}

func TestChangelogTraceability(t *testing.T) {
	repo := t.TempDir()
	mustCopyFile(t, repoRootPath(t, "scripts/cli-shared/changelog-section.py"), filepath.Join(repo, "scripts/cli-shared/changelog-section.py"))
	mustCopyFile(t, repoRootPath(t, "scripts/changelog-section.py"), filepath.Join(repo, "scripts/changelog-section.py"))
	mustWriteFile(t, filepath.Join(repo, "CHANGELOG.md"), "# Changelog\n\n## [v1.2.3] - 2026-08-26\n\n- Improved queue selection.\n")

	out, err := runCmd(repo, "python3", "scripts/changelog-section.py", "--version", "v1.2.3", "--validate", "--require-traceability")
	if err == nil {
		t.Fatal("expected missing traceability to fail")
	}
	if !strings.Contains(out, "every changelog list item must link") {
		t.Fatalf("unexpected output: %s", out)
	}

	mustWriteFile(t, filepath.Join(repo, "CHANGELOG.md"), "# Changelog\n\n## [v1.2.3] - 2026-08-26\n\n- Improved queue selection ([#14](https://github.com/agisilaos/pocketcastsctl/pull/14)).\n")
	out, err = runCmd(repo, "python3", "scripts/changelog-section.py", "--version", "v1.2.3", "--validate", "--require-traceability")
	if err != nil {
		t.Fatalf("traceable changelog failed: %v\n%s", err, out)
	}
}

func TestReleaseDefaultsToHTTPSHomebrewTapRemote(t *testing.T) {
	releaseScript := mustReadFile(t, repoRootPath(t, "scripts/cli-shared/release.sh"))

	if !strings.Contains(releaseScript, `tap_url="${HOMEBREW_TAP_URL:-https://github.com/${tap_repo}.git}"`) {
		t.Fatal("release.sh must default the Homebrew tap URL to HTTPS and allow an override")
	}
	if strings.Contains(releaseScript, "git@github.com:${tap_repo}.git") {
		t.Fatal("release.sh must not require SSH access to clone the Homebrew tap")
	}
}

func TestHelpSnapshots(t *testing.T) {
	t.Run("wrapper rejects symlinks", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		mustCopyFile(t, repoRootPath(t, "scripts/check-help.sh"), filepath.Join(repo, "scripts/check-help.sh"))
		root := filepath.Join(repo, "docs/help/root.txt")
		target := filepath.Join(repo, "original")
		if err := os.Rename(root, target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, root); err != nil {
			t.Fatal(err)
		}
		out, err := runCmd(repo, "bash", "scripts/check-help.sh")
		if err == nil || !strings.Contains(out, "help snapshot is a symlink") {
			t.Fatalf("expected symlink rejection, got %v and %q", err, out)
		}
	})

	t.Run("check and deterministic update", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		mustRun(t, repo, "bash", "scripts/update-help.sh", "--check")
		for i := 0; i < 2; i++ {
			mustRun(t, repo, "bash", "scripts/update-help.sh")
			for file, want := range map[string]string{"root.txt": "HELP ROOT\n", "setup.txt": "HELP SETUP\n"} {
				if got := mustReadFile(t, filepath.Join(repo, "docs/help", file)); got != want {
					t.Fatalf("%s = %q, want %q", file, got, want)
				}
			}
		}
		mustRun(t, repo, "bash", "scripts/update-help.sh", "--check")
	})

	for _, file := range []string{"root.txt", "setup.txt"} {
		t.Run("stale "+file, func(t *testing.T) {
			t.Parallel()
			repo := setupHelpSnapshotsRepo(t)
			path := filepath.Join(repo, "docs/help", file)
			mustWriteFile(t, path, "OLD HELP\n")
			out, err := runCmd(repo, "bash", "scripts/update-help.sh", "--check")
			if err == nil || !strings.Contains(out, "help output drift detected in "+file) {
				t.Fatalf("expected drift failure: %v\n%s", err, out)
			}
			if got := mustReadFile(t, path); got != "OLD HELP\n" {
				t.Fatalf("check changed snapshot: %q", got)
			}
			mustRun(t, repo, "bash", "scripts/update-help.sh")
			mustRun(t, repo, "bash", "scripts/update-help.sh", "--check")
		})
		t.Run("missing "+file, func(t *testing.T) {
			t.Parallel()
			repo := setupHelpSnapshotsRepo(t)
			path := filepath.Join(repo, "docs/help", file)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			out, err := runCmd(repo, "bash", "scripts/update-help.sh", "--check")
			if err == nil || !strings.Contains(out, "help output drift detected in "+file) {
				t.Fatalf("expected missing snapshot failure: %v\n%s", err, out)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("check created missing snapshot: %v", err)
			}
			mustRun(t, repo, "bash", "scripts/update-help.sh")
			mustRun(t, repo, "bash", "scripts/update-help.sh", "--check")
		})
	}

	t.Run("registry owns new commands", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		registry := filepath.Join(repo, "scripts/help-snapshots.txt")
		mustWriteFile(t, registry, mustReadFile(t, registry)+"extra.txt\thelp extra\n")
		mustRun(t, repo, "bash", "scripts/update-help.sh")
		if got := mustReadFile(t, filepath.Join(repo, "docs/help/extra.txt")); got != "HELP EXTRA\n" {
			t.Fatalf("new registry entry not generated: %q", got)
		}
		mustRun(t, repo, "bash", "scripts/update-help.sh", "--check")
	})

	t.Run("registered symlink", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		scratch := filepath.Join(repo, "snapshots")
		target := filepath.Join(repo, "notes.txt")
		mustWriteFile(t, target, "KEEP THIS FILE\n")
		mustWriteFile(t, filepath.Join(scratch, "root.txt"), "OLD HELP\n")
		link := filepath.Join(scratch, "setup.txt")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		for _, mode := range [][]string{{"--check"}, {}} {
			args := append([]string{"scripts/update-help.sh", "--out-dir", scratch}, mode...)
			out, err := runCmd(repo, "bash", args...)
			if err == nil || !strings.Contains(out, "help snapshot is a symlink:") {
				t.Errorf("expected a symlink error for %v: %v\n%s", mode, err, out)
			}
			if got := mustReadFile(t, target); got != "KEEP THIS FILE\n" {
				t.Errorf("symlink target changed: %q", got)
			}
			if got := mustReadFile(t, filepath.Join(scratch, "root.txt")); got != "OLD HELP\n" {
				t.Errorf("earlier snapshot changed: %q", got)
			}
		}
	})

	for _, file := range []string{"extra.txt", ".hidden"} {
		t.Run("unregistered "+file, func(t *testing.T) {
			t.Parallel()
			repo := setupHelpSnapshotsRepo(t)
			path := filepath.Join(repo, "docs/help", file)
			mustWriteFile(t, path, "EXTRA\n")
			for _, args := range [][]string{{"--check"}, {}} {
				out, err := runCmd(repo, "bash", append([]string{"scripts/update-help.sh"}, args...)...)
				if err == nil || !strings.Contains(out, "unregistered help snapshot") {
					t.Fatalf("expected extra snapshot failure: %v\n%s", err, out)
				}
			}
			if got := mustReadFile(t, path); got != "EXTRA\n" {
				t.Fatalf("update removed unregistered snapshot: %q", got)
			}
		})
	}

	for name, tc := range map[string]struct{ registry, want string }{
		"non-help command":   {"root.txt\thelp\nsetup.txt\tversion\n", "invalid help snapshot command"},
		"help flag":          {"root.txt\thelp\nsetup.txt\thelp --setup\n", "invalid help snapshot command"},
		"same command":       {"root.txt\thelp\nsetup.txt\thelp\n", "duplicate help snapshot command"},
		"case collision":     {"root.txt\thelp\nsetup.txt\thelp setup\nRoot.txt\thelp extra\n", "duplicate help snapshot filename"},
		"empty":              {"# no entries\n", "error:"},
		"missing separator":  {"root.txt help\n", "error:"},
		"missing command":    {"root.txt\t\n", "error:"},
		"unsafe filename":    {"../root.txt\thelp\n", "error:"},
		"duplicate filename": {"root.txt\thelp\nsetup.txt\thelp setup\nroot.txt\thelp setup\n", "duplicate help snapshot"},
	} {
		t.Run("invalid registry "+name, func(t *testing.T) {
			t.Parallel()
			repo := setupHelpSnapshotsRepo(t)
			mustWriteFile(t, filepath.Join(repo, "scripts/help-snapshots.txt"), tc.registry)
			root := filepath.Join(repo, "docs/help/root.txt")
			setup := filepath.Join(repo, "docs/help/setup.txt")
			mustWriteFile(t, root, "original root\n")
			mustWriteFile(t, setup, "original setup\n")
			for _, args := range [][]string{{"--check"}, {}} {
				out, err := runCmd(repo, "bash", append([]string{"scripts/update-help.sh"}, args...)...)
				if err == nil || !strings.Contains(out, tc.want) {
					t.Fatalf("expected %q for %v, got %v\n%s", tc.want, args, err, out)
				}
				if got := mustReadFile(t, root); got != "original root\n" {
					t.Fatalf("invalid registry changed root snapshot with %v: %q", args, got)
				}
				if got := mustReadFile(t, setup); got != "original setup\n" {
					t.Fatalf("invalid registry changed setup snapshot with %v: %q", args, got)
				}
			}
		})
	}

	t.Run("failed generation preserves snapshots", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		mustWriteFile(t, filepath.Join(repo, "scripts/help-snapshots.txt"), "root.txt\thelp\nsetup.txt\thelp invalid\n")
		mustWriteFile(t, filepath.Join(repo, "docs/help/root.txt"), "OLD HELP\n")
		if out, err := runCmd(repo, "bash", "scripts/update-help.sh"); err == nil {
			t.Fatalf("expected generation failure: %s", out)
		}
		if got := mustReadFile(t, filepath.Join(repo, "docs/help/root.txt")); got != "OLD HELP\n" {
			t.Fatalf("failed generation changed snapshot: %q", got)
		}
	})

	t.Run("reject output mistakes", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		if err := os.Symlink(filepath.Join(repo, "docs/help"), filepath.Join(repo, "linked")); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"linked/", "--check", "go.mod"} {
			out, err := runCmd(repo, "bash", "scripts/update-help.sh", "--out-dir", path)
			if err == nil || !strings.Contains(out, "error:") {
				t.Errorf("path %q: %v %s", path, err, out)
			}
		}
	})

	t.Run("all stale entries", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		for _, f := range []string{"root.txt", "setup.txt"} {
			mustWriteFile(t, filepath.Join(repo, "docs/help", f), "old\n")
		}
		out, err := runCmd(repo, "bash", "scripts/update-help.sh", "--check")
		if err == nil || !strings.Contains(out, "drift detected in root.txt") || !strings.Contains(out, "drift detected in setup.txt") || strings.Count(out, "run: scripts/update-help.sh") != 1 {
			t.Fatalf("%v %s", err, out)
		}
	})

	t.Run("empty help preserves snapshots", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		mustWriteFile(t, filepath.Join(repo, "scripts/help-snapshots.txt"), "root.txt\thelp\nsetup.txt\thelp silent\n")
		out, err := runCmd(repo, "bash", "scripts/update-help.sh")
		if err == nil || !strings.Contains(out, "setup.txt") || mustReadFile(t, filepath.Join(repo, "docs/help/setup.txt")) != "HELP SETUP\n" {
			t.Fatalf("%v %s", err, out)
		}
	})

	t.Run("both streams and wrapper drift", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		mustCopyFile(t, repoRootPath(t, "scripts/check-help.sh"), filepath.Join(repo, "scripts/check-help.sh"))
		mustWriteFile(t, filepath.Join(repo, "scripts/help-snapshots.txt"), "root.txt\thelp\nsetup.txt\thelp warning\n")
		mustRun(t, repo, "bash", "scripts/update-help.sh")
		if got := mustReadFile(t, filepath.Join(repo, "docs/help/setup.txt")); got != "HELP\nwarning\n" {
			t.Fatalf("combined capture %q", got)
		}
		mustWriteFile(t, filepath.Join(repo, "docs/help/root.txt"), "OLD\n")
		out, err := runCmd(repo, "bash", "scripts/check-help.sh")
		if err == nil || !strings.Contains(out, "-OLD") || !strings.Contains(out, "run: scripts/update-help.sh") {
			t.Fatalf("%v %s", err, out)
		}
	})

	t.Run("scratch output directory", func(t *testing.T) {
		t.Parallel()
		repo := setupHelpSnapshotsRepo(t)
		mustRun(t, repo, "bash", "scripts/update-help.sh", "--out-dir", "scratch help")
		mustRun(t, repo, "bash", "scripts/update-help.sh", "--check", "--out-dir", "scratch help")
		if got := mustReadFile(t, filepath.Join(repo, "scratch help/root.txt")); got != "HELP ROOT\n" {
			t.Fatalf("unexpected scratch snapshot: %q", got)
		}
	})
}

// Copy the entire fixture so each case owns its Git index and refs.
// Preserve exact helper modes even when the caller uses a private umask.
func copyReleaseRepo(t *testing.T, template string) string {
	t.Helper()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if !tryCloneFixture(template, repo) {
		mustRun(t, dir, "cp", "-Rp", template, repo)
	}
	return repo
}

func setupReleaseCheckRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	for _, name := range []string{"Makefile", "scripts/verify.sh", "scripts/release-config.sh", "scripts/release-check.sh", "scripts/changelog-section.py", "scripts/cli-tooling-manifest.json"} {
		mustCopyFile(t, repoRootPath(t, name), filepath.Join(repo, name))
	}
	if err := os.Chmod(filepath.Join(repo, "scripts/cli-tooling-manifest.json"), 0644); err != nil {
		t.Fatal(err)
	}
	// The integrity check compares exact helper modes. A private umask
	// can strip permissions while creating the fixture, even with os.CopyFS.
	shared := repoRootPath(t, "scripts/cli-shared")
	helpers, err := os.ReadDir(shared)
	if err != nil {
		t.Fatal(err)
	}
	for _, helper := range helpers {
		info, err := helper.Info()
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(repo, "scripts/cli-shared", helper.Name())
		mustCopyFile(t, filepath.Join(shared, helper.Name()), dst)
		if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
	mustWriteFile(t, filepath.Join(repo, "go.mod"), "module example.com/releasecheck\n\ngo 1.27.5\n")
	mustWriteFile(t, filepath.Join(repo, ".gitignore"), "/dist/\n")
	mustWriteFile(t, filepath.Join(repo, "cmd/pocketcastsctl/main.go"), `package main

import (
	"fmt"
	"os"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Printf("pocketcastsctl %s (%s) %s\n", version, commit, date)
	}
}
`)
	mustRun(t, repo, "gofmt", "-w", "cmd")
	mustWriteFile(t, filepath.Join(repo, "internal/fixture/fixture.go"), "package fixture\n")
	mustWriteFile(t, filepath.Join(repo, "scripts/fixture.go"), "package scripts\n")
	mustWriteFile(t, filepath.Join(repo, "scripts/docs-check.sh"), "#!/usr/bin/env bash\nset -euo pipefail\n")
	mustWriteFile(t, filepath.Join(repo, "README.md"), "fixture\n")
	mustWriteFile(t, filepath.Join(repo, "CHANGELOG.md"), "# Changelog\n\n## [v0.1.0] - 2026-01-01\n\n- Initial release.\n")
	mustRun(t, repo, "git", "init")
	mustRun(t, repo, "git", "config", "user.name", "Codex")
	mustRun(t, repo, "git", "config", "user.email", "codex@example.com")
	mustRun(t, repo, "git", "config", "commit.gpgsign", "false")
	mustRun(t, repo, "git", "add", ".")
	mustRun(t, repo, "git", "commit", "-m", "init")
	mustRun(t, repo, "git", "tag", "v0.1.0")
	return repo
}

func setupHelpSnapshotsRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	for _, path := range []string{"scripts/update-help.sh", "scripts/help-snapshots.txt"} {
		mustCopyFile(t, repoRootPath(t, path), filepath.Join(repo, path))
	}
	mustWriteFile(t, filepath.Join(repo, "go.mod"), "module example.com/helpdrift\n\ngo 1.24\n")
	mustWriteFile(t, filepath.Join(repo, "cmd/pocketcastsctl/main.go"), `package main

import (
	"fmt"
	"os"
)

func main() {
	switch {
	case len(os.Args) == 2 && os.Args[1] == "help":
		fmt.Println("HELP ROOT")
	case len(os.Args) == 3 && os.Args[1] == "help" && os.Args[2] == "setup":
		fmt.Println("HELP SETUP")
	case len(os.Args) == 3 && os.Args[1] == "help" && os.Args[2] == "extra":
		fmt.Println("HELP EXTRA")
	case len(os.Args) == 3 && os.Args[2] == "silent":
		return
	case len(os.Args) == 3 && os.Args[2] == "warning":
		fmt.Println("HELP")
		fmt.Fprintln(os.Stderr,"warning")
	default:
		fmt.Fprintln(os.Stderr, "invalid command")
		os.Exit(2)
	}
}
`)
	mustWriteFile(t, filepath.Join(repo, "docs/help/root.txt"), "HELP ROOT\n")
	mustWriteFile(t, filepath.Join(repo, "docs/help/setup.txt"), "HELP SETUP\n")
	return repo
}

func runCmd(dir string, name string, args ...string) (string, error) {
	return scriptspkg.RunCommand(dir, name, args...)
}

func mustRun(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	out, err := runCmd(dir, name, args...)
	if err != nil {
		t.Fatalf("%s %v failed: %v\n%s", name, args, err, out)
	}
	return out
}

func mustCopyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	mustWriteFile(t, dst, string(b))
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func repoRootPath(t *testing.T, rel string) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller failed")
	}
	root := filepath.Dir(filepath.Dir(thisFile))
	return filepath.Join(root, rel)
}
