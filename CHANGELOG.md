# Changelog

## v2.7.0
- Toggle Docker stacks and widget sections together and show Expand or Collapse in every page’s overflow menu.
- Move Add item into the three-dot menu on the mobile Docker page.
- Give Docker containers more room on mobile and keep stacked widget areas from overlapping.
- Show the current temperature for today and let each Weather widget refresh every 15 minutes by default or at a custom interval.
- Add Host CPU and Host Memory widgets with themed icons, percentage bars and optional Total, Used and Free fields.

## v2.6.0
- Add optional widget health text and an unhealthy-only view with automatic Docker name matching, manual overrides and service-reported status.
- Show optional running counts, stack and Docker page totals with CPU normalized to 100% of the host and subtle container usage highlights above 50%.
- Add live Docker logs with search, level filters, highlighting, JSON expansion, ANSI colors, pause, follow, copy and download.
- Remove the dark background from the default Simplemark icon. Existing installations using the default pick up the transparent SVG on sign-in.

## v2.5.0
- Refresh dashboard and database scripts and styles on each sign-in.
- Use the browser clock and time zone for Calendar so today’s events remain visible across UTC midnight.
- Clone widget sections with their widgets, shortcuts, saved settings and custom icons.
- Allow all available Stocks columns to be displayed together.
- Keep stock column headers visible while scrolling and add optional gain/loss colors. Hide Stocks scrollbars.
- Clone widgets from their context menu and track up to 20 drag-sortable symbols in a scrollable Stocks card.
- Use a themed chart icon for Stocks, start new widgets with NASDAQ and refresh every 30 minutes by default, with a per-widget interval and a refresh button.
- Name untitled bookmarks after their primary domain during Settings imports and browser extension sync.

## v2.4.0
- Show allocated and apparent database sizes, reduce new value log sizes and reclaim eligible closed logs at startup and every 15 minutes.

## v2.3.0
- Show scrollbars in Docker logs and allow turning line wrapping off.
- Toggle line numbers and update the shared recent log count directly in the Docker logs dialog.
- Navigate search sites and results by row with Up/Down and by column with Left/Right.
- Clear and close search when opening a result or search site, except on Ctrl+click.

## v2.2.0
- Show the contents of matching widget sections, bookmark folders, and Docker stacks directly in search results.
- Preloaded stacks and standalone containers before opening the Docker page.
- Moved Bookmarks to the end of global search results.
- Matched the search results flyout to the search sites background color and made it opaque.
- Added a global search flyout with bookmark paths, interactive widgets and shortcuts, and Docker container and stack controls. Search leaves the dashboard in place and shares live data with it.

## v2.1.0
- Kept login, context menus, settings, and editing on the original dark styling for readability.
- Added customizable Glass, Material, and Minimal appearance presets with shared surface controls. Added Classic, Material, and Monochrome folder icons, with an adjustable monochrome color in Bookmarks settings and per-folder custom uploads.
- Restored the shared search bar on the Docker page.
- Fixed login with legacy Disk Space options and added recovery for unreadable widget records and credentials.
- Added a Disk Space widget with themed drive icons, a usage bar, and sortable Used, Free, and Total fields for one mounted disk.
- Clarified the Docker restart icon, applied appearance text colors to the Docker page, and softened glass borders.

## v2.0.0

- Added an opt-in Docker dashboard for local containers, Compose redeploy, recent logs, and left and right widget areas. Compose stacks start collapsed and can be expanded together. Container logs open at the newest entry with configurable history. Compact action icons and drag-and-drop widget placement keep the Docker page easy to scan.
- Added stack-wide Compose redeploy and a container terminal with common and custom shell choices.
- Added live progress logs for Docker redeploys that keep running when the dialog closes. Removed the Containers heading from the Docker dashboard.
- Enabled redeploy for Compose stacks recorded under different mounted source paths.
- Added Start and Stop actions to Compose stack headers.

## v1.14.0

- Added spacing around settings separators and background controls, and kept the action buttons clear of scrolling content.
- Added an Open-Meteo weather widget with optional three-day and hourly forecasts and three icon themes.
- Added shortcut alignment options. Auto centers icons and left-aligns shortcuts with text.

## v1.13.0

- Added a Bookmarks setting to place bookmarks above or below the middle widget area.
- Added section and shortcut creation to widget-area context menus.

## v1.12.0

- Added copy-link actions for bookmarks, widgets, and shortcuts.
- Fixed bookmark resize menu wrapping and hover highlighting.
- Split agent guidance into task-specific references.

## v1.11.0

- Added an adjustable bookmark panel and bottom widget area.
- Reorganized bookmark and appearance settings.

## v1.10.0

- Added configurable widget refresh and compact bookmark spacing.
- Improved section movement, folder toggles, and session expiry.

## v1.9.0

- Added section-wide expand/collapse and custom section icons.
- Improved mobile layouts and bookmark replacement icon retention.

## v1.8.0

- Added widget section widths and icons.
- Improved section editing, SVG validation, and header actions.

## v1.7.0

- Encrypted widget credentials and added authenticated backup support.
- Secured extension sync and improved calendar release displays.

## v1.6.0

- Improved search-site settings.

The v1.6.0 branch was merged without updating the `version` file from v1.5.0.

## v1.5.0

- Added browser bookmark sync and delete-all bookmarks.
- Improved bookmark import and export.

## v1.4.0

- Added collapsible widget sections and folder icon choices.
- Improved shortcuts, widgets, and bookmark import/export.

## v1.3.0

- Added widget shortcuts and full backup/restore.

## v1.2.0

- Added service widgets, calendar, login, and database editor.

## v1.1.0

- Added mobile layouts and a settings Apply button.

## v1.0.0

- Initial bookmark manager with search, customization, and import/export.
