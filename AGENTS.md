# Agent Guide

At the beginning of every session, read `.agent-local-instructions.md` when present
and follow its project-specific directions alongside this guide, subject to the
data-safety requirements below.

## Project

Simplemark is a single-container bookmark manager. The server is Go 1.23, the
frontend is plain JavaScript and CSS, and the runtime image is Alpine Linux.
Keep the frontend dependency-free and the runtime lightweight.

## Project layout

- `backend/app.go` contains the HTTP server, JSON APIs, BadgerDB store, import/export,
  bookmark favicon retrieval, and search-site icon caching.
- `backend/widgets.go` contains the widget catalog, settings-backed widget APIs, and
  bounded server-side HTTP/JSON, RSS/Atom, and iCalendar data loaders, plus
  the initial service-specific adapters.
- `backend/widgets_adapter_registry.go` registers additional native service adapters;
  keep each adapter's typed options, data mapping, and focused HTTP tests
  together in its own Go files.
- `backend/templates/index.html` defines the page and dialogs.
- `backend/static/app.js` handles the bookmark tree, search, settings, keyboard
  navigation, and drag-and-drop.
- `backend/static/app.css` contains page and interaction styling.
- `backend/static/default-icon.svg` is the project favicon and the default bookmark
  fallback icon.
- `docker-compose.yml` deploys the published `latest` image on port 8090.

## Persistent data and runtime

- The application serves plain HTTP on port `8090`.
- The home button returns to the main page and is shown only when additional
  widget pages are enabled.
- `/data` is the persistent bind-mounted directory. BadgerDB is stored in
  `/data/badger`; favicon, custom icon, search-site icon, and background assets
  are stored in their respective subdirectories. Themed service icons are
  cached in `/data/widget-icons`.
- Preserve `/data` when rebuilding or replacing the container. Do not delete
  user data as part of routine development or testing.
- BadgerDB is intentional; do not reintroduce SQLite or data migrations unless
  explicitly requested.

## Behavior to preserve

- Bookmarks and folders remain hierarchical in storage and export. A single
  top-level folder is shown and starts expanded. Normal folder navigation opens
  one sibling at a time; the Bookmarks setting can include all bookmark folders
  in the Home page's expand/collapse-all action, and defaults off.
- The Home bookmark panel keeps its centered width and defaults to full height.
  Its height is adjustable from Settings → Bookmarks or a resize option in the
  bookmark-area context menu (not on folder or shortcut menus). Reducing the
  height reveals a distinct bottom widget placement; preserve the existing
  left/right Home placements and numbered-page layouts.
- Appearance contains primary/secondary text colors. Primary text color applies
  to folders, buttons, widget names, and widget section headers; secondary
  applies to bookmarks, shortcuts, search text, and widget field names and
  values. The Bookmarks settings tab contains bookmark spacing, folder
  expand/collapse behavior, area height, import/export, and delete-all actions.
- Selecting a background, default icon, or webpage tab icon uploads it
  immediately. Custom widget and section icons upload when their settings are
  saved.
- Bookmark spacing offers normal (default) and compact spacing for bookmark and
  folder rows; keep folder icons separated in compact mode.
- The folder editor offers a visual icon grid; preserve saved icon URLs,
  including icons outside the built-in choices, when editing or moving folders.
- Bookmark links open in a new tab. Search-site URLs use `%s` as the query
  placeholder; enabled sites follow the order set in Search settings and exactly one enabled site is
  selected as default when any are enabled. Google is the initial default.
- Search-site favicon requests are limited to configured enabled sites and
  cached in `/data/search-icons`.
- Drag-and-drop supports ordering and moving nodes. Show users whether a drop
  will place an item before, after, or inside a folder.
- Import/export uses Netscape bookmark HTML compatible with Chromium and
  Firefox. Flatten a top-level Favorites Bar case-insensitively on import and
  recreate it on export; keep Other Favorites separate and preserve nested
  folder hierarchy.
- Browser extension sync supports merging or replacement. Replacement
  atomically replaces bookmark records, preserves order and duplicate names,
  retains icons for matching folder paths (matching duplicate siblings in
  order), and reports the number of skipped unsupported bookmark URLs. Sync
  must stay on the configured exact origin, use isolated script execution, and
  reject request redirects.
- The confirmed **Delete all bookmarks** action in **Settings → Bookmarks**
  removes bookmark and folder records plus cached favicons, but leaves settings
  and other application data intact.
- The default bookmark icon and browser-tab icon can be reset to the project
  SVG. Respect the separate General, Appearance, Bookmarks, Search, and Widgets
  settings tabs. General controls numbered widget pages; bookmark-related
  actions and settings belong in Bookmarks.
- Widgets are stored in the `widget_configs` setting and managed through
  `/api/widgets`; keep widget API credentials out of normal settings/widget
  responses. Encrypt credential-capable fields at rest using the login-derived
  key, including widget URLs, headers and request bodies. Configured service
  endpoints may be on the private network, so retain response-size and timeout
  bounds and document access restrictions.
- Authentication is mandatory. New and previously unauthenticated instances
  require setup; authenticated upgrades keep their login and encrypt legacy
  widget credentials on login. Hash login passwords with bcrypt and protect
  application and API routes. Credential changes must be crash-resumable.
  Login cookies and in-memory sessions expire after 30 days; a server restart
  ends all sessions.
  `SIGUSR1` clears protected widget fields and requires a fresh setup.
- The General settings tab controls zero to four optional widget pages, labeled
  0 through 3. The Widgets settings tab controls widget appearance and themed
  service icons, and the global refresh interval (1–3600 seconds, default 10).
  Refresh only when the tab is focused and keep existing data visible until
  updated data arrives. Widget storage and API page IDs remain
  0 for Home and 1 through 4 for the numbered pages, preserving existing
  layouts. Keep widget page selection, draggable order, and
  resizable dimensions (one to four columns by one to three rows) synchronized
  with the API; resizing is available in the context menu and editor, not on
  card buttons. New widgets default to four by one, while Calendar defaults to
  four by three.
- Shortcuts share widget storage, page/side placement, ordering, and custom icon
  uploads, but use half-sized grid tracks in each dimension and default to
  1x1, with sizes up to 8x6. Their required href supplies the cached favicon
  unless a custom icon is set; a shortcut can optionally display its name beside
  the icon and can be cloned from its context menu.
- Widget sections are non-nested containers stored with widget configurations.
  Keep their contents, placement, and collapse state persistent; moving a
  section, including through its page editor, moves its contents, while deletion
  can retain or remove those items.
  The header toggle collapses or expands all sections on the current page,
  tracks its next action per page, and starts with collapse on page load.
  Section icons use custom image uploads and can be cleared; retain support for
  previously saved symbol icons. Sections occupy rows separate from widgets and
  shortcuts; consecutive sections may share a row when their widths permit.
- The Calendar widget must not render an icon or header text; do not re-add
  the widget header (icon and title) to Calendar cards.
- Calendar events come from Sonarr and Radarr widgets or URLs/API keys configured
  directly in the Calendar widget, with an optional iCalendar feed. Preserve
  monthly and agenda views, event limits, timezone and iCalendar display
  options. When event times are enabled, show only the time for today's timed
  events; retain dates for all-day or untimed events. Radarr rows identify the
  release type for the displayed date.
  Calendar event rows link to release pages using configured href
  base URLs and distinguish Sonarr from Radarr. Calendar requests must keep the
  usual timeout and response-size limits.
- Keep documented per-service widget options functional in their adapters, not
  just visible in the editor. This includes Custom API request/mapping modes,
  Home Assistant custom values, themed RSS feed layouts, media playback
  controls, and Portainer's Docker/Kubernetes modes. AdGuard's average DNS
  latency is a service-specific statistic; do not add generic health checks.
- On the main page, keep bookmarks centered with transparent widget areas to
  either side and the optional bottom widget placement below them; on numbered
  pages, widgets use the full content width. Apply
  appearance styling to each widget card, not to the widget-area containers,
  and stack widgets below bookmarks on mobile. At widths up to 820px, bookmarks,
  widgets, shortcuts, and widget sections use the full available width.
- Keep widget creation in the shared type picker, display-field selection as
  checkboxes capped at four, and drag/drop available over both cards and empty
  widget-grid space. Tracearr summaries must omit bandwidth metrics; stream
  rows show the viewer, server, and played percentage as a shaded background.
  An empty Tracearr streams view displays no empty-state message.
- Keep bookmark import/export in **Settings → Bookmarks**, not in the page header.
- The BadgerDB viewer/editor is a dedicated `/db` page linked from the bottom
  of **Settings → General**. Keep raw entry edits synchronized with the
  in-memory store and reject mutations that make application records unreadable;
  reject invalid bookmark trees in raw edits and restores; authentication and
  widget records are read-only.
- Restrict favicon cleanup to files within the favicon directory. Serve
  uploaded and cached images with asset-scoped sandbox and MIME protections,
  including existing SVGs and widget/search icons.
- Full ZIP backup and restore lives in `backend/backup.go` and **Settings →
  General**. New backups include authentication metadata and encrypted widget
  fields; restore replaces the destination login and revokes sessions. Legacy
  backups keep the destination login and have their widget fields encrypted on
  import. When adding persistent
  data or changing authentication, encryption, or storage formats, update the
  backup format, compatibility checks, documentation, and round-trip tests.

## Development and validation

Run focused checks after changing related code:

```sh
go test ./...
node --check backend/static/app.js
node --test backend/app.test.js
git diff --check
docker build -t simplemark:test .
docker run --rm --name simplemark-test \
  -p 2222:8090 \
  simplemark:test
```

Use host port `2222` for the test container to avoid conflicting with the
production container on `8090`. Do not bind the production `/data` directory
into the test container.
When using the integrated browser, follow `.agent-local-instructions.md` if it
is present.

Keep the Go API, settings form, and frontend payloads consistent. Add focused
tests for new backend behavior, update this guide when behavior
or deployment changes, and avoid unrelated edits.
When changing popup menus, dialogs, or settings, review comparable controls
and use the existing shared design language for equivalent actions without
changing their capabilities.
