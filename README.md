# AInsel GitHub Plugin

[![CI](https://github.com/ainsel-project/ainsel-plugin-github/actions/workflows/ci.yml/badge.svg)](https://github.com/ainsel-project/ainsel-plugin-github/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/ainsel-project/ainsel-plugin-github)](https://github.com/ainsel-project/ainsel-plugin-github/releases/latest)
[![License](https://img.shields.io/github/license/ainsel-project/ainsel-plugin-github)](LICENSE)
[![Docs](https://img.shields.io/badge/docs-GitHub%20Pages-0075ca)](https://ainsel-project.github.io/ainsel-plugin-github/)

**[AInsel](https://github.com/ainsel-project/ainsel)** runs software work with teams of coding agents on your own Kubernetes. This plugin is the GitHub face of that work, **observation only**: it shows the work the hand-made AInsel agents did on GitHub — the live board, the work view, per-run cost and a link back to the page — for the AInsel groups an admin lists in its Settings or over MCP. It creates no agents, serves no agent GitHub tools, and never calls GitHub itself: everything it shows is read from AInsel's own record of runs, made as the caller who asked.

The agents are set up **by hand** in AInsel — one group per GitHub org, a connector and an org webhook for it, agents named by role per repo — and GitHub App installation tokens for those agents are minted outside this plugin (see [Quick Start](docs/quickstart.md#set-the-agents-up-in-ainsel-first)).

```mermaid
sequenceDiagram
    participant GH as GitHub
    participant H as AInsel hub
    participant A as Hand-made agents (refiner / developer / reviewer)
    participant P as This plugin
    GH->>H: org webhook (issue opened, pull opened, mention)
    H->>A: wake it on a trigger you set up
    A->>GH: github-mcp-server, with tokens minted outside the plugin
    participant U as You
    U->>P: pages, HTTP API or MCP tools: what did the agents do?
    P->>H: read runs, agents and events, as the caller
```

What you get in the console: the [Live board](docs/live-board.md) (the last 24 hours of the observed groups' runs) and the [work view](docs/work-view.md) (every thread AInsel touched, grouped by repo, with each run's cost). The same reads are six MCP tools ([MCP Tools](docs/mcp-tools.md)) and the same six HTTP routes ([HTTP API](docs/api-reference.md)) — every API route has an MCP tool.

## Before you start

- [ ] **AInsel hub at the minimum release named in [Compatibility](docs/compatibility.md) or newer.**
- [ ] **`plugins.requireSignature` trusts this repo's release identity** (or is `false` on a throwaway dev install) — an unsigned image never goes Ready. Policy in [Installation](docs/installation.md#trust-the-signature-first).
- [ ] **Helm 3 and `kubectl`** pointed at the cluster, AInsel's namespace, and a StorageClass (the plugin's store is a SQLite file on a PVC).
- [ ] **The agents set up by hand in AInsel**, if you want the board to show something: see the section above and [Quick Start](docs/quickstart.md).

## Quick start

1. **Install the chart, pinned by digest** — the signature covers the digest, never the tag. The digest is in the release's job summary.

   ```bash
   helm install github oci://ghcr.io/ainsel-project/charts/github \
     --version <version> \
     --set image.digest=sha256:<digest> \
     --set hub.url=http://hub:8080 \
     -n ainsel
   ```

   Deploy it **in AInsel's namespace**: the hub is the plugin's only client.
2. **Approve the declared permissions** — until an admin approves exactly that set the `Plugin` sits at `PermissionsPending` (the list is in [Configuration](docs/configuration.md#permissions)).
3. **Set the observed groups** — open the console's **GitHub → Settings** page and save the group names, or call `observe_update` over MCP (admin only). Unknown names are stored and answered with warnings.
4. **Watch the work** — the **Live** page shows the observed groups' runs; **Issues & PRs** lists every thread they touched with its cost. From chat, the same list is one tool call away:

   ```
   github_list_work
   ```

The same steps, screen by screen, are [Quick Start](docs/quickstart.md).

## Where to go next

| You want to…                                | Read                                                   |
| ------------------------------------------- | ------------------------------------------------------ |
| Understand what the plugin is before installing | [Overview](docs/overview.md)                        |
| Install it, or upgrade it safely            | [Installation](docs/installation.md)                   |
| Set up the agents it observes, and the groups | [Quick Start](docs/quickstart.md)                   |
| Know what each tool does and who may call it | [MCP Tools](docs/mcp-tools.md), [HTTP API](docs/api-reference.md) |
| Debug a silent install or an empty board    | [Troubleshooting](docs/troubleshooting.md)             |
| Choose between this and the Forgejo sibling plugin | [Compared with the Forgejo plugin](docs/vs-forgejo.md) |
| Work on the plugin itself                  | [Architecture](docs/architecture.md), [Development](docs/development.md), [Release](docs/release.md) |

The full documentation source is [`docs/`](docs/), published at **[ainsel-project.github.io/ainsel-plugin-github](https://ainsel-project.github.io/ainsel-plugin-github/)**; [`docs-site/README.md`](docs-site/README.md) explains how the site is built and what its tests hold `docs/` to.

## Status

Needs a recent AInsel hub — the minimum release per plugin version is in [docs/compatibility.md](docs/compatibility.md). Built against the plugin contract as implemented (phases 1–6) and the published [`@ainsel/plugin-sdk`](https://www.npmjs.com/package/@ainsel/plugin-sdk).
The UI package remains at SDK 1.1.0.
The backend manifest contract is pluginApi 1.2. What still waits on the platform is listed in [Architecture → What still waits on the platform](docs/architecture.md#what-still-waits-on-the-platform).

## References

- [Plugin Reference](https://github.com/ainsel-project/ainsel/blob/main/docs/plugin-reference.md) — the manifest and hub contract, status reasons.
- [Author Guide](https://github.com/ainsel-project/ainsel/blob/main/docs/writing-a-plugin.md) — [the development loop](https://github.com/ainsel-project/ainsel/blob/main/docs/writing-a-plugin.md#the-development-loop), tool audiences, uninstall semantics.
- [Template](https://github.com/ainsel-project/ainsel-plugin-template) — the starting point for a new AInsel plugin; this repo descends from it.
- [AInsel](https://github.com/ainsel-project/ainsel) — the hub, the console and the agents this plugin observes.
