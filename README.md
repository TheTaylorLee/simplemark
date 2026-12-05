<p align="center">
  <img src="static/default-icon.svg" width="64" height="64" alt="Simplemark favicon">
</p>

<h1 align="center">Simplemark</h1>

<p align="center">A lightweight, self-hosted bookmark manager in one Alpine Linux container.</p>

Simplemark organizes bookmarks and folders in a searchable tree served in a simple customizable web interface.

## Features

- Nested folders and bookmarks with drag-and-drop ordering and moving.
- Bookmark links open in new tabs; favicons are fetched and stored locally.
- Filter bookmarks by name, or send a query to enabled search sites. Search URL
  templates use `%s`; Google is the initial default and Enter uses the selected
  default site.
- Chromium and Firefox-compatible Netscape HTML import and export.
- Settings for the home-button destination, background, glass styling, text
  colors, and bookmark/tab icons.
- A BadgerDB viewer/editor is available from **Settings → General → Open DB**.
  It reads and changes live database entries; edits that make application
  records unreadable are rejected. Simplemark has no built-in authentication,
  so restrict network or reverse-proxy access before exposing the app.
- Search-site and bookmark icons are cached locally. Settings and assets persist
  across container updates.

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

To update to the latest published image:

```sh
docker compose pull
docker compose up -d
```

The app itself serves HTTP only. If you access it through a reverse proxy,
configure `HOST_URL` to the URL users should reach from the home button:

```sh
HOST_URL=https://bookmarks.example.com docker compose up -d
```

`HOST_URL` defaults to `http://localhost:8090`. It sets the home-button
destination; it does not change the app's listener or enable TLS.

## Build and run from source

```sh
docker build -t simplemark:test .
docker run --rm --name simplemark-test \
  -p 2222:8090 \
  -e HOST_URL=http://localhost:2222 \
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
└── search-icons/ # cached search-site favicons
```

Back up the `data/` directory to preserve bookmarks, settings, and images. Keep
the directory when replacing or upgrading the container. Bookmark HTML exports
can also be created from the **Import / Export** button in the app.