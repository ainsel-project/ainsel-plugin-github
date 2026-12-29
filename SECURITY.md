# Security Policy

## Reporting a vulnerability

Please report security vulnerabilities in this plugin **privately**, not in a
public issue: use [Private vulnerability reporting][pvr] on the repository's
Security tab (Settings → Security → "Private vulnerability reporting", enabled
once the repo is public), or open a draft security advisory if you cannot
reach that form. We aim to acknowledge within 3 business days.

[pvr]: https://docs.github.com/en/code-security/getting-started-with-security/privately-reporting-a-security-vulnerability

Supply-chain findings — a moved action tag, a build path that lets an
attacker-influenced input into the release workflow, a signing or attestation
gap — are exactly the reports we want here. The release pipeline signs every
image keyless and attaches SLSA provenance and an SPDX SBOM; see
[`docs/release.md`](docs/release.md) for what an installer should verify.

## Known plan-level limits

While this repository is private and the organization has no GitHub Advanced
License, GitHub's secret scanning push protection and private vulnerability
reporting are unavailable; both are on the publication checklist, and secret
scanning is to be enabled at the organization level so every plugin repo
inherits it. CodeQL analysis runs but only tolerates upload errors until then
(see `.github/workflows/codeql.yml`) — publication checklist item: delete those
`continue-on-error` lines, or the checks named in branch protection stay green
no matter what CodeQL finds.

Two gates depend on a third-party service being reachable, so a red there can be
liveness rather than a finding: `pnpm audit` needs the npm registry's audit
endpoint (both required CI checks call it), and `govulncheck` needs the Go
vulnerability database. Read the job log before treating either as a security
result.

## Hardening already in place

- All third-party workflow actions are pinned by commit SHA (kept fresh by
  Dependabot's `github-actions` ecosystem) — a moved tag cannot silently
  change what the release job runs.
- Dockerfile base images are pinned by digest.
- `govulncheck` (Go, blocking) and `pnpm audit --audit-level=high` (JS) run in
  CI; CodeQL runs on push/PR/weekly.
- Release images are signed with cosign keyless and carry provenance + SBOM
  attestations; AInsel installs refuse unsigned images by default.
