# Widgets, shortcuts and sections

- Widgets are stored in the `widget_configs` setting and managed through
  `/api/widgets`. Themed service icons are cached in `/data/widget-icons`.
- The General settings tab controls zero to four optional widget pages, labeled
  0 through 3. The Widgets settings tab controls widget appearance and themed
  service icons, and the global refresh interval (1–3600 seconds, default 10).
  Refresh only when the tab is focused and keep existing data visible until
  updated data arrives. Widget storage and API page IDs remain
  0 for Home and 1 through 4 for the numbered pages. Page 5 is reserved for
  the left and right widget areas on the Docker page. Keep widget page selection, draggable order, and
  resizable dimensions (one to four columns by one to three rows) synchronized
  with the API; resizing is available in the context menu and editor, not on
  card buttons. New widgets default to four by one, while Calendar defaults to
  four by three.
- Shortcuts share widget storage, page/side placement, ordering, and custom icon
  uploads, but use half-sized grid tracks in each dimension and default to
  1x1, with sizes up to 8x6. Their required href supplies the cached favicon
  unless a custom icon is set; a shortcut can optionally display its name beside
  the icon and can be cloned from its context menu. Alignment defaults to
  auto (left with text, centered without) and can be set to left, center or right.
- The empty widget-area context menu can add a widget, section, or shortcut to
  that page and the clicked Home or Docker widget column. Dragging between the
  Docker columns moves widgets, including sections and their contents.
- Clone sections with all children using new IDs and independent custom icon files. Preserve child order, encrypted credentials and placement on the destination page and side.
- Widget sections are non-nested containers stored with widget configurations.
  Keep their contents, placement, and collapse state persistent; moving a
  section, including through its page editor, moves its contents, while deletion
  can retain or remove those items.
  The header toggle collapses or expands all sections on the current page,
  includes Docker stacks on the Docker page, and includes bookmark folders only
  on Home when enabled. Show Expand when everything is closed and Collapse
  when everything is open. Mixed states retain the page’s last action choice,
  defaulting to Collapse. Use only the action verb in the overflow menu.
  Section icons use custom image uploads and can be cleared; retain support for
  previously saved symbol icons. Sections occupy rows separate from widgets and
  shortcuts; consecutive sections may share a row when their widths permit.
- The Calendar widget must not render an icon or header text; do not re-add
  the widget header (icon and title) to Calendar cards.
- Calendar events come from Sonarr and Radarr widgets or URLs/API keys configured
  directly in the Calendar widget, with an optional iCalendar feed. Preserve
  monthly and agenda views, event limits, timezone and iCalendar display
  options. Use the browser clock and time zone on refresh, honoring an explicit
  widget time zone. Filter by local day before limiting events.
  When event times are enabled, show only the time for today's timed
  events; retain dates for all-day or untimed events. Radarr rows identify the
  release type for the displayed date.
  Calendar event rows link to release pages using configured href
  base URLs and distinguish Sonarr from Radarr. Calendar requests must keep the
  usual timeout and response-size limits.
- Cloning a widget creates a separate ID. Preserve blank secrets server-side only for a matching source type.
- Stocks uses a built-in themed chart icon unless overridden. New widgets start with NASDAQ (^IXIC). Stocks stores one to 20 unique tickers in order in the comma-separated symbol option. Keep single symbols compatible and render quotes as scrollable rows. Use refresh_minutes (1–1440, default 30) independently of the global interval. Manual refresh resets the countdown.
- Keep stock headers sticky and percentage colors opt-in. Hide scrollbars while retaining scrolling and ignore retired historical columns on saved cards.
- Weather uses Open-Meteo's location-local date, defaults to a 4×1 card for
  today, and can show the next two days or a scrollable list of today's hours.
  Show the current temperature today and highs and lows for future days.
  Use refresh_minutes (1–1440, default 15) independently of global settings.
- Host CPU and Host Memory use Linux procfs and the global refresh interval.
  Keep percentage bars visible when no optional fields are selected.
- Keep documented per-service widget options functional in their adapters, not
  just visible in the editor. This includes Custom API request/mapping modes,
  Home Assistant custom values, themed RSS feed layouts, media playback
  controls, and Portainer's Docker/Kubernetes modes. AdGuard's average DNS
  latency is a service-specific statistic; do not add generic health checks.
- Keep widget creation in the shared type picker, display-field selection as
  checkboxes capped at four except for Stocks, which allows all columns, and drag/drop available over both cards and empty
  widget-grid space. Tracearr summaries must omit bandwidth metrics; stream
  rows show the viewer, server, and played percentage as a shaded background.
  An empty Tracearr streams view displays no empty-state message.
- Search includes widgets and shortcuts from enabled pages, even inside
  collapsed sections. Matching section names return all their widgets and shortcuts. Share data and refresh timers across copies. Search cards
  support operational controls without layout editing. Share Docker inventory
  and pending actions with the Docker page and list containers directly for matching stack names.
  Render the initial inventory on the Docker page even while it is hidden.
- Docker stack redeploy takes the same project lock as container actions. Check
  every deployed service and replica against the same Compose source, prepare
  all images, and recheck mounts before recreating containers. Preserve replica
  counts and leave one-off containers out of stack redeploys.
- Widget health uses explicit service status or the selected Docker container name with native health before running state. Automatically match unique case-insensitive widget and container names unless a container is pinned or service-only monitoring is selected. Share inventory across visible monitored widgets and search. Use muted text except for red Unhealthy and Stopped. Keep headerless widgets free of status labels.
- Stack metrics and running counts share the existing one-line header. Overall totals belong only on the Docker page. Divide stack and overall CPU sums by the Docker host logical CPU count. Keep Docker’s per-container scale. Highlight individual metrics strictly above 50% when enabled.
- Keep log rendering text-only, including JSON and ANSI content. Pause and Follow are independent. Preserve line numbers across severity filters and the existing log size and line limits.
- The logs dialog shares its recent line count with Docker settings. Apply saves and reloads logs. Line numbers are optional for the current page session.
- Container shells use Docker exec through a same-origin WebSocket protected by
  the app session and Docker opt-in. The shell picker accepts an executable
  name or path and offers a line-oriented terminal for running containers.
