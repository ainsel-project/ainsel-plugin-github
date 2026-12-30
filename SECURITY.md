# Security Policy

## Supported versions

Only the latest release of this plugin is supported with security fixes. No
backport policy has been adopted; older releases do not receive security fixes
unless a backport policy is explicitly defined.

| Version | Supported |
| --- | --- |
| Latest release | Yes |
| Older releases | No |

## Reporting a vulnerability

**Do not open a public issue for a security vulnerability.** Use
[GitHub private vulnerability reporting][pvr] on the repository's Security tab
(Settings → Security → “Private vulnerability reporting”), or open a draft
security advisory if that form is unavailable. Repository administrators must
enable private vulnerability reporting; adding this file does not change the
setting.

We aim to acknowledge a report within **5 business days**. After a fix is
available, we will coordinate the disclosure timeline with the reporter; there
is no automatic public embargo.

Include the affected plugin version, the potential impact, and steps to
reproduce the problem when possible. Do not include GitHub App private keys,
installation tokens, `git_token`s, or other credentials in public issues or
advisories. Redact secrets from logs and examples before sharing them.

Supply-chain findings — a moved action tag, a build path that lets an
attacker-influenced input into the release workflow, a signing or attestation
gap — are exactly the reports we want here. The release pipeline signs every
image keyless and attaches SLSA provenance and an SPDX SBOM; see
[`docs/release.md`](docs/release.md) for what an installer should verify.

[pvr]: https://docs.github.com/en/code-security/getting-started-with-security/privately-reporting-a-security-vulnerability

## Repository and plan limits

Repository settings and organization plan features are separate from this
policy. In particular, private vulnerability reporting must be enabled by a
repository administrator. Secret scanning and other GitHub security features
depend on the organization's plan; do not assume that a feature is available
just because a workflow mentions it.

CodeQL analysis runs but only tolerates upload errors until the required
plan and settings are in place (see `.github/workflows/codeql.yml`). Two gates
also depend on third-party services: `pnpm audit` needs the npm registry's
audit endpoint, and `govulncheck` needs the Go vulnerability database. Read the
job log before treating either as a security result.

## Hardening already in place

- All third-party workflow actions are pinned by commit SHA (kept fresh by
  Dependabot's `github-actions` ecosystem) — a moved tag cannot silently
  change what the release job runs.
- Dockerfile base images are pinned by digest.
- `govulncheck` (Go, blocking) and `pnpm audit --audit-level=high` (JS) run in
  CI; CodeQL runs on push/PR/weekly.
- Release images are signed with cosign using keyless signing and carry provenance + SBOM
  attestations; AInsel installs refuse unsigned images by default.
