<p align="center">
  <img src="backend/static/default-icon.svg" width="64" height="64" alt="Simplemark favicon">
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
- Responsive service widgets with draggable ordering and resizing (one to four
  columns by one to three rows, through the context menu or editor, not card
  buttons). New widgets default to four columns by one row; the monthly Calendar
  defaults to four by three. The main page is centered between widget areas,
  with up to three full-width numbered widget pages. Cards inherit the
  appearance theme individually; the surrounding widget areas remain
  transparent.
- Widgets can be selected alphabetically, configured with up to four checked
  display fields, linked to their service, and moved into open grid space or
  between pages. Tracearr supports active-stream details and summary counts
  without bandwidth metrics.
  Native service API adapters are provided for AdGuard Home, APC UPS, Arcane, ArgoCD,
  Atsumeru, Audiobookshelf, Authentik, Autobrr, Azure DevOps, Backrest, Bazarr,
  Booklore, BookOrbit, Caddy, Calibre-Web, ChangeDetection.io, Channels DVR Server,
  Cloudflare Tunnels, Coin Market Cap, CrowdSec, DeveLanCacheUI, Deluge,
  Dispatcharr, DiskStation, Dockhand, DownloadStation, Emby, ESPHome, EVCC,
  Filebrowser, FileFlows, Firefly III,
  Flood, Frigate, FreshRSS, Fritz!Box, GameDig,
  Gluetun, Gitea, GitLab, Ghostfolio, Gotify, HDHomeRun, Headscale,
  Home Assistant, Homebridge, HomeBox, Immich, Jackett, JDownloader, Jellyfin, Kavita,
  Karakeep, Jellystat, Kopia, Komga, Komodo, Lidarr, Linkwarden, LubeLogger, Mailcow,
  Mastodon, Mealie, Medusa, Minecraft, Mikrotik, Miniflux, Moonraker, Mylar3, Navidrome,
  NetAlertX,
  Nextcloud, NextDNS, Nginx Proxy Manager, NZBGet, OctoPrint, Ombi, OpenDTU,
  OPNsense, OpenMediaVault, OpenWRT, Paperless-ngx, PeaNUT, pfSense, PhotoPrism,
  Pi-hole, Plant-it, Plex, Plex & Tautulli,
  Portainer,
  Proxmox, Proxmox Backup Server, Pterodactyl, Prowlarr, PyLoad, QNAP, qBittorrent, qui,
  Radarr, Readarr, ROMM, ruTorrent, SABnzbd, Scrutiny, Seerr, Slskd, Sonarr,
  Stash, Stocks, SWAG Dashboard, Syncthing Relay Server, Tailscale, Tandoor, Tdarr,
  Technitium DNS, Traefik, TrueNAS,
  Transmission, Trilium, Tube Archivist, UniFi Controller, Unraid, Unmanic,
  UrBackup, Vikunja, Wallos,
  Watchtower, What's Up Docker, Wg-Easy, and xTeVe.
  Health and performance monitoring is intentionally excluded from service
  fields: generic availability/status checks, alert counts, uptime, host
  CPU/memory/load, SMART health, and UPS operating metrics are omitted. AdGuard
  Home's average DNS query latency is available as a service-specific statistic.
  Service-specific inventory and application data remain available.
  Calendar shows upcoming Sonarr episodes and Radarr movies using service
  widgets or URLs and API keys entered directly in its setup, with an optional
  iCalendar feed, monthly/agenda views, timezone and event display options.
  Calendar headers omit service icons and names; event rows identify Sonarr and
  Radarr with blue and yellow markers and link to their release pages.
  RSS/Atom feeds support image thumbnails and list/grid layouts. Home Assistant
  supports up to four custom states or templates; Custom API supports
  authenticated requests, mappings, formatting, and block/list/dynamic-list
  displays. Jellyfin and Emby support configurable
  now-playing display and playback controls; Portainer supports Docker and
  Kubernetes environment summaries. Deluge and qBittorrent can show optional
  torrent progress lists, qBittorrent supports API-key authentication, and
  Dispatcharr can show active streams. Komodo supports container, stack, and
  summary views. iFrame and MJPEG streams have dedicated loaders. Other catalog
  entries use a configured HTTP JSON endpoint and up to four user-selected JSON
  paths; they do not yet have dedicated service adapters.
- Settings for the home-button destination and visibility, background, glass
  styling, wallpaper brightness, text colors, bookmark/tab icons, widget icon
  theme, and bookmark import/export.
  Numbered widget pages can be switched with Alt+0 through Alt+3.
- A BadgerDB viewer/editor is available from **Settings → General → Open DB**.
  It reads and changes live database entries; edits that make application
  records unreadable are rejected. Simplemark has no built-in authentication,
  so restrict network or reverse-proxy access before exposing the app.
- Search-site, bookmark, and themed service icons are cached locally. Widget
  icon variants (colored, light, and dark) are stored under `/data/widget-icons`
  and fetched from [TheTaylorLee/selfhost-icons](https://github.com/TheTaylorLee/selfhost-icons),
  licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
  Settings and assets persist across container updates.
- Widget credentials are stored in BadgerDB. Widget API calls originate from
  the server and can reach configured private-network endpoints; the app has no
  built-in authentication, so restrict access before configuring service
  credentials.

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
├── search-icons/ # cached search-site favicons
└── widget-icons/ # cached themed service icons
```

Back up the `data/` directory to preserve bookmarks, settings, and images. Keep
the directory when replacing or upgrading the container. Bookmark HTML exports
can also be created from the **Import / Export** button in the app.