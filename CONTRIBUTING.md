# Contributing

Thanks for helping improve Kikoto. This project is still evolving quickly, so
small, focused changes are easiest to review and keep stable.

## Before Changing Code

Read the public docs that match the area you are changing:

- Architecture changes: `docs/architecture/`
- User-facing behavior: `docs/user/` and `docs/user/en/`
- Runtime or deployment behavior: `docs/operations/`
- Development workflow: `docs/development/`
- Security-sensitive implementation: `docs/security/` and
  `docs/development/security.md`
- Major design decisions: `docs/decisions/`

## Core Rules

- Keep metadata sources and file sources separate.
- Do not split one work into separate identities per source.
- Do not commit runtime data, local media, cached covers, SQLite databases,
  secrets, or personal source details.
- Update public documentation when behavior changes.
- Keep changes scoped to the feature or fix being implemented.

## AI-Assisted Contributions

You may use AI tools, and you remain accountable for every change you submit,
whatever produced it. Understand each change well enough to explain it and
answer review questions about it. Review your own diff before requesting
review. Never put credentials, private source details, real databases, or
personal media into prompts to external AI tools. Keep AI-assisted changes as
small and focused as any other change.

## Commit Messages

Use:

```text
<type>(scope): <description>
```

Examples:

```text
feat(player): add queue controls
fix(scan): skip unavailable folders
docs(sources): describe health checks
```

## Security Reports

Do not disclose suspected vulnerabilities in public issues, discussions, or
pull requests. Follow the private reporting process in the
[Security Policy](SECURITY.md).

## Issues And Pull Requests

Use the Bug report or Feature request form when it matches your report. Bug
reports should include the server/client version, relevant deployment and device
details, reproduction steps, and expected and actual behavior. Redact diagnostics;
never attach a real database, private configuration, or personal media.

An issue without activity for 30 days receives the `inactive` label and a
notice, and closes 10 days later unless someone comments. An issue labeled
`needs-more-info` closes once it has had no activity for 30 days. Issues that
are labeled `enhancement` or `help wanted`, assigned, or in a milestone stay
open. Bug and feature issue templates receive their matching labels, and issue
content can add `documentation` or `question`. Pull requests receive labels
for changed areas such as `go`, `javascript`, `docker`, `github_actions`, and
`documentation`. Pull requests are never closed automatically.

The [PR template](.github/pull_request_template.md) asks for:

- The change and its motivation, including before/after behavior for a fix.
- Relevant Makefile validation targets and results, with an explanation for
  checks that were not run.
- Upgrade impact: migrations, configuration, compatibility, or required operator
  actions. Write `None` when there is no upgrade impact.

Keep the template's `kikoto` section markers; headings and prose may use any
language. For PRs targeting `main`, the PR Description check rejects sections
containing only comments, headings, or empty checkboxes. Draft PRs and Dependabot
dependency updates are exempt. Editing the description or marking a draft ready
reruns the check.
The check reads PR metadata with read-only repository permissions and executes
only the base branch's code. It reports missing sections in the Actions summary
without posting comments or logging the submitted description.

## Validation

The Makefile is the canonical validation entry point. Use the smallest target
that covers the files you changed:

```sh
make frontend-docs       # public documentation and link checks
make ci-style            # frontend format/lint/docs, workflow lint, and policy tests
make ci-backend          # backend format/lint/tests/vet/race/vulnerability checks
make ci-frontend         # frontend audits, unit coverage, and build
make smoke               # Docker/runtime changes
make frontend-e2e        # browser workflow changes
```

For a complete locally portable check, run `make ci-local`; `make ci` also
builds Android when its toolchain is available. Before every commit, check the
formatting, file-size budget, and UI copy of the changed files and run the
privacy scan against the actual working tree diff:

```sh
make commit-check
```

Direct commands can be useful for focused iteration, but they do not replace
the corresponding Makefile target. For example:

```sh
cd backend
go test ./...
```

Frontend:

```sh
cd frontend
npm ci --strict-allow-scripts
npm run docs:check-links
npm run build
```

Full Docker stack:

```sh
docker compose --project-directory . -f deploy/compose/dev.yml up -d --build
```

## Documentation Rules

- Put stable public documentation under `docs/`.
- Put user entry points under `docs/user/`.
- Put product behavior in `docs/user/en/`.
- Put system boundaries and module design in `docs/architecture/`.
- Put runtime setup, configuration, reliability, and troubleshooting in
  `docs/operations/`.
- Put local development and test instructions in `docs/development/`.
- Use `docs/security/` to map reporting, deployment, development, and privacy
  security guidance.
- Capture durable architectural decisions as ADRs in `docs/decisions/`.

## Sensitive Data Check

Before committing, check for:

- Real remote source URLs or credentials.
- Local filesystem paths that reveal private data.
- SQLite databases.
- Cached covers or media files.
- Personal notes, samples, or logs.

Use reserved domains and the repository-reserved identifiers in
[Synthetic Fixture Data](docs/development/testing.md#synthetic-fixture-data) for
public fixtures. Review the actual staged diff, not only the files you intended
to change. See [Secure Development](docs/development/security.md) for outbound
request, error, filesystem, and privacy-review requirements.
