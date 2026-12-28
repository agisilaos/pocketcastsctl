package scripts_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setupDocsNavigationRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	for _, pattern := range []string{"docs*.py", "docs-check.sh", "cli-shared/*.py", "changelog-context.sh", "changelog-section.py"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			mustCopyFile(t, file, filepath.Join(repo, "scripts", file))
		}
	}
	for _, file := range []string{"CHANGELOG.md", "Makefile"} {
		mustCopyFile(t, "../"+file, filepath.Join(repo, file))
	}
	mustWriteFile(t, filepath.Join(repo, "RELEASING.md"), "# Release\n")
	mustWriteFile(t, filepath.Join(repo, "scripts/check-help.sh"), "#!/bin/sh\nexit 0\n")
	mustWriteFile(t, filepath.Join(repo, "extra/notes.md"), "# Notes\n")
	return repo
}

func TestDocsNavigation(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("docs-check.sh requires macOS")
	}
	const readme = `# Example
## Install
## Usage
<a name="queue-safety"></a>
<a name="shell-completion"></a>
<a name="api-authentication"></a>
<a name="har-diagnostics"></a>
## Release
make changelog-context VERSION=vX.Y.Z
make release-check VERSION=vX.Y.Z
make release-dry-run VERSION=vX.Y.Z
make release VERSION=vX.Y.Z
scripts/changelog-context.sh scripts/release-check.sh scripts/release.sh RELEASING.md
## Docs
[Guide](docs/guide.md#choose-an-episode)
`
	const guide = "# Choose an episode!\n## Play\n## Play\n[Second](#play-1) [Back](../README.md#queue-safety)\n"
	for _, file := range []string{"README.md", "CHANGELOG.md", "RELEASING.md"} {
		t.Run("missing "+file, func(t *testing.T) {
			repo := setupDocsNavigationRepo(t)
			mustWriteFile(t, filepath.Join(repo, "README.md"), readme)
			mustWriteFile(t, filepath.Join(repo, "docs/guide.md"), guide)
			if err := os.Remove(filepath.Join(repo, file)); err != nil {
				t.Fatal(err)
			}
			out, err := runCmd(repo, "bash", "scripts/docs-check.sh")
			if err == nil || !strings.Contains(out, file+" not found") {
				t.Fatalf("missing %s: got %v\n%s", file, err, out)
			}
		})
	}
	for _, tc := range []struct{ name, extra, want string }{
		{"valid", "[remote](https://example.invalid/#absent)\n`[sample](#absent)`\n~~~\n[example](#absent)\n~~~\n", ""},
		{"deleted guide", "[missing](deleted.md)", "deleted.md"},
		{"broken asset", "![demo](missing.gif)", "missing.gif"},
		{"same page", "[jump](#unknown)", "#unknown"},
		{"cross page", "[jump](../README.md#unknown)", "../README.md#unknown"},
		{"reference", "[jump][id]\n[id]: ../README.md#missing", "../README.md#missing"},
		{"example heading", "~~~\n## Example\n~~~\n[jump](#example)", "#example"},
		{"valid outside guides", "[jump](../extra/notes.md#notes)", ""},
		{"case mismatch", "[jump](../readme.md#docs)", "../readme.md#docs"},
		{"outside guides", "[jump](../extra/notes.md#absent)", "../extra/notes.md#absent"},
		{"explicit and heading", `<a name="example"></a>
## Example
[jump](#example-1)`, "#example-1"},
		{"legacy bookmark", "", "shell-completion"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := setupDocsNavigationRepo(t)
			page := readme
			if tc.name == "legacy bookmark" {
				page = strings.Replace(page, `<a name="shell-completion"></a>`, "", 1)
			}
			mustWriteFile(t, filepath.Join(repo, "README.md"), page)
			mustWriteFile(t, filepath.Join(repo, "docs/guide.md"), guide+tc.extra+"\n")
			out, err := runCmd(repo, "bash", "scripts/docs-check.sh")
			if (err == nil) != (tc.want == "") || !strings.Contains(out, tc.want) {
				t.Fatalf("expected diagnostic %q, got %v\n%s", tc.want, err, out)
			}
		})
	}
}
