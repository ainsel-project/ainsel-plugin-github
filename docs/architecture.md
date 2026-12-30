# Architecture

One Go binary, one SQLite file, and a hub it talks to through the credential of whoever asked. The
plugin holds no GitHub credential of its own at all — it never calls GitHub.

## The shape of it

```mermaid
flowchart LR
  subgraph browser
    C[Console pages]
  end
  subgraph hubspace[Hub]
    H[AInsel hub]
  end
  subgraph pod[Plugin pod]
    S[server: /api, /mcp, /ui, /ainsel-plugin.json, /healthz]
    A[api: work reads + observed groups]
    ST[(SQLite: event_subjects, observed_groups)]
  end
  G[GitHub / GHES]

  C -->|proxied, your credential| H --> S --> A
  AG[Agents via MCP] --> H --> S
  A --> ST
  G -.->|org webhook, outside this plugin| H
```

## What lives where

| Package              | What it is                                                                                     |
| -------------------- | ---------------------------------------------------------------------------------------------- |
| `cmd/plugin`         | Wiring and nothing else: env, store, hub client, HTTP server                                   |
| `internal/server`    | The mounts (`/api`, `/mcp`, `/ui/`, `/ainsel-plugin.json`, `/healthz`), and the check that the manifest's paths match them |
| `internal/api`       | The console's routes and their service: the work reads and the observed-groups read/save. `Routes()` is the one place the routes are written |
| `internal/store`     | SQLite at `/data`: `event_subjects` and `observed_groups`; opening a file written by an older release drops the legacy `installs` table and keeps the rest |
| `internal/hub`       | The hub client and signed caller-context verifier: `ListAgents`, invocation/event reads, token metrics, and rotating key loading — all as the caller; plus a fake of the same |
| `internal/work`      | Runs → work items: which issue or pull a run was about, which pull closes which issue, how they add up per repo |
| `internal/forge`     | The target (cloud or one Enterprise host) and the page URLs a subject or repository links to   |
| `internal/mcp`       | The MCP endpoint: the six tools, each calling the service method its route calls; the audience comes from the manifest |
| `internal/manifest`  | The manifest schema, vendored from AInsel: the plugin and the hub read `ainsel-plugin.json` the same way |

There is deliberately no provisioning package, no GitHub API client, no GitHub key handling and no skill
server: the plugin observes. The caller-context signing key and its rotating verifier live in `internal/hub`.

## One identity: the caller

Every hub read carries the credential the hub forwarded with the request, so the views show what
_the caller_ may see, and a read the hub would refuse the caller is refused to them. A call with no
forwarded credential is refused, not answered as the plugin: background is not a fallback the plugin has.
The one write the plugin performs is its own store — the observed-groups save — and it is gated to
admins before anything is written.

For `pluginApi` 1.2, the API and MCP boundaries verify `X-Ainsel-Context-Token` with the raw bytes of the
operator-provisioned `ainsel-plugin-github-key` Secret. The verifier reads `current` and `previous` on each
request, accepts the old key during rotation, and returns 401 for a missing or invalid token rather than
falling back to unsigned identity. Manifest, health, and UI routes remain public; pre-1.2 manifests retain
legacy headers.

## Two paths that meet here

**The agents' path to GitHub** lives outside this plugin: GitHub's org webhook posts to AInsel's
connector, the hub wakes the hand-made agents, and they work on GitHub through `github-mcp-server` with
installation tokens minted outside the plugin. The plugin sees none of it directly — only its residue in
AInsel's record of runs.

**The plugin's reads** never touch GitHub. The work view is built from AInsel's record: which events
arrived, which agents they woke, what those runs cost. That is why a run that failed before it wrote
anything still shows up, and why a pull merged by hand with no AInsel run does not.

## State, and what is not state

The SQLite file at `/data` holds two tables:

| Table            | Contents                                                                                                     |
| ---------------- | ------------------------------------------------------------------------------------------------------------ |
| `event_subjects` | The subject cache: what an event was about. Written once per event, read by every view; an event the hub has discarded is cached as "no subject" |
| `observed_groups` | The AInsel group names the plugin reads its runs for: trimmed, deduplicated, sorted, replaced on every save |

It holds **no** App keys, **no** webhook secrets, **no** tokens and **no** model keys — it holds no
credential at all. The store is forward-only: opening a file written by an older release adds what the new
release needs and drops only tables it no longer reads (the legacy `installs` table goes on open; the
subject cache and the observed groups stay).

## Time

| Cadence        | What happens                                                                   |
| -------------- | ------------------------------------------------------------------------------- |
| On a **page**  | 30 s on the live board; the work view refetches on its own period               |
| On a **save**  | The observed-groups list is written to the store and read on the next request — no restart, no loop |

There is no reconcile loop, no cutover pass and no background polling. The plugin's only recurring work
is none at all; every answer is a read path over what the hub says, as the caller.

## Startup, in order

1. Parse the embedded manifest. An unparseable one stops the process: nothing downstream can be trusted to
   match what the hub will read.
2. `CheckManifestRoutes` — the manifest's declared paths (`/ui`, `/mcp`, `/ainsel-plugin.json`) must be
   paths this server actually mounts. A manifest that lies about its own routes is a build mistake, and it
   is refused rather than served.
3. Open the store. A store that cannot be read is an error at start, not a page that fails later.
4. Read the target from `GITHUB_TARGET_KIND` / `GITHUB_HOST`, and build the hub client from `HUB_URL` —
   with no hub URL the plugin runs standalone: the UI and the manifest are served, and the hub-backed
   reads answer `503 hub not configured`.
5. Serve.

`PORT`, timeouts, and the read-only root filesystem are the chart's business — see
[Configuration](configuration).

## What it never becomes

There is no queue in the plugin, no retry worker, no background GitHub polling and no writer of hub
resources. Events come in through AInsel's connector, work happens in the hand-made agents, and the
plugin can only be wrong about its own two tables.

## What still waits on the platform

Nothing this plugin does of its own accord waits on AInsel. Four adjacent behaviours do, and each is
named where it shows:

- **Runs whose event is past retention drop out of the work view.** The hub no longer has the event payload, so
  nothing can say what the run was about. This is AInsel addition 2 (durable run subject, named in the
  [design doc](https://github.com/ainsel-project/ainsel-plugin-template/blob/main/docs/design/2026-10-22-first-plugins-design.md));
  until it lands, such a run keeps no place in the list ([Work View](work-view)).
- **An event's type is derived from the payload's shape**, because `GET /api/v1/events/{id}` exposes neither the
  webhook header nor a subject. Also AInsel addition 2. GitHub helps here: an `issue_comment` carries no
  top-level `pull_request`, so a comment on a pull still classifies as a comment, and the pull marker inside
  `issue` decides whether it is about a pull.
- **Cost older than seven days is unknown, never zero.** `metrics/tokens/by-event` accepts at most a 7-day range
  ([template issue #11](https://github.com/ainsel-project/ainsel-plugin-template/issues/11)), so an older run
  answers `costUsd: null` / `costKnown: false` and the view draws "—"; a total containing an unknown run is
  itself unknown ([Live Board](live-board)).
- **The manifest package is vendored from AInsel main**
  ([template issue #7](https://github.com/ainsel-project/ainsel-plugin-template/issues/7)) and will be a module
  when AInsel's shared APIs stabilise.
