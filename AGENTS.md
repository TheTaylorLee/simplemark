# Agent Guide

At the beginning of every session, read `.agent-local-instructions.md` when
present and follow its project-specific directions alongside this guide,
subject to the data-safety requirements below.

## Project

Simplemark is a single-container bookmark manager: Go 1.23 server, plain
JavaScript and CSS frontend, Alpine Linux runtime. Keep the frontend
dependency-free and the runtime lightweight. HTTP is served on port 8090.

`backend/app.go` handles HTTP, bookmark storage, import/export and icons;
`backend/widgets.go` and `backend/widgets_adapter_registry.go` manage widgets
and adapters. Keep each adapter's typed options, mapping and focused HTTP tests
together in its own Go files. The UI lives in `backend/templates/index.html`,
`backend/static/app.js` and `backend/static/app.css`. The default icon is
`backend/static/default-icon.svg`. `docker-compose.yml` deploys `latest`.

## Safety and compatibility

- Preserve `/data` when rebuilding or replacing containers; never delete user
  data during routine development or testing. BadgerDB in `/data/badger` is
  intentional; do not reintroduce SQLite or data migrations unless requested.
- Authentication is mandatory; new and previously unauthenticated instances
  require setup. Preserve login, bcrypt password hashing, protected
  application/API routes, crash-resumable credential changes, 30-day cookie
  and in-memory session expiry, and session revocation on restart. `SIGUSR1`
  clears protected widget fields and requires fresh setup.
- Keep widget API credentials out of normal settings/widget responses.
  Encrypt credential-capable fields, including widget URLs, headers and request
  bodies, at rest with the login-derived key. Authenticated upgrades encrypt
  legacy widget credentials on login. Configured services may be on private
  networks: retain request timeout and response-size limits and document access
  restrictions.
- When changing persistent data, authentication, encryption or storage formats,
  update backup compatibility, documentation and round-trip tests. New backups
  include authentication metadata and encrypted widget fields; restore replaces
  the destination login and revokes sessions. Legacy backups keep the
  destination login and encrypt imported widget fields.
- Restrict favicon cleanup to the favicon directory. Serve uploaded and cached
  images with asset-scoped sandbox and MIME protections, including existing
  SVGs and widget/search icons.

## Feature guidance

Before changing behavior, read every relevant guide below; tasks spanning
features require multiple guides. They contain compatibility requirements, not
optional examples:

- Bookmarks, folders, search, import/export or extension sync:
  `.github/agent-guides/bookmarks.md`.
- Widgets, shortcuts, sections, calendar or service adapters:
  `.github/agent-guides/widgets.md`.
- Appearance, layout, responsive behavior, settings or menus:
  `.github/agent-guides/interface.md`.
- Storage, database editor, authentication, backup or restore:
  `.github/agent-guides/storage.md`.

## Development and validation

Treat `version` as the application version. On each new development branch,
increment its second numeric component once, preserving the other components.
Add brief changes to the current version in `CHANGELOG.md` as work proceeds,
and mark the version released when releasing it.

Keep the Go API, settings form and frontend payloads consistent. Add focused
tests for new backend behavior, update relevant guidance when behavior or
deployment changes, and avoid unrelated edits. Run focused checks as applicable:

```sh
go test ./...
node --check backend/static/app.js
node --test backend/app.test.js
git diff --check
docker build -t simplemark:test .
docker run --rm --name simplemark-test -p 2222:8090 simplemark:test
```

Use host port 2222 for the test container to avoid the production container on
8090; do not bind production `/data` into it. Follow local instructions when
using the integrated browser.
