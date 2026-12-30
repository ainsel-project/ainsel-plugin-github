# Compatibility

What version of AInsel each version of this plugin needs, in released versions. Every other page that
has to say "your hub has to be at least this" links here, so a new boundary is one edit and not four.

## Plugin ↔ AInsel core

| Plugin version | `pluginApi` | Minimum AInsel core (hub contract) | Chart defaults need (deployment) | Notes                                                    |
| -------------- | ----------- | ---------------------------------- | -------------------------------- | -------------------------------------------------------- |
| 0.4.0          | `1.2`       | `>= 0.3.0`                         | `>= 0.3.0`                       | signed caller-context tokens; see the HTTP API and credentials pages |
| 0.2.0          | `1.1`       | `>= 0.3.0`                         | `>= 0.3.0`                       | skills travel as a plain list of skill ids on the agent    |
| 0.1.0          | `1.1`       | `>= 0.3.0`                         | `>= 0.3.0`                       | same contract; same chart defaults, fewer wizard answers   |

The two "minimum" columns are different requirements and a working install needs both:

- **Hub contract** — core `530070a` scoped MCP and skill selection to the agent, and an agent's skills
  go on the wire as a plain list of skill ids. An older hub rejects the manifest's agent-facing
  registrations. Upgrade the hub before upgrading this plugin.
- **Deployment defaults** — core `05d18f2` renamed the hub's Service (`hub-backend` → `hub`) and the
  component labels the chart's NetworkPolicy selects on. The chart's `hub.url`, `hub.port` and
  `networkPolicy.allowFrom` / `hubSelector` defaults are the post-rename names, so an older core
  renders a policy and a `HUB_URL` that reach nothing. On such a cluster, set those values to the old
  names explicitly rather than upgrading the plugin on its own. This boundary has nothing to do with
  `pluginApi`.

## What `pluginApi` means here

`pluginApi` in `ainsel-plugin.json` is the plugin-contract revision this build speaks — it is what the
hub compares against when it refuses an incompatible plugin with the `Incompatible` reason. The current
`pluginApi` 1.2 contract uses `X-Ainsel-Context-Token` for API and MCP caller identity; see
[the HTTP API](api-reference#signed-caller-context) and [Credentials and Access](credentials#signed-caller-context-and-key-rotation).
release-please
does **not** bump it (only `$.version` is in `extra-files`), so it moves by hand when the contract this
plugin speaks moves, and the console bundle is published against the matching
[`@ainsel/plugin-sdk`](https://www.npmjs.com/package/@ainsel/plugin-sdk).

## Where the boundaries come from

Both minimum-core boundaries were drawn by commits that first shipped in core
[v0.3.0](https://github.com/ainsel-project/ainsel/releases/tag/v0.3.0), which is why every row reads
`>= 0.3.0`:

- `530070a` — *feat(api): scope tool and skill selection to the Agent*, the hub-contract cut-over.
- `05d18f2` — *feat(chart): align component names across code, templates and values*, the hub Service
  and component-label rename.

Those two shas are the provenance of the table and live here and nowhere else in the checked
docs: the CI check
([`scripts/check-docs-versions.sh`](https://github.com/ainsel-project/ainsel-plugin-github/blob/main/scripts/check-docs-versions.sh))
rejects any bare commit sha on every other checked page, so a boundary can only ever be restated as
a released version.
