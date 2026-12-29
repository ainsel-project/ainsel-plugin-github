#!/usr/bin/env bash
# Check that every version statement in the docs still matches the sources of truth.
#
# The sources are `ainsel-plugin.json` (the version the hub shows and the plugin's own
# API and MCP endpoints report, its `pluginApi`, and the permissions an admin approves)
# and `chart/Chart.yaml` (the chart's name, which is the last path element of its OCI ref).
# Everything a doc says about versions is derived from those, so a doc that drifts fails
# here rather than in someone's install command.
#
# Scope of the greps: `README.md` and the top-level `docs/*.md` only. `CHANGELOG.md` and
# `docs/plans/`, `docs/design/` legitimately hold every past version and commit sha —
# flagging those is how a check gets deleted.
#
# Each assertion is independent: change one value and only that assertion fires.
# Run it from anywhere; it works from the repo root.

set -uo pipefail

cd "$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)" || exit 1

failures=0
fail() {
  printf 'FAIL: %s\n' "$1" >&2
  failures=$((failures + 1))
}
pass() { printf 'ok: %s\n' "$1"; }

# --- the pages a newcomer copies from ---------------------------------------
# Install-facing: the pages whose commands get pasted. `docs/release.md` is the
# publishing walkthrough and keeps its worked `--version 1.2.3` example on purpose.
INSTALL_PAGES=(README.md docs/installation.md docs/quickstart.md)

# Everything checked at all: README plus the published docs, top level only.
PAGES=(README.md)
for page in docs/*.md; do
  [ -e "$page" ] && PAGES+=("$page")
done

# --- the manifest, as the single source -------------------------------------
manifest_field() {
  sed -n 's/^[[:space:]]*"'"$1"'":[[:space:]]*"\([^"]*\)".*/\1/p' ainsel-plugin.json | head -1
}
manifest_version=$(manifest_field version)
manifest_plugin_api=$(manifest_field pluginApi)

manifest_permissions() {
  sed -n '/"permissions": *\[/,/\]/p' ainsel-plugin.json |
    grep -oE '"[A-Za-z0-9-]+:[A-Za-z0-9*-]+"' | tr -d '"' | sort -u
}

if [ -z "$manifest_version" ] || [ -z "$manifest_plugin_api" ]; then
  echo "FAIL: cannot read version and pluginApi from ainsel-plugin.json" >&2
  exit 1
fi
# Test the value, not the pipeline's status: the status of `sed | head` is head's,
# which is 0 even when Chart.yaml is missing or its name: line unreadable, so a
# `if ! chart_name=$(...)` guard can never fire and every doc would instead fail
# assertion (6) with a truncated chart ref.
chart_name=$(sed -n 's/^name:[[:space:]]*"\{0,1\}\([^"]*\)"\{0,1\}[[:space:]]*$/\1/p' chart/Chart.yaml | head -1)
if [ -z "$chart_name" ]; then
  echo "FAIL: cannot read the chart name from chart/Chart.yaml" >&2
  exit 1
fi

# --- (1) no hard-coded chart version in an install command ------------------
# `helm install … --version` selects the *chart* version, so a literal here goes stale
# one release later and still reads as a working command. Only the `<version>`
# placeholder is allowed: it cannot be out of date.
bad_versions=0
for page in "${INSTALL_PAGES[@]}"; do
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    lineno=${line%%:*}
    text=${line#*:}
    fail "$page:$lineno: hard-coded --version (use '--version <version>'): $text"
    bad_versions=$((bad_versions + 1))
  done < <(grep -nE -- '--version[[:space:]]+[^<[:space:]]' "$page" 2>/dev/null)
done
[ "$bad_versions" -eq 0 ] && pass "no hard-coded --version in ${INSTALL_PAGES[*]}"

# --- (2) ui/package.json moves with the manifest ----------------------------
# Both are release-please extra-files, so on main they must read the same version.
ui_version=$(sed -n 's/^[[:space:]]*"version":[[:space:]]*"\([^"]*\)".*/\1/p' ui/package.json | head -1)
if [ "$ui_version" != "$manifest_version" ]; then
  fail "ui/package.json version '$ui_version' != ainsel-plugin.json version '$manifest_version'"
else
  pass "ui/package.json and ainsel-plugin.json both at $manifest_version"
fi

# --- (3) the docs' permission list is the manifest's, and no count contradicts it
docs_permission_list() {
  # The enumeration is the single checked-page line naming the most permission-shaped
  # names. It lives in docs/configuration.md (the README only points at approval), so search
  # the pages rather than a fixed file or section; the neighbourhood also names
  # permissions the manifest deliberately does not declare, so take that one line.
  for page in "${PAGES[@]}"; do
    while IFS= read -r line; do
      n=$(printf '%s\n' "$line" | grep -oE '`[A-Za-z0-9-]+:[A-Za-z0-9*-]+`' | grep -c . || true)
      printf '%s\t%s\n' "$n" "$line"
    done < "$page"
  done | sort -rn -k1,1 | head -1 | cut -f2- |
    grep -oE '`[A-Za-z0-9-]+:[A-Za-z0-9*-]+`' | tr -d '`' | sort -u
}

expected_permissions=$(manifest_permissions)
listed_permissions=$(docs_permission_list)
if [ -z "$listed_permissions" ]; then
  fail "no checked page carries a permission list to check against ainsel-plugin.json"
elif [ "$listed_permissions" = "$expected_permissions" ]; then
  pass "the docs list exactly the $(printf '%s\n' "$expected_permissions" | grep -c .) permissions the manifest declares"
else
  fail "the docs' permission list != ainsel-plugin.json permissions:"
  diff <(printf '%s\n' "$expected_permissions") <(printf '%s\n' "$listed_permissions") |
    sed 's/^/      /' >&2
fi

# A count is only ever a count of the list beside it, so a doc may name one only if it
# is the manifest's number. Prose that says "the permissions the manifest names" needs none.
permission_count=$(printf '%s\n' "$expected_permissions" | grep -c .)
count_findings=0
for page in "${PAGES[@]}"; do
  while IFS= read -r num; do
    [ -n "$num" ] || continue
    if [ "$num" != "$permission_count" ]; then
      fail "$page: states '$num permissions' but the manifest declares $permission_count"
      count_findings=$((count_findings + 1))
    fi
  done < <(grep -oE '(^|[^0-9A-Za-z#-])[0-9]+( [A-Za-z]{1,12}){0,2} permissions\b' "$page" 2>/dev/null |
    grep -oE '[0-9]+' || true)
done
[ "$count_findings" -eq 0 ] && pass "no doc contradicts the manifest's permission count"

# --- (4) every pluginApi / plugin-sdk version in the docs is the manifest's ---
# `pluginApi` is bumped by hand, not by release-please, so it is the one version statement
# a check has to verify against the manifest rather than against a release.
plugin_api_minor=$(printf '%s' "$manifest_plugin_api" | grep -oE '^[0-9]+\.[0-9]+' || true)
if [ -z "$plugin_api_minor" ]; then
  fail "ainsel-plugin.json: pluginApi '$manifest_plugin_api' is not major.minor"
else
  api_findings=0
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    file=${line%%:*}
    rest=${line#*:}
    text=${rest#*:}
    while IFS= read -r found; do
      [ -n "$found" ] || continue
      found_minor=$(printf '%s' "$found" | grep -oE '^[0-9]+\.[0-9]+')
      if [ "$found_minor" != "$plugin_api_minor" ]; then
        fail "$file: names plugin API $found, but the manifest declares pluginApi \"$manifest_plugin_api\""
        api_findings=$((api_findings + 1))
      fi
    done < <(printf '%s\n' "$text" | grep -oE '[0-9]+\.[0-9]+(\.[0-9]+)?' || true)
  done < <(grep -nE 'pluginApi|plugin-sdk' "${PAGES[@]}" 2>/dev/null)
  [ "$api_findings" -eq 0 ] && pass "docs name plugin API $plugin_api_minor, as the manifest does"
fi

# --- (5) the core-compatibility story lives in one page ---------------------
# The two core boundaries this plugin has (the hub contract, and the hub Service +
# component-label rename the chart's defaults assume) are stated once, in
# docs/compatibility.md, in released versions. Every other page links there, so a
# boundary change is one edit instead of four, and no page re-states a sha.
COMPAT_PAGE=docs/compatibility.md
if [ ! -f "$COMPAT_PAGE" ]; then
  fail "$COMPAT_PAGE is missing: it is where the core-compatibility rows live"
elif ! grep -q 'compatibility' docs/_sidebar.md; then
  fail "docs/_sidebar.md does not name $COMPAT_PAGE: the page is published but unreachable"
else
  # General rule, not a two-sha allowlist: any bare 7-40-char hex token outside the
  # compatibility page reads as a commit reference — and a commit reference goes stale
  # the moment the repo it names moves, which is the failure mode this page exists to
  # prevent. Commit provenance (530070a, 05d18f2 — both shipped in core v0.3.0) is
  # allowed to exist in exactly one place. Three deliberate exemptions: a token preceded
  # by '-' (agent ids read `a-5950e4c3`, key files `app-3456789.pem` — the cost is that
  # a prose `commit-530070a` also passes, so write a sha as a bare word to be caught),
  # all-digit tokens (timeouts and ids like `14400000` are not shas), and word letters
  # on either side ("feedback" is not a sha). A full 64-hex digest never matches: its
  # hex run is longer than 40 characters. Two shapes are stripped before the scan,
  # because they are legitimate content rather than commit references: URLs (a commit
  # permalink in a path is the reference in full, not a stale restatement of one) and
  # `#`-prefixed hex colour literals.
  #
  # The scan walks each maximal hex run with awk rather than `grep -oE` with a
  # surrounding boundary pattern, for two reasons a grep form gets wrong: `grep -o`
  # consumes the boundary after a match, so the second sha in `530070a/05d18f2` is
  # missed (its leading boundary was already eaten), and a pattern that strips a
  # trailing non-hex character truncates a sha that ends the line, reporting
  # `530070` for `530070a`. awk advances past the token itself, so the separator stays
  # available as the next token's leading boundary, and it reports the token verbatim.
  sha_findings=0
  for page in "${PAGES[@]}"; do
    [ "$page" = "$COMPAT_PAGE" ] && continue
    while IFS= read -r found; do
      [ -n "$found" ] || continue
      case $found in
        *[a-f]*) ;;
        *) continue ;;
      esac
      fail "$page: carries bare commit sha '$found' — name the released version and link $COMPAT_PAGE"
      sha_findings=$((sha_findings + 1))
    done < <(sed -E 's@https?://[^[:space:]"'"'"'<>)]+@ @g; s@#[0-9a-fA-F]{3,8}\b@ @g' "$page" |
      awk '{
        line = $0
        while (match(line, /[0-9a-f]+/)) {
          tok    = substr(line, RSTART, RLENGTH)
          before = (RSTART > 1) ? substr(line, RSTART - 1, 1) : ""
          after  = (RSTART + RLENGTH <= length(line)) ? substr(line, RSTART + RLENGTH, 1) : ""
          n      = length(tok)
          if (n >= 7 && n <= 40 && before !~ /[0-9A-Za-z_-]/ && after !~ /[0-9A-Za-z_-]/)
            print tok
          line = substr(line, RSTART + RLENGTH)
        }
      }')
  done
  [ "$sha_findings" -eq 0 ] && pass "no page outside $COMPAT_PAGE carries a bare commit sha"

  link_findings=0
  for page in README.md docs/installation.md docs/quickstart.md docs/overview.md docs/configuration.md docs/troubleshooting.md; do
    if ! grep -qE '\]\((docs/)?compatibility' "$page" 2>/dev/null; then
      fail "$page: states or implies a minimum core without linking $COMPAT_PAGE"
      link_findings=$((link_findings + 1))
    fi
  done
  [ "$link_findings" -eq 0 ] && pass "the pages that need a minimum core link $COMPAT_PAGE"
fi

# --- (6) the chart's OCI ref is the one the release publishes ---------------
# `helm push` appends the chart's own name to the registry path, so the published ref is
# oci://ghcr.io/ainsel-project/charts/<chart name> — a doc naming the repo instead of the
# chart answers "not found" on pull.
chart_ref="oci://ghcr.io/ainsel-project/charts/${chart_name}"
registry_base="oci://ghcr.io/ainsel-project/charts"
ref_findings=0
for page in "${PAGES[@]}"; do
  while IFS= read -r ref; do
    [ -n "$ref" ] || continue
    [ "$ref" = "$chart_ref" ] && continue
    [ "$ref" = "$registry_base" ] && continue
    fail "$page: chart ref '$ref' is not the published '$chart_ref'"
    ref_findings=$((ref_findings + 1))
  done < <(grep -oE 'oci://[^ `")\]]+' "$page" 2>/dev/null | sed 's/[,.;]$//' || true)
done
[ "$ref_findings" -eq 0 ] && pass "docs name the published chart ref $chart_ref"

# --- (7) the digest is spelled the way the Plugin resource wants it ---------
# Registration takes sha256: + 64 hex; the double-slash form is not what the Plugin
# resource pins, and a doc that writes it teaches a command that never verifies.
digest_findings=0
for page in "${PAGES[@]}"; do
  if grep -qn 'sha256://' "$page" 2>/dev/null; then
    fail "$page: writes 'sha256://<digest>'; the Plugin resource pins 'sha256:<64 hex>'"
    digest_findings=$((digest_findings + 1))
  fi
done
[ "$digest_findings" -eq 0 ] && pass "no doc uses the 'sha256://' digest spelling"

# ---------------------------------------------------------------------------
if [ "$failures" -ne 0 ]; then
  printf '\n%s check(s) failed.\n' "$failures" >&2
  exit 1
fi
printf '\nAll docs version checks passed (manifest version %s, pluginApi %s).\n' \
  "$manifest_version" "$manifest_plugin_api"
