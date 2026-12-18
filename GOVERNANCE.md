# Governance

This document describes how Gouri is maintained, how decisions are
made, and how contributors can take on more responsibility. It is
intentionally lightweight: the project is young, and the process
should grow only when the community does.

## Roles

### Maintainers

Maintainers are responsible for:

- Reviewing and merging contributions.
- Keeping the verification gates green on supported platforms.
- Cutting releases and writing release notes.
- Triaging issues and security reports.
- Upholding the [Code of Conduct](CODE_OF_CONDUCT.md).

Current maintainer: [@choism4](https://github.com/choism4) (all areas,
until platform owners are appointed).

### Contributors

Anyone who opens an issue, submits a pull request, publishes a
benchmark, or reports a migration is a contributor. No permission is
needed to start.

### Platform owners

As Gouri grows beyond desktop (see [ROADMAP.md](ROADMAP.md)), each
platform adapter needs an owner who keeps its verification passing on
real hardware. A platform without an owner is experimental, and is
labeled as such.

## Decision process

1. **Small changes** (bug fixes, documentation, tests) need one
   maintainer review.
2. **Significant changes** (new APIs, plugin contracts, platform
   support, anything touching the security model) start as a public
   issue or discussion describing the problem, the proposed design,
   and how it will be verified.
3. **Principle-level tradeoffs** — anything that weakens zero-Cgo,
   slows the edit–verify loop, or changes the security posture —
   require explicit written rationale recorded in the repository
   before implementation.
4. Maintainers aim for consensus. When consensus is not reachable, the
   maintainer responsible for the affected area decides, and the
   reasoning is recorded in the relevant issue.

Decisions are made in public wherever possible. Private discussion is
reserved for security reports and conduct matters.

## Contribution path

1. Start with an issue: a bug report with reproduction steps, a
   migration report, or a benchmark others can rerun. Concrete
   evidence is the most valuable first contribution.
2. Look for issues labeled `good first issue` when available; if none
   are open, a migration or benchmark report is a good first step.
3. For code changes, keep pull requests focused, include tests or
   verification steps, and make sure `CGO_ENABLED=0` builds pass.
4. Sustained, high-quality contributions — especially owning a
   platform, a plugin, or documentation area — lead to maintainer
   invitation. There is no fixed count; trust and follow-through are
   the criteria.

## Releases and versioning

- Gouri follows [Semantic Versioning 2.0.0](https://semver.org).
- Before 1.0, minor releases (`0.x.0`) may contain breaking changes;
  each such change is called out in the release notes with migration
  guidance.
- Lockstep versioning between the Go runtime and the JS/TS packages is
  deferred until the `@gouri-apps/*` npm packages are formally
  published; until then, compat shims ship from the repository and
  generated `.gouri/tauri-compat` directory alongside the matching
  runtime commit.
- Releases ship when verification passes, not on a fixed schedule.
  Release notes state what was verified, on which platforms, and any
  known limitations.
- Supported versions for security fixes are defined in
  [SECURITY.md](SECURITY.md). Note: that table still lists the
  `v0.2.x`/`v0.1.x` lines and needs updating for current releases.

## Security

Please do not report security vulnerabilities in public issues.
Follow the disclosure process in [SECURITY.md](SECURITY.md)
(GitHub Security Advisories preferred). The security model itself
is documented in [docs/security-model.md](docs/security-model.md).

## Changes to this document

Governance changes are proposed by pull request and require maintainer
consensus. As the contributor base grows, this document is expected to
evolve — in public, like everything else.
