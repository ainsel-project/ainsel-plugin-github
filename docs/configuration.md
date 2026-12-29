# Configuration

Two layers, and the plugin's one setting:

| Layer            | Changed by                   | When it takes effect        | Where                 |
| ---------------- | ---------------------------- | -------------------------- | --------------------- |
| **Chart values** | Whoever deploys it           | On the next `helm upgrade` | `chart/values.yaml`   |
| **Environment** | The chart, from those values | On pod start               | Rendered into the pod |
| **Observed groups** | An admin, in the console or over MCP | On the next request — read every time | Settings page, `observe_get` / `observe_update` |

## Environment

The binary reads five variables. The chart renders all of them; setting them by hand is how you run the
plugin outside Kubernetes.

| Variable             | From               | What it does                                                                                                       |
| -------------------- | ------------------ | ------------------------------------------------------------------------------------------------------------------ |
| `PORT`               | `service.port`    | The port to listen on — the container port, the Service port and the NetworkPolicy's port all render from that one value |
| `HUB_URL`            | `hub.url`         | Where to reach the hub. **Empty means standalone**: the UI, manifest and health check are served, and every hub-backed read answers `503 hub not configured` |
| `DATA_DIR`           | Fixed to `/data`  | Where SQLite lives. The pod's root filesystem is read-only, so this volume is the only place it may write          |
| `GITHUB_TARGET_KIND` | `target.kind`     | `cloud` or `enterprise` — which GitHub the links point at                                                          |
| `GITHUB_HOST`        | `target.host`     | The GitHub Enterprise Server host, without scheme. Required when the kind is `enterprise`                          |

`target.kind` and `target.host` answer "which GitHub": every issue, pull request and repository the
plugin shows is linked back there. A kind other than those two is refused at render time, because an
unknown kind would read as `cloud` at runtime.

## Chart values

| Value                         | Default                              | Notes                                                                                                                                                             |
| ----------------------------- | ------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `image.digest`                | `""` — **required**                  | The chart refuses to render without it. AInsel's `Plugin` resource pins by digest, so a signed release binds to exactly what runs                                |
| `imagePullSecrets`            | `[]`                                 | Set them here: the pod uses the chart's own ServiceAccount, so secrets on the namespace's default one do not apply                                                |
| `service.port`                | `8080`                               | The one port this chart owns                                                                                                                                    |
| `hub.url` / `hub.port`        | `http://hub:8080` / `8080`           | The hub's real Service name and port — the defaults are the post-rename names a core release named in [Compatibility](compatibility) needs; `hub.port` must be the port in `hub.url`, or the render refuses the mismatch, since an egress rule for another port would deny the calls `HUB_URL` points at |
| `target.kind` / `target.host` | `cloud` / `""`                       | See above                                                                                                                                                        |
| `persistence.enabled`         | `true`, `1Gi`, default StorageClass  | The plugin's store. Uninstalling **deletes** it; see [Installation](installation#uninstalling)                                                                 |
| `plugin.create`               | `true`                               | Renders the `ainsel.dev/v1alpha1` `Plugin` resource. Turn off when the CR is managed elsewhere                                                                  |
| `plugin.disabled`             | `false`                              | Registers the plugin but leaves it off                                                                                                                           |
| `plugin.approvedPermissions`  | `[]`                                 | Permissions granted without an admin approving each. Empty leaves the list off the resource                                                                    |
| `plugin.groupAccess`         | `[]`                                 | Unused by the observation path: every hub read is made as the caller the hub forwards, so the plugin acts for no background identity. Empty by default is right  |
| `networkPolicy.enabled`       | `true`                               | Only the hub and the event-gateway operator may reach the port; anything else reaching the plugin directly would bypass the hub's authentication and filtering   |
| `networkPolicy.egress`        | `true`                               | Adds the `Egress` type with rules for the hub and DNS only — the plugin makes no other outbound call. Turning it off drops the type and both rules               |
| `resources`                   | `10m`/`32Mi` requests, `128Mi` limit |                                                                                                                                                                 |

There is no `appSecret`, no App-secret RBAC and no Kubernetes-API or GitHub egress: the plugin holds no
credential. A chart carrying those values from an older release should drop them on upgrade.

## Permissions

The plugin declares `invocations:read`, `observability:read`, `agents:read` — three permissions, each one
internal hub read mapped by the hub's plugin route gate:

| Permission          | Hub read                                                            |
| ------------------- | ------------------------------------------------------------------- |
| `invocations:read`  | The runs (`/api/v1/invocations`, and the event payloads behind them) |
| `observability:read`| The token metrics that price a run                                  |
| `agents:read`       | The agent list the observed groups filter                           |

There is no groups permission in the hub's vocabulary, and none is needed: the plugin filters the agent
list by the observed group names rather than reading the groups.

Until an admin approves exactly that set the `Plugin` sits at `PermissionsPending`. Approval is an
exact-set match, so a release that changes the set is a two-step rollout — see
[Installation](installation#upgrading).

## Observed groups

The Settings page holds the plugin's one setting: the AInsel group names it observes.

| Property       | Behaviour                                                                                                                       |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Who edits      | Admins only — over the Settings page or with `observe_update`. Others see the list read-only                                       |
| Shape of a save | The whole list: `PUT /api/observe` with `{"groups": […]}` replaces the stored list; an omitted group stops being observed          |
| Storage        | Trimmed, deduplicated, sorted, in the store's `observed_groups` table; read on every request, so a save takes effect at once       |
| Unknown names  | Stored, and answered with **warnings** naming the groups no agent is visible in — a calm notice, not an error                     |
| Visibility     | Per caller: a group the caller may not read names no agent, so its runs stay off that caller's pages with no error                |

The add control on the Settings page offers the groups the hub lists for the caller; a name typed by
hand works too.

## What is deliberately not configurable

- **The read path.** Which routes exist and what they answer are code; the manifest's paths are checked
  against the mounts at start.
- **The role vocabulary.** A role is a suffix of an agent's display name — `refiner`, `developer`,
  `reviewer` — with no setting beside it. Rename the agent in AInsel to change its role.
- **The links.** They come from `target.kind` / `target.host`, the chart's answer, not from anything an
  admin could type per group.
