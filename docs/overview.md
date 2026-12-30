# Overview

AInsel's GitHub plugin shows what AInsel's agents did on GitHub. It is **observation only**: it reads
AInsel's own record of runs — filtered to the AInsel groups an admin lists as *observed groups* — and
draws the live board, the work view and six MCP tools from it. It never contacts GitHub, creates no
agents, and holds no GitHub credentials of any kind.

It is a plugin, not a fork of anything: a stateless Go service with its own console UI, installed with
its own Helm chart, that registers its pages, HTTP routes and MCP tools with the hub.

## What you get

Three pages in the console, under **GitHub**:

| Page             | What it is                                                                       |
| ---------------- | -------------------------------------------------------------------------------- |
| **Live**          | Live board: who is working, who is queued, and the last 24 hours of runs in the observed groups |
| **Issues & PRs**  | The work view: every issue and pull request the observed agents ran on, grouped by repo |
| **Settings**      | The observed AInsel groups: which groups the plugin reads its runs from (admin edit; read-only for others) |

And six MCP tools, all declared `both` (an operator gets them as `github_*`, agents by their bare
names) except `observe_update`, which is operator-only and admin-gated:

| Tool                  | What it answers                                                            |
| --------------------- | -------------------------------------------------------------------------- |
| `list_now`            | What is running or queued right now, and why nothing is when no group is observed |
| `list_work`           | The work view: threads the observed agents ran on, with runs and cost       |
| `get_work_item`       | One issue or pull request: its runs, cost, and its page on GitHub           |
| `get_invocation_work` | One run's thread, and what the runs around it cost                          |
| `observe_get`          | The observed groups, with a warning per group no agent is visible in        |
| `observe_update`      | Replace the observed groups (admin only)                                    |

The rule the whole surface follows: **every API route has an MCP tool**, and both call the same
service method — the route and the tool are two doors onto one answer. See
[HTTP API](api-reference) and [MCP Tools](mcp-tools).

## How the work reaches it

```mermaid
sequenceDiagram
    participant GH as GitHub
    participant H as AInsel hub
    participant A as Hand-made agents
    participant P as Plugin
    GH->>H: org webhook, through the connector
    H->>A: wake it on a trigger
    A->>GH: github-mcp-server with tokens minted outside the plugin
    P->>H: reads runs / agents / events, as the caller
```

The GitHub side of the pipeline is yours and lives outside this plugin. The plugin's half starts where
AInsel's record does: a run's agent is matched against the observed groups, its event's subject says
which issue or pull request it was about, and the metrics price the run.

## What sets what it shows

The **observed groups** are the plugin's one setting. They are group *names*, stored in the plugin's
own database and read on every request. On every read the plugin asks the hub, as the caller, for the
caller's agent list and keeps the agents whose group is on the list; the runs are the invocations of
those agents. Consequences:

- A group the caller may not read contributes no agents, so no runs from it appear for that caller —
  and no error either; an unreadable group is skipped silently.
- An agent with no role in its name is still listed, with an empty role. The role is the suffix of the
  agent's display name: `refiner`, `developer` or `reviewer`, whatever the separator or case; a name
  that spells no role has none.
- An empty observation says why: the answers carry a `reason` field naming the Settings page when no
  group is observed yet.

## What the plugin does, and does not, hold

The plugin holds two tables in a SQLite file on a PVC:

- `event_subjects` — the subject cache: what an event was about, read once per event.
- `observed_groups` — the group names, replaced on every save.

It holds **no** GitHub App keys, **no** webhook secrets, **no** model keys and **no** tokens. It
cannot create anything on GitHub and cannot call GitHub at all. GitHub App installation tokens for the
observed agents are minted outside the plugin — agents work through `github-mcp-server` with those
tokens.

## What it will not show you

The work view and `list_work` list **only work AInsel agents in the observed groups touched** — an
issue or pull whose event reached AInsel and woke a run. The GitHub surface of a repository nobody
woke a run for never appears: the list is the work your agents did, not a mirror of GitHub. A run
whose event is past the hub's retention loses its thread link (the run is still counted).

## Where to go next

| You want to…                                 | Read                                                     |
| -------------------------------------------- | -------------------------------------------------------- |
| Get it installed and running                 | [Quick Start](quickstart), [Installation](installation)  |
| Set up the agents and then the observed groups | [Quick Start](quickstart#set-the-agents-up-in-ainsel-first) |
| Know what your agents are doing right now    | [Live Board](live-board)                                 |
| Find what your agents did, and what it cost  | [Work View](work-view)                                   |
| Know what each tool does and who may call it | [MCP Tools](mcp-tools), [HTTP API](api-reference)        |
| Debug a refused save or a silent install     | [Troubleshooting](troubleshooting)                       |
| Work on the plugin itself                    | [Architecture](architecture), [Development](development) |

## Status

Needs an AInsel hub new enough for this plugin's contract — the minimum release per plugin version is
in [Compatibility](compatibility). Built against the plugin contract as implemented (phases 1–6) and
the published [`@ainsel/plugin-sdk`](https://www.npmjs.com/package/@ainsel/plugin-sdk).
The UI package remains at SDK 1.1.0.
The backend manifest contract is pluginApi 1.2.
