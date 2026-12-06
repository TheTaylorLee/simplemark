<p align="center">
  <img src="backend/static/default-icon.svg" width="64" height="64" alt="Simplemark favicon">
</p>

<h1 align="center">Simplemark</h1>

<p align="center">A lightweight, self-hosted bookmark manager in one Alpine Linux container.</p>

Simplemark organizes bookmarks and folders in a searchable tree served in a simple customizable web interface.

## Features

- Searchable bookmarks and nested folders with drag-and-drop, local favicons,
  a visual folder-icon picker, and Chromium/Firefox-compatible import and export.
- Responsive, customizable service widgets with drag-and-drop layouts,
  resizable cards, themed styling, and up to four additional pages numbered 0–3.
- Shortcuts in widget areas, with site favicons or custom icons, optional
  inline labels, cloning, and resizable, sortable placement alongside widgets.
- Collapsible widget sections, added with the plus button, group widgets and
  shortcuts. Drag items into a section or above and below its header; deleting
  a section can keep its items or delete them too.
- A broad range of service integrations, including Sonarr/Radarr calendar,
  media and home automation services, and custom API/RSS widgets. Health and
  performance monitoring is intentionally excluded.
- Calendar rows identify Radarr cinema, digital, and physical releases.
- Tracearr stream rows show the viewer, server, and playback progress.
- Configurable search providers, backgrounds, colors, and icons.
- Optional login and persistent BadgerDB storage. Service credentials are not
  encrypted at rest; use HTTPS and restrict network access.

## Deploy with Docker Compose

The Compose file pulls `ghcr.io/thetaylorlee/simplemark:latest`, publishes port
`8090`, and bind-mounts `./data` into the container at `/data`.

```sh
docker compose pull
docker compose up -d
```

Open [http://localhost:8090](http://localhost:8090). Check the service with:

```sh
docker compose ps
docker compose logs -f simplemark
```

If authentication prevents access, this recovery command disables login and
clears the configured username and password hash without changing bookmarks,
widgets, or other settings:

```sh
docker kill --signal=USR1 simplemark
```

To update to the latest published image:

```sh
docker compose pull
docker compose up -d
```

The app itself serves HTTP only. The home button returns to the main page and
appears when at least one additional page is enabled.

## Build and run from source

```sh
docker build -t simplemark:test .
docker run --rm --name simplemark-test \
  -p 2222:8090 \
  -v "$PWD/data:/data" \
  simplemark:test
```

Open [http://localhost:2222](http://localhost:2222). Port `2222` avoids
conflicting with a production container on `8090`. The runtime is a single
Alpine-based container; the multi-stage build compiles a static Go server.

## Persistent data and backups

The Compose bind mount keeps application state in `./data` on the host:

```text
data/
├── badger/       # bookmarks and settings database
├── backgrounds/  # uploaded page backgrounds
├── favicons/     # bookmark favicons, organized by folder path
├── icons/        # uploaded bookmark and tab icons
├── search-icons/ # cached search-site favicons
└── widget-icons/ # cached themed service icons and shortcut favicons
```

Keep the directory when replacing or upgrading the container. Under
**Settings → General**, use **Export full backup** to download a ZIP containing
all database records and data files, including bookmarks, shortcuts, widgets,
backgrounds, icons, and service API credentials. Website login settings and
password hashes are excluded. The ZIP is **not encrypted**; store and transfer
it securely.

Use **Restore full backup** on another instance to replace its application
data with a trusted ZIP. Its existing website login remains unchanged. Restore is
limited to 512 MiB compressed and uncompressed, 20,000 archive entries, and a
64 MiB JSON database; Badger transaction limits may impose a lower effective
database limit. Stop other processes from modifying the data directory during
backup or restore. If a restore fails to roll back filesystem changes, the
error identifies the directory containing the original files. If the process
stops during a restore, startup halts and reports the staging directory; inspect
its `old/` files and recover the data before removing that directory and
restarting. Bookmark-only HTML import/export remains available separately in
**Settings → General**. A top-level Edge **Favorites Bar** is imported into
the application root (case-insensitively); exports recreate that folder and
keep a top-level **Other Favorites** folder separate.
The same settings tab has a confirmed **Delete all bookmarks** action that
removes bookmarks, folders, and their cached favicons without changing other
application data.

## Chromium bookmark sync extension

The unpacked extension in [`browser-extension/`](browser-extension/) syncs
bookmarks between Chrome or Edge and a Simplemark instance. In Chrome, open
`chrome://extensions`; in Edge, open `edge://extensions`. Enable **Developer
mode**, choose **Load unpacked**, and select this repository's
`browser-extension` folder. Pin **Simplemark** if you want it on
the toolbar.

Open the extension, enter the Simplemark webpage URL, and choose one of its
three actions:

- **Sync import** either merges browser bookmarks into Simplemark or replaces
  all Simplemark bookmarks and folders with them.
- **Back up browser bookmarks** downloads a Netscape HTML backup.
- **Back up Simplemark bookmarks** downloads a Netscape HTML backup.

Sync is one-way, from the browser to Simplemark. In the default merge mode it
matches existing items by folder and name, updates matching bookmark URLs, and
adds missing items; a matching item of a different type is replaced. Imported
items follow the browser's order; unmatched Simplemark items remain after them.
Replace mode discards all existing bookmarks, folders, and folder icons, then
imports the browser tree in order, including duplicate names. It cannot be
undone and starts without a confirmation popup, so download a Simplemark backup
first. Both modes skip bookmarks with unsupported URLs (such as JavaScript
bookmarklets) and report the number skipped. Replacement requires an updated
Simplemark server. Both modes ask for access to the configured site.
Chromium grants site access by host, not by port.

For an authenticated Simplemark instance, sign in to it in the browser first.
If the extension receives an authentication response, it opens the login page;
sign in there and retry. The extension uses the browser's existing Simplemark
session and does not store passwords. The extension transfers bookmarks using
Simplemark's Netscape HTML import/export endpoints.
