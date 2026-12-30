# Installation

Installing the plugin's chart puts the service on your cluster and registers it with the hub. It
connects nothing to GitHub — the plugin never talks to GitHub, and the agents it observes are set up
by hand in AInsel ([Quick Start](quickstart#set-the-agents-up-in-ainsel-first)).

## Before you install

| Requirement        | Why                                                                                                               |
| ------------------ | ----------------------------------------------------------------------------------------------------------------- |
| AInsel hub ≥ the minimum | The hub release this plugin's contract needs — the row for this version is in [Compatibility](compatibility) |
| Helm 3, `kubectl`  | The chart is an OCI artifact next to the image                                                                    |
| AInsel's namespace | The hub is the plugin's only client; the chart's NetworkPolicy admits the hub and the event-gateway operator only |
| A StorageClass     | The plugin's store is a SQLite file on a PVC; the pod's root filesystem is read-only                             |

## Trust the signature first

`plugins.requireSignature` defaults to **true**, so an unsigned image never goes Ready: the `Plugin`
stops at reason `SignatureRejected`, and because the hub's proxy answers `404 plugin not found` for a
plugin that is not available, its pages, its API routes and its MCP surface are all unreachable. The fix
is to trust the release workflow, not to switch verification off:

```yaml
plugins:
  signing:
    keyless:
      - issuer: https://token.actions.githubusercontent.com
        subjectRegExp: ^https://github\.com/ainsel-project/ainsel-plugin-github/\.github/workflows/release\.yml@refs/tags/v.*$
```

That is the cosign keyless identity the release workflow signs with — GitHub OIDC, no private key to
keep. Prefer your own key: put its PEM under `plugins.signing.keys`. Both sides are in
[Publishing a Release](release).

## Install

Deploy the image and pin it by digest — the signature covers the digest, and the tag is never what runs:

```bash
helm install github oci://ghcr.io/ainsel-project/charts/github \
  --version <version> \
  --set image.digest=sha256:<digest> \
  --set hub.url=http://hub:8080 \
  -n ainsel
```

`--version` is the **chart** version, which the release bumps with the image; the release job
summary prints this command with both the version and the digest filled in
([Publishing a Release](release#the-digest-is-the-deliverable)).

Two values are worth a moment before you press enter:

- **`image.digest`** is required. The chart refuses to render without it.
- **`hub.url`** must be the hub's real Service name and port — `hub:8080` on a core new enough to
  have renamed it (see [Compatibility](compatibility)). `hub.port` has to be the port in `hub.url`, or the
  render refuses.

The full set is in [Configuration](configuration).

## What lands in the namespace

| Object                                    | What it is                                                                                                                                                                                            |
| ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Deployment` / `Service`                  | One pod on `service.port` (8080), read-only root filesystem, `/data` writable                                                                                                                         |
| `PersistentVolumeClaim`                   | The plugin's store, mounted at `/data` (`$DATA_DIR`)                                                                                                                                                |
| `NetworkPolicy`                           | Ingress from the hub and the event-gateway operator; egress (when `networkPolicy.egress` is on) only to the hub and DNS — the plugin makes no other outbound calls                                     |
| `Plugin` `github`                         | The registration the hub reads: manifest, digest, permissions                                                                                                                                 |
| caller-key Secret reference               | Optional, read-only mount at `/etc/ainsel/plugin-key`; the operator provisions `ainsel-plugin-github-key` and the chart does not create or replace its key material |

The chart creates no Secret, ServiceAccount, or Kubernetes-API egress: the observation-only plugin holds
no GitHub credential and writes nothing back to the cluster. For `pluginApi` 1.2, protected API and MCP
requests require a valid signed caller-context token and return 401 until the key is available. The verifier
reads `current` and `previous` during verification so rotation does not require a pod restart; pre-1.2 manifests
keep legacy headers. See [Credentials and Access](credentials#signed-caller-context-and-key-rotation).

## Check it went Ready

```bash
kubectl get plugin github -n ainsel
```

The `REASON` column tells you what it waits on:

| Reason                | Meaning and fix                                                                   |
| --------------------- | --------------------------------------------------------------------------------- |
| `PermissionsPending`  | An admin approves exactly the permissions the manifest declares — the set is in [Configuration](configuration#permissions) |
| `NoVerifiedEndpoints` | No pod is running the registered digest; check the pod and the digest             |
| `SignatureRejected`   | The image is signed by an identity you have not trusted; add the policy above     |
| `Unreachable`         | The hub cannot reach the pod; check `hub.url`, the Service, and the NetworkPolicy |
| `InvalidManifest`     | The image carries a manifest the hub cannot parse — usually a bad build           |
| `Incompatible`        | The plugin's `pluginApi` is newer than this hub speaks; upgrade the hub           |

A `404 plugin not found` from the console for any of the plugin's pages means the same thing as any row
above: the plugin is registered but not available.

## Upgrading

```bash
helm upgrade github oci://ghcr.io/ainsel-project/charts/github \
  --version <version> \
  --set image.digest=sha256:<new-digest> -n ainsel
```

Then watch it go Ready again. Two upgrade notes matter more than the rest:

- **A permission change is a two-step rollout.** Approval is an exact-set match against what the
  manifest declares, so a release that changes the permission set moves the `Plugin` back to
  `PermissionsPending` and the plugin stops serving until an admin re-approves **the whole declared
  set**, not only the new names.
- **The store migrates forward.** Opening the SQLite file adds what a newer release needs and drops
  only the tables it no longer reads (a release that removed the legacy `installs` table drops it on
  open and keeps the subject cache and the observed groups). Snapshot the volume before you roll an
  image back.

After upgrading, set the observed groups again only if you changed them; the list lives on the PVC and
survives an upgrade.

## On a dev cluster

Install the chart in this checkout rather than the released `oci://` one, and turn signature
verification off for that install only:

```bash
helm upgrade --install github ./chart \
  --set image.digest=sha256:<digest> \
  --set hub.url=http://hub:8080 \
  -n ainsel
```

with `plugins.requireSignature: false` in the hub's values. The full loop — build, push, take the
digest, deploy, approve, watch — is
[AInsel's development loop](https://github.com/ainsel-project/ainsel/blob/main/docs/writing-a-plugin.md#the-development-loop),
and [Development](development) has this repo's half of it.

## Uninstalling

```bash
helm uninstall github -n ainsel
```

There are no hub resources to remove first — the plugin never created any. The PVC is not annotated to
survive, so the uninstall takes it with the release: the observed-groups list and the subject cache go
with it; snapshot the volume first if they matter to you.
