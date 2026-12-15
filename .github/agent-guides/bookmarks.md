# Bookmarks, search and browser sync

- Bookmarks and folders remain hierarchical in storage and export. A single
  top-level folder is shown and starts expanded. Normal folder navigation opens
  one sibling at a time; the Bookmarks setting can include all bookmark folders
  in the Home page's expand/collapse-all action, and defaults off.
- Selecting a background, default icon, or webpage tab icon uploads it
  immediately. Custom widget and section icons upload when their settings are
  saved.
- Bookmark spacing offers normal (default) and compact spacing for bookmark and
  folder rows; keep folder icons separated in compact mode.
- The folder editor offers a visual icon grid; preserve saved icon URLs,
  including icons outside the built-in choices, when editing or moving folders.
  Each icon theme shares the same choices. Set the shared Monochrome folder icon
  color in Settings → Bookmarks. Retired Neumorphism icons display as their Classic equivalents.
  Custom folder icons upload when the
  folder is saved and are included in full ZIP backups.
- Bookmark links open in a new tab. Search-site URLs use `%s` as the query
  placeholder; enabled sites follow the order set in Search settings and exactly
  one enabled site is selected as default when any are enabled. Google is the
  initial default.
- Keep global search results below the search sites on every dashboard page.
  Show Bookmarks after all other matching sections, including Docker results.
  Search bookmark and ancestor folder names locally, preserving the original tree and displaying
  folder paths inline. Keep typing and dismissal independent of dashboard rendering.
- Search Up/Down moves between visual rows to the nearest column. Left/Right stays within the current row.
- Clicking a result link or search site clears and closes search. Ctrl+click keeps the query and results open.
- Search-site favicon requests are limited to configured enabled sites and
  cached in `/data/search-icons`.
- Drag-and-drop supports ordering and moving nodes. Show users whether a drop
  will place an item before, after, or inside a folder.
- Import/export uses Netscape bookmark HTML compatible with Chromium and
  Firefox. Flatten a top-level Favorites Bar case-insensitively on import and
  recreate it on export; keep Other Favorites separate and preserve nested
  folder hierarchy.
- Settings imports and extension sync use the registrable domain for blank bookmark titles, falling back to the hostname or IP address.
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
  SVG. Bookmark import/export belongs in **Settings → Bookmarks**, not in the
  page header.
