# MCP Tools

The plugin serves six MCP tools over `POST /mcp`. Each one is an API route with the HTTP taken off: it
calls the same service method the route's handler calls, so a tool and a route cannot give two different
pictures of one week. **Every API route has an MCP tool** — a parity test walks `internal/api`'s
`Routes()` and fails when a route has no tool.

An operator in AInsel reaches them with the plugin's name in front (`github_list_work`); the hub lists
with the plugin's own credential and filters by the manifest's `mcp.audience`, so what a caller sees is
what that audience admits.

| Tool                  | Audience   | Arguments                                  | Answers                                                                                                                                      |
| --------------------- | ---------- | ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------- |
| `list_now`            | `both`     | —                                          | The runs still going in the observed groups — queued and running — with the thread each works on and its page; a `reason` when nothing is running because no group is observed yet |
| `list_work`           | `both`     | `repo`, `agent` (id), `since` — all optional | The work view: threads the observed agents ran on, each with its runs, cost and page, newest activity first                                  |
| `get_work_item`       | `both`     | `repo` (required), `number` (required)      | One issue or pull request: the runs that worked on it, what they cost, and its page on GitHub                                                |
| `get_invocation_work` | `both`     | `id` (required)                             | The thread one invocation belongs to, its runs, and what the runs around it cost — null when any was never priced; "not found" for a run of no observed agent |
| `observe_get`         | `both`     | —                                          | The stored observed groups, sorted and complete, plus a warning per group no agent is visible in for the caller                              |
| `observe_update`      | `operator` | `groups` (required, the full list)          | Replaces the observed groups; **admin only** — a non-admin is refused and nothing is stored; unknown names are stored and answered with warnings |

The five reads state closed-world: they read the hub's record of runs and never contact GitHub, so the
answer is complete for what it covers. `observe_update` is the one that changes something: the save is a
replacement, so it lands in the same place twice.

## The rules every tool follows

- **The call goes back over the hub as the caller.** A call that arrives with no forwarded credential is
  refused rather than answered as the plugin — there is no background identity.
- For `pluginApi` 1.2, the call is authenticated by `X-Ainsel-Context-Token`; a missing or invalid token
  returns 401 even with the legacy headers. The verifier reads the operator-provisioned key's `current` and
  `previous` slots so rotation needs no restart. Pre-1.2 manifests retain legacy headers; see
  [Credentials and Access](credentials#signed-caller-context-and-key-rotation).
- **The observed groups decide the scope.** A run of an agent no observed group holds is never in an
  answer; a group the caller may not read contributes nothing and raises no error.
- **Cost is measured, never guessed.** A run whose cost the hub could not price answers `null` with
  `costKnown: false` rather than `0`.

## Setting the observed groups

`observe_get` answers with the stored list and the caller's warnings; `observe_update` replaces the list
with the whole array it is given:

```json
{ "groups": ["github-ainsel-project", "github-example-org"] }
```

The admin check is the same one `PUT /api/observe` applies. An admin can set the same list from the
console's **GitHub → Settings** page without MCP at all — see [Configuration](configuration).
