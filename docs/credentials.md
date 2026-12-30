# Credentials and Access

The plugin holds **no credentials at all** — no GitHub App keys, no tokens, no webhook secrets, no model
keys. That is the design: it observes, and observation needs only AInsel's own record of runs, read as
the caller. The hub's caller-context signing key is mounted separately; it is not GitHub App key material.

### Signed caller context and key rotation

For `pluginApi` 1.2, `X-Ainsel-Context-Token` is the caller identity for API and MCP requests. The verifier
uses the raw bytes in the operator-provisioned `ainsel-plugin-github-key` Secret, mounted read-only at
`/etc/ainsel/plugin-key`, and accepts `current` and `previous` during rotation. It re-reads both slots during
verification, so a rotation needs no pod restart. A missing or invalid token returns 401; pre-1.2 manifests
keep the legacy-header contract. `X-Ainsel-Credential` remains the separate hub-callback credential.

## What that means per secret you might expect

| Secret                          | Where it lives instead                                                                |
| ------------------------------- | --------------------------------------------------------------------------------------- |
| GitHub App private keys         | Nowhere in the plugin. App installations are yours; the plugin never reads, mints or stores a key |
| GitHub App installation tokens | Minted **outside the plugin** — a token source you run yourself feeds the agents, which use them through `github-mcp-server`. Nothing here hands one out, and there is no `git_token` |
| Connector webhook secrets      | The hub, on the connector you set up by hand; shown once, at creation                    |
| Model keys                      | The hub, as per-agent secrets, entered per agent in the AInsel console                    |

## What the plugin can read, and as whom

Every hub read is made **as the caller** whose credential the hub forwarded with the request. The three
permissions the plugin declares (`invocations:read`, `observability:read`, `agents:read` — the exact set
is in [Configuration](configuration#permissions)) gate those reads in the hub's own plugin route gate.
Two consequences:

- A caller sees what the hub would show *them*: a group they may not read contributes no agents, so no
  runs from it appear for them — with no error.
- A request with no forwarded credential is refused with 401 rather than answered from the plugin's own
  identity. There is no background identity, no group access the plugin acts as, and nothing for a
  misconfigured deployment to leak.

## What the plugin can write

Only its own store: the observed-groups list (`PUT /api/observe` / `observe_update`, admin only) and the
event-subject cache. It writes nothing to the hub, creates no AInsel resources, and touches no Secret.
There is no Kubernetes API access and no egress to GitHub in the chart — a compromised plugin pod can
reach the hub and nowhere else (when `networkPolicy.egress` is on).

## The agents' credentials, outside the plugin

The observed agents' GitHub access is yours to arrange, and none of it passes through here:

1. Each org's GitHub App(s) are yours to create and install; their **installation tokens** are minted
   outside the plugin — for example by a CronJob that refreshes tokens from the App keys it holds.
2. The agents use those tokens with `github-mcp-server`, not with anything this plugin serves.
3. Rotating an App key or a token touches nothing here — the plugin never had a copy.

The credential-adjacent things in the plugin are the caller's own credential, carried through the hub
proxy on each request and never stored, and the caller-context signing key mounted from the operator's Secret.
