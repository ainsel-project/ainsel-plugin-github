# Troubleshooting

Three questions answer most of what goes wrong, in this order:

1. **Is the pod Ready?** Nothing else is worth checking until it is.
2. **Are the groups observed?** The Live page, the work view and the tool answers say so with a `reason`
   when no group is observed yet.
3. **Has an event arrived, and woke a run?** That happens outside this plugin — on the GitHub webhook
   and the hand-made agents. The plugin shows runs AInsel recorded; it cannot make one happen.

## The pod is not Ready

See [Installation](installation#check-it-went-ready) for the reasons and their fixes. The two that are not the
image's fault: a PVC that cannot bind (no default StorageClass — set `persistence.storageClass`), and a
`Plugin` resource the hub will not accept because the digest in `image.digest` does not match what the release
published.

## The board is empty, or shows less than you expect

| What you see                        | What it means                                                                                             |
| ------------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| A `reason` naming the Settings page  | No group is observed yet — save the groups in **GitHub → Settings** or with `observe_update`                 |
| "Could not reach work API"           | The hub is unreachable, or `HUB_URL` is unset — see [Live board](live-board#when-it-is-empty-or-wrong)      |
| No runs, but the agents did work     | Their agents' group is not on the observed list, or the runs are older than the window                      |
| A group saved but nothing appears     | The save answered a warning for it: no agent visible in that group for you — check the group's agents' names and your visibility |
| A run with no thread link            | Its event is past the hub's retention, so the subject is gone. The run is real; the page is not               |
| A cost of `—`                         | Nothing measured it. Unpriced runs are named as such and never added as zero                                 |
| An agent shows an empty role          | Its display name carries no role suffix (`refiner`, `developer`, `reviewer`) — rename the agent in AInsel     |

## Saving the observed groups fails

| It says                    | What is actually missing                                                                                          |
| -------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `403 admin only`            | The caller is not an admin — the group list decides what every reader sees, so only an admin may write it          |
| `401`                       | The request arrived with no forwarded credential; calls through the hub's proxy carry the caller's                  |
| `invalid body`              | The save was not a JSON object with a `groups` array                                                                |
| A warning naming a group    | Nothing to fix in the save: the name is stored, but no agent visible to you lives in that group. Check the group's agents, or your access to it |

A refused save stores nothing; the stored list is the last successful one.

## Nothing woke — check the other side of the fence

The plugin never receives an event, so a missing run is a gap in AInsel's record, not in this plugin.
Work the chain backwards from the run you expected:

1. **AInsel's invocations.** Is there a run for the agent at all? If not, nothing will show here either.
2. **The connector's deliveries.** On GitHub's org webhook settings: recent deliveries, and what the
   connector answered. A `401`/`403` there is a secret mismatch; a `404` is the wrong endpoint.
3. **The agent's triggers.** The wake rules are yours, set up by hand — a trigger that points at a
   deleted agent wakes nothing.
4. **The agent's name.** Once a run exists, the plugin lists it whatever the name says; a missing role
   only affects the role column, not whether the run appears — as long as its group is observed.

## After an upgrade

- **New permissions.** If the release changed the set, the `Plugin` resource's list is behind the manifest
  and the hub refuses the new calls until an admin approves the new set. See
  [Installation](installation#upgrading).
- **The legacy `installs` table is gone.** A release that removed the old provisioning drops the table on
  open; the subject cache and the observed groups are untouched. Snapshot the volume before rolling an
  image back.
- **The hub moved its Service name** (`hub-backend` → `hub`) at a core release named in
  [Compatibility](compatibility). On a cluster that has not upgraded its core, set `hub.url`, `hub.port`
  and the NetworkPolicy selectors to the old names explicitly rather than upgrading the plugin alone.

## Reading the log

The plugin logs by prefix, and the prefixes tell you which part is talking:

| Prefix                               | From                                                                      |
| ------------------------------------ | ------------------------------------------------------------------------- |
| `store:` / `api:`                     | SQLite and routes — a failed read names the query and the directory         |

It holds no secrets to leak, and it does not log credentials.

## Asking for help

Include: the plugin version and the hub revision, `target.kind` (cloud or which Enterprise host), the
observed-groups list (names only), and the `api:` lines from the last failure. For anything about a
specific run, the run's id and the issue or pull's URL.

Open an issue at
[`ainsel-project/ainsel-plugin-github`](https://github.com/ainsel-project/ainsel-plugin-github/issues). Redact
repository names if they are private.
