# Agent Guide

## Project

Simplemark is a single-container bookmark manager. The server is Go 1.23, the
frontend is plain JavaScript and CSS, and the runtime image is Alpine Linux.
Keep the frontend dependency-free and the runtime lightweight.

## Project layout

- `app.go` contains the HTTP server, JSON APIs, BadgerDB store, import/export,
  bookmark favicon retrieval, and search-site icon caching.
- `templates/index.html` defines the page and dialogs.
- `static/app.js` handles the bookmark tree, search, settings, keyboard
  navigation, and drag-and-drop.
- `static/app.css` contains page and interaction styling.
- `static/default-icon.svg` is the project favicon and the default bookmark
  fallback icon.
- `docker-compose.yml` deploys the published `latest` image on port 8090.

## Persistent data and runtime

- The application serves plain HTTP on port `8090`.
- `HOST_URL` defaults the home button destination; the user can override it in
  **Settings → General**.
- `/data` is the persistent bind-mounted directory. BadgerDB is stored in
  `/data/badger`; favicon, custom icon, search-site icon, and background assets
  are stored in their respective subdirectories.
- Preserve `/data` when rebuilding or replacing the container. Do not delete
  user data as part of routine development or testing.
- BadgerDB is intentional; do not reintroduce SQLite or data migrations unless
  explicitly requested.

## Behavior to preserve

- Bookmarks and folders remain hierarchical in storage and export. A single
  top-level folder is shown and starts expanded.
- Bookmark links open in a new tab. Search-site URLs use `%s` as the query
  placeholder; enabled sites are URL-sorted and exactly one enabled site is
  selected as default when any are enabled. Google is the initial default.
- Search-site favicon requests are limited to configured enabled sites and
  cached in `/data/search-icons`.
- Drag-and-drop supports ordering and moving nodes. Show users whether a drop
  will place an item before, after, or inside a folder.
- Import/export uses Netscape bookmark HTML compatible with Chromium and
  Firefox; preserve the stored folder hierarchy in exports.
- The default bookmark icon and browser-tab icon can be reset to the project
  SVG. Respect the separate General, Appearance, and Search settings tabs.
- The BadgerDB viewer/editor is a dedicated `/db` page linked from the bottom
  of **Settings → General**. Keep raw entry edits synchronized with the
  in-memory store and reject mutations that make application records unreadable.

## Development and validation

Run focused checks after changing related code:

```sh
go test ./...
node --check static/app.js
git diff --check
docker build -t simplemark:test .
docker run --rm --name simplemark-test \
  -p 2222:8090 \
  -e HOST_URL=http://localhost:2222 \
  simplemark:test
```

Use host port `2222` for the test container to avoid conflicting with the
production container on `8090`. Do not bind the production `/data` directory
into the test container.
When using the integrated browser, follow `.agent-local-instructions.md` if it
is present.

Keep the Go API, settings form, and frontend payloads consistent. Add focused
tests for new backend behavior, update this guide and the README when behavior
or deployment changes, and avoid unrelated edits.
