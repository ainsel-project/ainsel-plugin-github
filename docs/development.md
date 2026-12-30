# Development

How to build, test and extend the plugin, and the conventions the existing code will judge your patch by.

## The shape of the repo

| Path                | What it holds                                                                         |
| ------------------- | ------------------------------------------------------------------------------------- |
| `cmd/plugin`        | `main.go` and nothing else — wiring, env, loops                                       |
| `internal/`         | The implementation, one package per responsibility (see [Architecture](architecture)) |
| `ui/`               | The console: React pages bundled by Vite, embedded into the binary                    |
| `docs-site/`        | The documentation site — this documentation, published by GitHub Pages                |
| `chart/`            | The Helm chart, its `Plugin` resource, and `tests/render_test.sh`                     |
| `docs/`             | These pages, as Markdown, with `_sidebar.md` as the navigation                        |
| `.github/workflows` | `ci.yml`, `release.yml`, `release-please.yml`, `deploy-docs-pages.yml`                |

## Toolchain

Go 1.26 for the plugin, golangci-lint 2.16.0, Node 24 with pnpm 9.15.9 for the console, Helm for the chart, Docker for the image.
The CI workflow pins these; matching it locally saves a round trip.

**pnpm is the only sanctioned package manager** for the JS directories (`ui/`, `docs-site/`); the version is
pinned by `packageManager` in **both** `ui/package.json` and `docs-site/package.json` (`pnpm@9.15.9`), and
repeated as the `pnpm/action-setup` `version` in `.github/workflows/ci.yml` — bump the pins together, or the two
JS directories end up on different pnpm versions. Only `pnpm-lock.yaml` files are tracked — an npm or yarn
lockfile fails CI.

## Commands

| Command           | Does                                                        |
| ----------------- | ----------------------------------------------------------- |
| `make test`       | `go test ./...` and the UI tests                            |
| `make lint`       | Go lint plus UI typecheck, lint and formatting checks       |
| `make ui`         | Install UI dependencies and build the bundle                |
| `make build`      | `make ui`, then build `bin/plugin` with the bundle embedded |
| `make image`      | `docker build` as `$(IMAGE):dev`                            |
| `make chart-lint` | Lint the chart and run its render tests                     |
| `make docs-check` | Check the docs' version statements against the manifest |
| `make run`        | `go run ./cmd/plugin` — see Running it below                |
| `go vet ./...`    | CI runs it before the tests                                 |

The docs site has its own package: `pnpm -C docs-site lint`, `test`, `build`, `dev`.

CI runs one job that does all of it: the docs version check, Go vet/lint/tests, govulncheck, UI install/typecheck/lint/format/tests/build, the
chart render tests, and a docker build. Everything it runs is runnable locally, and it is quicker to run it
here than to find out there. `make docs-check` is the one that keeps `README.md` and `docs/*.md` from naming a
chart version, a permission count or a core revision the manifest has moved past; `scripts/check-docs-versions.sh`
is the script behind it, and it checks only `README.md` and the top-level `docs/` — a changelog is allowed to
name old versions.

## Running it locally

```bash
HUB_URL= PORT=8090 DATA_DIR=./tmp make run
```

With no `HUB_URL` the plugin runs standalone: `/healthz`, `/ainsel-plugin.json` and `/ui/` are served, and
the routes that need the hub answer `503 hub not configured`. That is enough to look at the
console shell and to check that the manifest matches the routes.

For a real cluster, install the chart in this checkout rather than the released `oci://` one, with
`image.digest` set to the digest of the image you just pushed, and signature verification off for that install
(`plugins.requireSignature: false` in the hub's values) — see
[Installation](installation#on-a-dev-cluster).

## Testing

Go tests are table-driven and offline. The hub has a fake that answers like the hub — including the refusals,
because the refusals are the interesting cases — and GitHub is reached through an interface the tests fill. A
test that hits the network is a test that fails on someone else's laptop.

The conventions worth keeping:

- **Test the refusal, not only the answer.** Half of this plugin is "no, and here is why" — a plan that refuses,
  a save that writes nothing, a route that answers 401. A change that only adds a happy path is unfinished.
- **Say why in the comment.** Every non-obvious branch in this code has a comment explaining the choice rather
  than the mechanic. Match it.
- **Never name a secret in a failure.** Errors name shapes, not GitHub's text, and nothing from a mint carries a
  token into a message.
- **The chart's promises are tested too.** `render_test.sh` pins the things that must not drift: `image.digest`
  is required, `service.port` renders into all four places, `hub.port` matches `hub.url`, `target.kind` is one of
  two values, a `hubSelector` is not empty. If you change a value's meaning, that file is where the meaning is
  asserted.

UI tests sit beside their pages (`LivePage.test.tsx`, `SettingsPage.test.tsx`, `WorkPage.test.tsx`, …) and run on
Vitest.

The docs site is tested too: the sidebar resolves to real files, every in-doc link points somewhere, and the dev server's path guard refuses a path that escapes `docs/`. `make test` does not run it —
`pnpm -C docs-site test` does, and CI runs it. Links outside `docs/` are covered by `scripts/check-doc-links.py`, which resolves every relative Markdown link in the repository — `README.md` first — against the file tree; run its self-test with `python3 scripts/test_check_doc_links.py`. Both run in CI's `Docs site` job.

## Changing something

**A route, and its tool.** Write the route in `internal/api`'s `Routes()` — the one place the API routes
are written — and its MCP tool in `internal/mcp`, calling the same service method the handler calls; the
parity test fails the build when a route has no tool. The tool's description goes in `internal/tooldesc`,
and its audience in the manifest.

**The observed-groups behaviour.** `internal/store` for the stored names, `internal/api/observe.go` for
the read/save and the warnings, the Settings page for the edit.

**A permission.** Add it to the manifest, and know that every deployment has to re-approve the set afterwards.
The list is an exact set, not an additive one — see [Installation](installation#upgrading).

**A page of these docs.** Markdown in `docs/`, linked from `docs/_sidebar.md`. The two belong together: a file the
sidebar does not name, a link to a page or an anchor that does not exist, and a page with no title heading are all
caught by `pnpm test` in `docs-site/`. `docs/design/` and `docs/plans/` are internal working notes and are not
published — the dev server refuses them too, so a doc that reads one fails on a laptop instead of publishing
something the pod does not serve.

## Commits and branches

Conventional Commits — `feat:`, `fix:`, `chore:`, `docs:` — one logical change each, and a body that explains
the _why_. The history is the design record: a commit here reads like a short argument, and a reader three
releases out is the audience.

Branch as `type/description`, never commit to `main`, open a PR, and leave it for review — this repository's
`main` is protected and no agent merges its own work. Rebase onto `origin/main` before pushing.

## Releasing

Signing, digests and the release workflow are their own page: [Publishing a Release](release). The short version
is that the digest is the deliverable, the chart refuses to render without one, and an unsigned image never runs.
