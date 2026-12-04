# Simplemark

A small, single-container bookmark manager built for Alpine Linux. It stores bookmarks and settings in BadgerDB and keeps favicons, custom icons, and background images in `/data`.

## Run

```sh
docker compose pull
docker compose up -d
```

Open `http://localhost:8090`.

Set `HOST_URL` if the service is accessed through a public hostname:

```sh
HOST_URL=https://bookmarks.example.com docker compose up -d
```

The home icon links to `HOST_URL` by default; change its destination in **Settings → Appearance**. Configure search templates containing `%s`, enable or disable providers, and add more under **Settings → Search**.

The bind-mounted `./data` directory contains:

- `badger/` (bookmark and settings database)
- `favicons/`
- `icons/`
- `backgrounds/`

Use Import / Export to read or write Netscape HTML bookmark files compatible with Chromium and Firefox.

BadgerDB is the only active database; a new store is initialized on first startup.
