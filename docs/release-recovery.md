# Recovering an interrupted release

Preserve the phase report, retained tap checkout and original files in
`dist/`. Rebuilding can change timestamps and checksums. If publication
started or its outcome is uncertain, stop before retrying any write.

Set `version` to the intended tag and compare the reported commit with
the local and remote tags. Inspect the GitHub release and assets.

```bash
git rev-parse "refs/tags/$version^{commit}"
git ls-remote origin "refs/tags/$version" "refs/tags/$version^{}"
gh release view "$version" --repo agisilaos/pocketcastsctl --json url,assets
(cd dist && shasum -a 256 -c SHA256SUMS)
```

Check both published archives against the original checksums, compare the
release notes with `dist/NOTES.md` and inspect the configured tap branch
and formula against the retained formula. The default tap is
`agisilaos/homebrew-tap` on `main`, at `Formula/pocketcastsctl.rb`.

If any commit, asset or checksum conflicts, investigate before proceeding.
Never force a tag or overwrite an existing asset to bypass a mismatch.
After confirming authorization, complete only the missing publication
step using the original artifacts. Recheck remote state before resuming.
