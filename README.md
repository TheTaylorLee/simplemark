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
- Configurable, sortable search providers, backgrounds, colors, and icons.
- Optional login and persistent BadgerDB storage. Service credentials are not
  encrypted at rest; use HTTPS and restrict network access.

## Deploy with Docker Compose

The Compose file pulls `ghcr.io/thetaylorlee/simplemark:latest`, publishes port
`8090`, and bind-mounts `./data` into the container at `/data`.

```sh
docker compose pull
docker compose up -d
```

If authentication prevents access, this recovery command disables login and
clears the configured username and password hash without changing bookmarks,
widgets, or other settings:

```sh
docker kill --signal=USR1 simplemark
```

## Build and run from source

```sh
docker build -t simplemark:test .
docker run --rm --name simplemark-test \
  -p 2222:8090 \
  -v "$PWD/data:/data" \
  simplemark:test
```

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
