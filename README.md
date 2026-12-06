<p align="center">
  <img src="backend/static/default-icon.svg" width="64" height="64" alt="Simplemark favicon">
</p>

<h1 align="center">Simplemark</h1>

<p align="center">A lightweight, self-hosted bookmark manager in one Alpine Linux container.</p>

Simplemark organizes bookmarks and folders in a searchable tree served in a simple customizable web interface.

## Features

- Searchable bookmarks and nested folders with drag-and-drop, local favicons,
  and Chromium/Firefox-compatible import and export.
- Responsive, customizable service widgets with drag-and-drop layouts,
  resizable cards, themed styling, and up to three additional pages.
- A broad range of service integrations, including Sonarr/Radarr calendar,
  media and home automation services, and custom API/RSS widgets. Health and
  performance monitoring is intentionally excluded.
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
├── search-icons/ # cached search-site favicons
└── widget-icons/ # cached themed service icons
```

Back up the `data/` directory to preserve bookmarks, settings, and images. Keep
the directory when replacing or upgrading the container. Bookmark HTML exports
can also be created from the **Import / Export** button in the app.