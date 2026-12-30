# HTTP API

The plugin's own HTTP surface: six JSON routes, a manifest, a UI bundle, an MCP endpoint and a health
check. It is the plugin's private contract with its own console — not a public API, and nothing here is
stable across releases in the way AInsel's own API is.

## Reaching it

The manifest declares `api.basePath: /api`, and the hub proxies to the plugin at
`/api/v1/plugins/github/...`, rewriting the upstream path off the front. The routes are declared at the paths
they are actually reached at — `/api/work`, not `/work` — so what you read here is what the plugin matches.

Two rules apply to every route:

- **The caller's credential arrives with the request** and is put on the context, so every hub call a read
  makes is made as the person who asked, and the hub answers with exactly what they may see.
- **A request that arrives with no forwarded credential is refused** with 401 rather than answered from the
  plugin's own identity. There is no background identity left: the plugin acts for no one but the caller.

### Signed caller context

With `pluginApi` 1.2, API and MCP callers are authenticated by `X-Ainsel-Context-Token`, an HS256 JWT
signed with the plugin's key. The verifier checks `iss`, exact `aud`, `kid`, signature, `pluginId`, and
`exp` with five seconds of clock-skew leeway; only user callers may be administrators. A missing or invalid
token returns 401 even when the legacy context, credential, or invocation headers are present. Pre-1.2
manifests retain the legacy-header behavior.

The operator provisions `ainsel-plugin-github-key`; the chart mounts it read-only at
`/etc/ainsel/plugin-key`. The verifier reads the raw `current` and `previous` key bytes during verification,
so rotation does not require a pod restart and the old key remains usable during the overlap. The hub callback
credential in `X-Ainsel-Credential` remains separate from caller identity. Manifest, health, and UI routes stay
public.

| Route                                          | Who gets through                                                              |
| ---------------------------------------------- | ---------------------------------------------------------------------------- |
| The work reads (`/api/now`, `/api/work…`, `/api/invocations…`) | Any authenticated caller — the data is filtered by the observed groups and the caller's own visibility |
| `GET /api/observe`                             | Any authenticated caller                                                       |
| `PUT /api/observe`                             | **Admins only.** `401` with no credential, `403 admin only` for anyone else; a refused save stores nothing |

Failures are one field: `{"error": "…"}` with the status that explains it.

| Status | When                                                                                         |
| ------ | -------------------------------------------------------------------------------------------- |
| 400    | A parameter that is neither valid nor absent (`invalid since`, `invalid item number`, `invalid body`) |
| 401    | No credential on the request                                                                 |
| 403    | A caller who is not an admin, on `PUT /api/observe`                                          |
| 404    | A work item or invocation nobody has run on                                                  |
| 503    | `hub not configured` — a steady state for a standalone plugin, so it is answered, not logged  |
| 500    | The plugin's own database, named by query and directory and never by credential               |

In responses: durations are milliseconds, a cost nobody measured is `null` (never `0`), and an empty list goes
out as `[]` rather than as a missing field.

## The routes

`internal/api/routes.go`'s `Routes()` is the one place the plugin's API routes are written. It returns each
route with its handler, the API mux registers exactly that list — nothing is mounted that is not here, and
nothing here is missing from the mount.

| Route                                   | Reads                                                                             |
| --------------------------------------- | --------------------------------------------------------------------------------- |
| `GET /api/now`                          | The console's status slot: runs active in the window, **no costs**; an empty answer may carry a `reason` |
| `GET /api/work`                         | The work view: runs grouped by repository, **with costs**; same additive `reason`   |
| `GET /api/work/{owner}/{repo}/{number}` | One work item — its runs, cost, URL. `404` when no run has touched it              |
| `GET /api/invocations/{id}/work`        | The issue or pull one invocation worked on, and what its other runs cost            |
| `GET /api/observe`                      | The observed groups and the caller's warnings                                       |
| `PUT /api/observe`                       | Replaces the observed groups (admin only) with `{"groups": […]}`; answers the full list and the warnings |

`since` is accepted by the first two, and by nothing else: either a window in days (`7d`) or a moment in
RFC3339, or nothing at all, which is the service's own default — 30 days. Anything else is a `400` rather than
a silent default. `GET /api/work` also takes `repo` and `agent` (an agent **id**), each matched by the
service.

`/api/work/{owner}/{repo}/{number}` splits owner and repository into two segments because GitHub's own pages
are addressable that way, so the console can build a link from the same two values it got the URL from.

The `reason` field is additive: it travels with an empty answer only when the emptiness has a name —
today, no group is observed yet — and says where to fix it.

## Route → MCP tool mapping

**Every API route has an MCP tool**, and each tool calls the same service method the route's handler
calls — the route and the tool are two doors onto one answer, never two answers. A parity test walks
`Routes()` and fails when a route has no tool.

| Route                                   | MCP tool            |
| --------------------------------------- | ------------------- |
| `GET /api/now`                          | `list_now`          |
| `GET /api/work`                         | `list_work`         |
| `GET /api/work/{owner}/{repo}/{number}` | `get_work_item`      |
| `GET /api/invocations/{id}/work`        | `get_invocation_work` |
| `GET /api/observe`                      | `observe_get`       |
| `PUT /api/observe`                       | `observe_update`    |

## Everything else

| Path                     | Serves                                                             |
| ------------------------ | ------------------------------------------------------------------- |
| `GET /ainsel-plugin.json` | The manifest the hub reads, from the same bytes the binary embeds  |
| `GET /healthz`            | Liveness                                                           |
| `GET /ui/…`               | The built console bundle (`/ui/index.js` is the manifest's entry)   |
| `POST /mcp`               | The MCP endpoint, for any method, gated by the manifest's per-tool audience |

`CheckManifestRoutes` runs before the server starts: the paths the manifest declares must be paths this server
actually mounts. A manifest that lies about its own routes is a build mistake, and the plugin refuses to start
on one rather than serving 404s to a hub that was told they existed.

## MCP

Six tools over one endpoint. The audience is declared in the manifest: five tools are `both` (an operator
reaches them as `github_*` through AInsel, an agent by their bare names), and `observe_update` is
`operator` — admins only, behind the same gate the route uses. See [MCP Tools](mcp-tools) for what each one
does.
