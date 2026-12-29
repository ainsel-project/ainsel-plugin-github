# Release

Publishing is one action: merge the release PR release-please keeps open. [`.github/workflows/release.yml`](https://github.com/ainsel-project/ainsel-plugin-github/blob/main/.github/workflows/release.yml) builds the image, signs it keyless, pushes image and chart, and prints the digest you deploy with. [`.github/workflows/ci.yml`](https://github.com/ainsel-project/ainsel-plugin-github/blob/main/.github/workflows/ci.yml) runs the same gates on every push to `main` and every PR — the docs version check (`make docs-check`, which holds every version statement in `README.md` and `docs/` to the manifest), `go vet`, `go test ./...`, the UI build and tests, the chart render tests, and the image build (built, never pushed).

## Artifacts

| Artifact | Location                                                                                                                            |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| Image    | `ghcr.io/ainsel-project/ainsel-plugin-github`, tags `<version>`, `<major>.<minor>`, `<major>`                                       |
| Chart    | `oci://ghcr.io/ainsel-project/charts/github` (`oci://ghcr.io/ainsel-project/charts` + the chart's own name from `chart/Chart.yaml`) |

## Cutting a release

Releases run the same way as in [ainsel-project/ainsel](https://github.com/ainsel-project/ainsel): [release-please](https://github.com/googleapis/release-please) reads the conventional commits on `main` and keeps a release PR open (`.github/workflows/release-please.yml`).

1. Land changes on `main` through PRs with conventional titles (`feat:`, `fix:`, `feat!:` …) — they decide the next version and become the changelog.
2. Review the release PR. Its diff is the dry run: `CHANGELOG.md`, and the version in `ainsel-plugin.json` and `chart/Chart.yaml`'s `version`/`appVersion`, all bumped together (`release-please-config.json` → `extra-files`).
3. Merge it. release-please creates the `vX.Y.Z` tag and the GitHub Release, then starts `release.yml` **on that tag** (`gh workflow run release.yml --ref vX.Y.Z`).

Publishing runs on the tag, never on `main`, because the tag ref is the signing identity installers trust (`release.yml@refs/tags/v…`, below). A tag the workflow token creates fires no push trigger, which is why the hand-off is an explicit dispatch — and why release-please runs with the workflow token, not a PAT: a PAT-pushed tag would also fire `release.yml`'s tag trigger and publish twice.

The `v` prefix is dropped, so the image tag, the chart version and the chart's `appVersion` all read `1.2.3`. `release.yml` refuses a dispatch on anything but a `v` tag, and a release whose `ainsel-plugin.json` does not name the tag's version — the version the hub shows and the plugin's API and MCP endpoint report.

Pushing a tag by hand (`git tag vX.Y.Z && git push origin vX.Y.Z`) still runs `release.yml`, for a re-publish or an emergency; bump `ainsel-plugin.json` first or the gate stops it.

## What release.yml does, in order

1. **Build and push the image** to `ghcr.io/ainsel-project/ainsel-plugin-github` via buildx, with the three tags above.
2. **Sign it** — `cosign sign --yes "$IMAGE@$DIGEST"`, keyless: the runner's GitHub OIDC identity _is_ the signing identity (`id-token: write`), so there is no private key to keep or rotate. What the signature carries is the workflow identity — this repo, this workflow, a tag starting `v`. Then **attest it**: the build ships SLSA provenance (BuildKit, `provenance: true`), and a syft-generated SPDX SBOM is attached with `cosign attest --type spdx` — both signed by the same keyless identity and bound to the same digest. Attestations are separate manifests, so they change neither the image digest nor the signature check below.
3. **Package the chart** with `--version`/`--app-version` from the tag. The chart's name is read from `chart/Chart.yaml` rather than hardcoded, so a template user who renames the chart needs no other edit.
4. **Push it** — `helm push` appends that name to the registry path, landing at `oci://ghcr.io/ainsel-project/charts/github`.
5. **Print the release record** in the job summary: the image at `ghcr.io/ainsel-project/ainsel-plugin-github@<digest>`, the chart location, and a ready-to-paste `helm install` with `--set image.digest=…`.

Two small hardening details, because a tag is attacker-supplied input: the version crosses into the shell steps as an env var and is never interpolated into a script (a tag containing `$`, a backtick or a quote cannot execute in the runner), and both the empty version and a chart name missing from `Chart.yaml` fail the job instead of publishing something vague.

## The digest is the deliverable

The digest signed in step 2 is the build output of step 1 — the same string the summary prints. Deploy by it, never by tag:

```bash
helm install github oci://ghcr.io/ainsel-project/charts/github \
  --version 1.2.3 \
  --set image.repository=ghcr.io/ainsel-project/ainsel-plugin-github \
  --set image.digest=sha256:… \
  --set target.kind=cloud
```

Tags are for humans; AInsel pins digests — the `Plugin` resource holds `spec.image.digest`, the hub routes only to pods running that digest, and the signature covers exactly what runs. The chart refuses to render without `image.digest`.

## Verifying a signature by hand

Keyless verification checks the certificate against the workflow identity, not against a key you hold:

```bash
cosign verify \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github.com/ainsel-project/ainsel-plugin-github/\.github/workflows/release\.yml@refs/tags/v' \
  ghcr.io/ainsel-project/ainsel-plugin-github@<digest>
```

The attestations are verified by the same tool, against the same identity — provenance (how and where the image was built) and the SPDX SBOM (what is inside it):

```bash
# SLSA provenance
cosign verify-attestation --type slsaprovenance \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github.com/ainsel-project/ainsel-plugin-github/\.github/workflows/release\.yml@refs/tags/v' \
  ghcr.io/ainsel-project/ainsel-plugin-github@<digest>

# SBOM (spdx-json predicate; drop --type for the human-readable form)
cosign verify-attestation --type spdx \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github.com/ainsel-project/ainsel-plugin-github/\.github/workflows/release\.yml@refs/tags/v' \
  ghcr.io/ainsel-project/ainsel-plugin-github@<digest>
```

AInsel's own install check stays signature-only (`plugins.requireSignature`); the attestations are for auditors — nothing in the deploy path consumes them, and none of the above is required for an install to go Ready.

## Who trusts it — and why an unsigned image never runs

AInsel ships `plugins.requireSignature` defaulting to **true**. An unsigned image is refused: the `Plugin` reaches `Ready=False` with reason `SignatureRejected`, and because the hub's proxy answers `404 plugin not found` for a plugin that is not available, its pages, its `/api/v1/plugins/github/api` routes and its MCP surface are all unreachable. A signing policy that fails to load fails closed the same way.

So an installer has to name the identity above in AInsel's own values. Trust this repo's release workflow:

```yaml
plugins:
  signing:
    keyless:
      - issuer: https://token.actions.githubusercontent.com
        subjectRegExp: ^https://github\.com/ainsel-project/ainsel-plugin-github/\.github/workflows/release\.yml@refs/tags/v.*$
```

or, if you would rather hold a key than an identity, put its PEM under `plugins.signing.keys` and sign your builds with it.

That regexp is exactly step 2's identity: `ainsel-project/ainsel-plugin-github`, this workflow, a tag starting `v`. Keep it narrow — an issuer plus a loose pattern trusts every workflow in every repo that can reach that issuer, and `@refs/tags/v` is what keeps a branch push from passing as a release.

`plugins.requireSignature: false` turns the check off. That is a **dev** setting for a throwaway install, not a fix for a plugin that will not verify: with the default `true` and no identity named above, nothing verifies and no plugin becomes Ready — the fix is the block above, not the switch below it. Note it is not "verify nothing": with it off, a signature that is present is still verified and the result recorded on `status.signature.verified`, but a failed verification is not fatal — the plugin still goes Ready.

## Permissions changed: approve again

Approval is an exact-set match against the permissions the manifest declares — a subset, a superset or one extra name is refused with `409`. So a release that adds a permission is not a pure image swap: the new manifest moves the `Plugin` back to `PermissionsPending` and the plugin stops serving until an admin re-approves **the whole declared set**, not just the new names.

```bash
kubectl get plugin github   # READY False, REASON PermissionsPending after the new digest lands
```

Deploy the new digest, then `POST /api/v1/plugins/github/approve-permissions` with the full set the manifest names at this version (the set is in [docs/configuration.md](configuration.md#permissions)), and watch until it reads `Ready`. On ainsel-dev that is dev first, then production — an environment left on the old approval is an environment where the plugin is not Ready, and every route the new names gate answers 403.

The manifest's names and the hub routes the client calls are pinned against each other by `internal/hub/permissions_test.go`, so a permission cannot go missing silently — only be added, and then need approving.

## Cutting a release, in short

1. Land the change on `main` through a PR; CI is green.
2. Merge the release PR release-please opened (see [Cutting a release](#cutting-a-release)).
3. Take the digest from the job summary and deploy with `image.digest` set to it — plus, once, the signing trust block above, and a re-approval of the declared permissions if the manifest changed (see above).
