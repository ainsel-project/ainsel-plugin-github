# Contributing to the AInsel GitHub Plugin

Thank you for contributing. This repository is Apache-2.0 licensed. Please read
the [Code of Conduct](CODE_OF_CONDUCT.md) and
[Security Policy](SECURITY.md) before participating.

## Reporting problems and asking questions

Use the bug and feature issue templates in `.github/ISSUE_TEMPLATE/` so reports
contain the information maintainers need. For questions, general help, and
other non-bug discussions, use [GitHub Discussions](https://github.com/ainsel-project/ainsel-plugin-github/discussions).
Repository administrators must enable Discussions for that contact link to work;
see the settings note below.

## Development

The [Development guide](docs/development.md) is the source of truth for the
toolchain and for build, test, local-run, and documentation-check commands.
Its **Commands** and **Testing** sections include `make test`, `make build`,
`go vet ./...`, and the chart and docs checks. Follow that guide rather than
maintaining a conflicting command list in this file; update the guide when a
command changes.

## Pull requests and commits

- Create a `type/description` branch from the latest `main`; keep one logical
  change per branch and do not commit directly to `main`.
- Use [Conventional Commits](https://www.conventionalcommits.org/), such as
  `feat:`, `fix:`, `docs:`, or `chore:`. release-please reads these commits
  when determining releases and changelog entries.
- Sign every commit with `git commit -s`, producing a
  `Signed-off-by: Name <email>` trailer. This is the project's DCO
  certification of origin. There is no CLA.
- Open a pull request against `main` using
  [the pull request template](.github/pull_request_template.md), include a
  link to the relevant issue, and describe how you tested the change.
- Leave merging to a maintainer. Keep security-sensitive changes consistent
  with the [Security Policy](SECURITY.md).

## Security-sensitive contributions

This plugin handles GitHub App private keys in Kubernetes Secrets and hands
agents installation tokens and `git_token`s. Do not commit real credentials or
include them in public logs, examples, or issue reports. Redact tokens and other
secrets before posting them; see [SECURITY.md](SECURITY.md) for the reporting
process.

## Repository settings for maintainers

Adding community files does not change repository settings. A repository
administrator must separately:

- Enable **Private vulnerability reporting** under **Settings → Security** so
  reporters can use the private channel described in `SECURITY.md`.
- Enable **Discussions** under **Settings → General → Features** so the
  question contact in `.github/ISSUE_TEMPLATE/config.yml` works.
