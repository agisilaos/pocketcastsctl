#!/usr/bin/env python3
"""Check local Markdown fragments after the shared file/link checks pass."""

from __future__ import annotations

import re
import runpy
import sys
from pathlib import Path
from urllib.parse import unquote, urlsplit

# Use the same code-fence, inline link and reference rules as the pinned checker.
shared = runpy.run_path(str(Path(__file__).parent / "cli-shared/docs-contract-check.py"))
BOOKMARKS = {"queue-safety", "shell-completion", "api-authentication", "har-diagnostics"}


def anchors(lines, source):
    """GitHub-style slugs for the hash headings used in this repository."""
    result = set()
    explicit = set()
    for number, line in lines:
        explicit.update(re.findall(r'<a\s+(?:name|id)=["\']([^"\']+)["\']', line, re.I))
        # Inline code contributes its text to a heading, but cannot contain links.
        match = re.match(r"^ {0,3}#{1,6}\s+(.+)", source[number - 1])
        if not match:
            continue
        title = re.sub(r"\[([^]]+)\]\([^)]+\)", r"\1", match.group(1))
        base = re.sub(r"[^\w -]", "", title.strip().lower()).replace(" ", "-")
        slug = base
        suffix = 0
        while slug in result:
            suffix += 1
            slug = f"{base}-{suffix}"
        result.add(slug)
    return result | explicit


def main():
    root = Path.cwd()
    pages = sorted(root.glob("*.md")) + sorted((root / "docs").rglob("*.md"))
    index = {}
    links = []
    for page in pages:
        text = page.read_text(encoding="utf-8")
        lines = shared["visible_lines"](text)
        index[page] = anchors(lines, text.splitlines())
        for number, line in lines:
            targets = shared["INLINE_LINK_RE"].findall(line)
            # Check reference destinations once at their definition.
            definition = shared["DEFINITION_RE"].match(line)
            if definition:
                targets.append(definition.group(2))
            for target in targets:
                link = urlsplit(target.strip("<>"))
                if not link.fragment or link.scheme or link.netloc:
                    continue
                dest = (page.parent / unquote(link.path)).resolve() if link.path else page
                links.append((page, number, target, dest, unquote(link.fragment)))

    errors = []
    for page, number, target, dest, fragment in links:
        if dest not in index:
            if dest.suffix.lower() != ".md":
                continue
            # The shared gate checks existence and containment. Also require exact
            # spelling on case-insensitive Macs, including parent directories.
            current = root
            for part in dest.relative_to(root).parts:
                if current / part not in current.iterdir():
                    break
                current = current / part
            if current != dest or not dest.is_file():
                errors.append(f"{page.relative_to(root)}:{number}: invalid Markdown path: {target}")
                continue
            text = dest.read_text(encoding="utf-8")
            index[dest] = anchors(shared["visible_lines"](text), text.splitlines())
        if fragment not in index[dest]:
            errors.append(f"{page.relative_to(root)}:{number}: missing anchor: {target}")
    for bookmark in sorted(BOOKMARKS - index[root / "README.md"]):
        errors.append(f"README.md: missing legacy bookmark #{bookmark}")
    for error in errors:
        print(f"error: {error}", file=sys.stderr)
    return int(bool(errors))


if __name__ == "__main__":
    sys.exit(main())
