# Compared with the Forgejo Plugin

The sibling plugin, [ainsel-plugin-forgejo](https://github.com/ainsel-project/ainsel-plugin-forgejo),
serves the same console job — live board, work view, cost and links back to the forge — for a Forgejo
instance. What is the same, and what a reader actually chooses between:

| | This plugin | The Forgejo plugin |
| --- | --- | --- |
| **Target** | github.com, or one GitHub Enterprise Server host | One Forgejo instance (its base URL) |
| **GitHub/Forgejo side** | You set up **by hand**: a group per org, a connector and an org webhook, agents named by role per repo, installation tokens minted outside the plugin | Set up by hand, the same shape |
| **Credential the plugin holds** | None — it never calls the forge | None — it never calls the forge |
| **Doing the work** | The agents use `github-mcp-server` with tokens minted outside the plugin | The agents use their own forge tools with tokens minted outside the plugin |
| **What the plugin serves** | Six MCP tools — the live reads plus the observed groups | The same observation shape |
| **Namespaces** | Tool names read `github_*` | Tool names read `forgejo_*`, so the two plugins cannot collide in one AInsel |

**What is the same:** the shape — a store of observed groups, editable in the console or over MCP
(`observe_get` / `observe_update`, admin only), agents filtered by those group names, runs read as the
caller, the role spelled by the agent's name suffix, links built from the configured target, and the rule
that only work an AInsel run touched is listed.

Two installs can live side by side in one AInsel — they name their tools differently and neither reads
the other's work.

> This page is a cross-repo claim and it can go stale. The Forgejo plugin's own README and docs are the source
> of truth; if the two disagree, fix this page.
