#!/usr/bin/env python3
"""Fail if a relative Markdown link points at a path that does not exist.

Why this exists: `README.md` is not part of `docs/`, so `docs-site/src/docs.test.ts` — which holds
`docs/` to the sidebar, the slug links, the anchors and the headings — reads none of it. Yet the
README is the file a reader on github.com lands on first, and it is nothing but links into `docs/`,
`chart/values.yaml` and `docs-site/README.md`. A renamed doc strands those links silently: GitHub
answers with its 404 and the docs site never notices. This is the repo-hygiene guard for that class
of typo, and it covers every Markdown file in the tree, README included.

Vendored from [ainsel-project/ainsel](https://github.com/ainsel-project/ainsel) `scripts/check-doc-links.py`
(copied at `ainsel@22e658b`, main — re-diff against upstream before changing it here), copied rather than
improvised for the same reason `docs-site/src/design/` is copied: the sibling repo already paid for
the edge cases, and a checker shared between the two repos fails the same way on the same class of
mistake. Division of labour with `docs-site`: that suite is the *site's* contract (sidebar, slugs,
anchors, headings, offline), this one is the *file tree's* contract (does the path exist), and only
this one looks at files outside `docs/`.

Anchor scope, stated plainly: fragments are never resolved here — every target is checked to file
existence only. For `docs/` targets that is a deliberate non-duplication: in-page heading coverage is
`docs-site`'s rule 4. For anchors in files `docs-site` never reads (a `README.md#section` cross-link),
that leaves the known false-negative below — accepted, not overlooked.

What counts as a link: inline Markdown links `[text](target)`, images included. Links inside fenced
code blocks and inline code spans are ignored — the docs quote regexes and example Markdown whose
brackets are not links. Reference-style links (`[text][ref]` plus a `[ref]: target` definition) are
not used in this repo and are not resolved.

What a relative target must resolve to (any one of the three passes):
  1. the exact path                       — docs/setup.md
  2. <target>/README.md (or the dir)      — docs/
  3. <target>.md                          — docsify extensionless links,
                                            e.g. `live-board` in docs/_sidebar.md
Rule 3 is what lets `docs/_sidebar.md` be checked instead of waived: the docs site renders
extensionless links fine, and a checker without the rule would leave the site's whole nav unchecked.

What is skipped, and why:
  * node_modules/, dist/, build output, .git.
  * External targets (any `scheme:` — http, https, mailto, …) and root-absolute targets (`/foo`):
    docsify serves the latter from the site root, not the file tree.
  * Pure anchors (`#section`) — GitHub and docsify generate heading slugs differently, so slug
    validation here would fail links that work. `docs-site`'s anchor rule is the one that checks
    anchors, and it knows the site's own slug rule.

Known false-negative by design: `#fragment` and `?query` are stripped before resolving, so a renamed
heading can strand a `#anchor` from a file outside `docs/`. That is accepted, not overlooked.

Run from the repository root:

    python3 scripts/test_check_doc_links.py   # self-test first
    python3 scripts/check-doc-links.py

Exit 0 = every relative link resolves, 1 = at least one dangles (each is printed as
`path:line -> target (tried: ...)`), 2 = the root could not be read.
"""

from __future__ import annotations

import argparse
import os
import re
import sys
from pathlib import Path

# Directories that are not ours to check: vendored trees and build output.
SKIP_DIRS = {"node_modules", "dist", "build", ".git"}

# Third-party license texts live here; their prose is not ours to repair.
SKIP_ROOT_DIRS = {"LICENSES"}

# Inline Markdown link/image: [text](target "optional title"). The target
# itself has no whitespace or ')' (angle-bracket targets are not in use).
LINK_RE = re.compile(r"\[[^\]]*\]\(\s*([^)\s]+)(?:\s+[\"'][^\"']*[\"'])?\s*\)")

# A line that opens/closes a fenced code block (``` or ~~~, up to 3 spaces in).
FENCE_RE = re.compile(r"^ {0,3}(`{3,}|~{3,})")

# An inline code span: `code`, ``code``, etc. Removed before link matching so
# regex examples like `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$` are not read as links.
CODE_SPAN_RE = re.compile(r"`+[^`\n]*`+")

SCHEME_RE = re.compile(r"^[A-Za-z][A-Za-z0-9+.\-]*:")


def iter_markdown_files(root: Path):
    """Yield every Markdown file under root, skipping vendored and build trees."""
    for dirpath, dirnames, filenames in os.walk(root):
        rel_dir = Path(dirpath).relative_to(root)
        dirnames[:] = sorted(
            d for d in dirnames
            if d not in SKIP_DIRS and not (rel_dir == Path(".") and d in SKIP_ROOT_DIRS)
        )
        for name in sorted(filenames):
            if name.endswith(".md"):
                yield Path(dirpath) / name


def extract_link_targets(text: str) -> list[tuple[int, str]]:
    """Return (line_number, raw_target) for every inline link outside code.

    Fenced code blocks and inline code spans are stripped first; line numbers
    still refer to the original text.
    """
    found: list[tuple[int, str]] = []
    fence: str | None = None
    for lineno, line in enumerate(text.splitlines(), start=1):
        marker = FENCE_RE.match(line)
        if marker:
            tick = marker.group(1)[0] * 3
            if fence is None:
                fence = tick
            elif line.lstrip().startswith(fence):
                fence = None
            continue
        if fence is not None:
            continue
        for match in LINK_RE.finditer(CODE_SPAN_RE.sub("", line)):
            found.append((lineno, match.group(1)))
    return found


def is_checkable(target: str) -> bool:
    """A target is checked when it is a relative path, not an anchor or URL."""
    if not target or target.startswith("#"):
        return False
    if target.startswith("/"):
        return False  # docsify site-absolute; not a file-tree path
    return not SCHEME_RE.match(target)


def resolve(base_dir: Path, target: str, root: Path) -> tuple[bool, list[str]]:
    """Try the three accepted shapes for a relative target.

    Returns (resolved, tried_paths) where tried_paths are repository-relative
    and in the order attempted — printed verbatim when nothing resolves.
    """
    stem = target.split("#", 1)[0].split("?", 1)[0]
    if not stem:
        return True, []
    tried: list[str] = []
    candidates = [stem, f"{stem.rstrip('/')}/README.md", f"{stem}.md"]
    for candidate in candidates:
        path = (base_dir / candidate).resolve()
        tried.append(os.path.relpath(path, root))
        if path.exists():
            return True, tried
    return False, tried


def find_broken_links(root: Path) -> list[str]:
    """Return one message per dangling relative link, in file/line order."""
    messages: list[str] = []
    for md in iter_markdown_files(root):
        try:
            text = md.read_text(encoding="utf-8", errors="replace")
        except OSError as exc:
            messages.append(f"{md.relative_to(root)}: cannot read ({exc})")
            continue
        rel = md.relative_to(root)
        for lineno, target in extract_link_targets(text):
            if not is_checkable(target):
                continue
            ok, tried = resolve(md.parent, target, root)
            if not ok:
                messages.append(
                    f"{rel}:{lineno} -> {target} (tried: {', '.join(tried)})"
                )
    return messages


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument(
        "--root",
        type=Path,
        default=Path("."),
        help="repository root to walk (default: current directory)",
    )
    args = parser.parse_args(argv)
    root = args.root.resolve()
    if not root.is_dir():
        print(f"error: {args.root} is not a directory", file=sys.stderr)
        return 2
    broken = find_broken_links(root)
    for message in broken:
        print(message)
    if broken:
        print(f"\n{len(broken)} broken relative link(s) in Markdown files", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
