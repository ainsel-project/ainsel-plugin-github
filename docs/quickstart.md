# Quick Start

From a cluster to a board that shows your GitHub work, in two halves: first the agents, set up by hand
in AInsel; then the plugin, told which groups to observe.

**You need:** a Kubernetes cluster running an AInsel hub at least at the minimum this plugin needs —
the release is the row for this version in [Compatibility](compatibility) — `helm` and `kubectl`
pointed at it, and admin rights on the GitHub orgs you want to observe.

## Set the agents up in AInsel first

The plugin creates nothing. The agents it observes are yours, built by hand in AInsel:

1. **One AInsel group per GitHub org** you want to work on.
2. **A connector for the group, and an org webhook on GitHub.** In AInsel, create the GitHub
   connector and note its webhook URL and secret; on GitHub, point the org's webhook at that URL with
   that secret. That is the event path — GitHub events arrive at AInsel through the connector.
3. **One agent per repository per role** — a refiner, a developer and a reviewer — each **named by its
   role**: the plugin reads the role from the agent's display name suffix (`refiner`, `developer`,
   `reviewer`; a name with no suffix is listed with an empty role). Give each the persona, model and
   triggers you want; the plugin neither files nor touches any of it.
4. **GitHub App installation tokens minted outside the plugin.** The agents work on GitHub through
   `github-mcp-server` with tokens from a token source you run yourself (for example a CronJob that
   refreshes installation tokens); the plugin holds no App keys and hands out no tokens.

## 1. Install the chart

Deploy the image, and pin it by digest — the signature covers the digest, never the tag:

```bash
helm install github oci://ghcr.io/ainsel-project/charts/github \
  --version <version> \
  --set image.digest=sha256:<digest> \
  --set hub.url=http://hub:8080 \
  -n ainsel
```

`<version>` is the chart version and `<digest>` the image digest — the release's job summary prints
this command with both filled in ([Publishing a Release](release#the-digest-is-the-deliverable)).
`hub.url` is the hub's Service name and port in AInsel's namespace; `hub.port` must name the same
port, or the render refuses. The full set of values is in [Installation](installation) and
[Configuration](configuration).

## 2. Confirm the plugin is Ready

```bash
kubectl get plugin github -n ainsel -o jsonpath='{.status}'
```

A `phase: Ready` is all the console needs. If it does not go Ready, the reasons in that status say why
([Installation](installation) lists them) — the usual first stop is approving the declared
permissions, the exact set in [Configuration](configuration#permissions).

## 3. Set the observed groups

The plugin observes the AInsel groups whose names you list. Either:

- **In the console:** open **GitHub → Settings**, add the group names (the add control offers the
  groups the hub lists for you), and save. The save sends the whole list; an admin only, read-only
  for others. Warnings name any stored group that holds no agent visible to you.
- **Over MCP:** an operator calls `observe_update` (admin only) with the full list — see
  [MCP Tools](mcp-tools).

A name that holds no agent is stored anyway and answered with a warning; it simply shows no runs.

## 4. Verify

Open an issue on one of the observed orgs' repositories, or wake an agent another way. Within a moment
or two a run should appear on the **Live** page. Then:

- **Issues & PRs** lists every issue and pull request your agents ran on, with each run's cost and
  the page on GitHub.
- From chat, the same list is one tool call away:

```
github_list_work
```

If the board says nothing is observed, the pages and the tool answers say so with a `reason` naming
the Settings page — that is the sign step 3 has not happened yet. If events arrive but no run appears,
[Troubleshooting](troubleshooting) walks the chain from the GitHub webhook to the run.
