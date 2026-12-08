<p align="center">
  <img src="backend/static/default-icon.svg" width="64" height="64" alt="Simplemark favicon">
</p>

<h1 align="center">Simplemark</h1>

<p align="center">A lightweight, self-hosted bookmark manager in one Alpine Linux container.</p>

Simplemark organizes bookmarks and folders in a searchable tree served in a simple customizable web interface.

## Features

- Searchable bookmarks and nested folders with drag-and-drop, local favicons,
  a visual folder-icon picker, normal or compact bookmark and folder spacing, and
  Chromium/Firefox-compatible import and export.
- A vertically adjustable Home bookmarks panel with a separate widget area
  below it; bookmark colors are configured from Appearance, while spacing,
  folder behavior, import/export, and deletion are in the Bookmarks settings tab.
- A browser extension for merging or replacing bookmarks. Folder icons are
  retained for matching folder paths, including when replacing bookmarks;
  duplicate sibling folders are matched in order.
- Responsive, customizable service widgets with drag-and-drop layouts,
  resizable cards, themed styling, and up to four additional pages numbered 0–3.
  Visible widgets refresh while the tab is focused (every 10 seconds by default,
  configurable from 1 to 3600 seconds in Widgets settings) and retain their
  previous data while loading. This interval also applies to Custom API widgets,
  replacing their former per-widget refresh setting.
- Collapsible widget sections with adjustable widths and optional uploaded icons
  that can be replaced or cleared. Sections can be moved between pages with
  their widgets and shortcuts. The header toggle collapses or expands all
  sections on the current page, remembers each page's next action, and saves
  their state. The Bookmarks settings can also include bookmark folders in the
  Home page toggle; folders otherwise retain one expanded sibling at a time.
- Shortcuts in widget areas, with site favicons or custom icons, optional
  inline labels, cloning, and resizable, sortable placement alongside widgets.
- Configurable, sortable search providers, backgrounds, colors, and icons.
  Background and global icon files upload as soon as they are selected.
- Required login and persistent BadgerDB storage with encrypted widget
  credentials. Login cookies last 30 days, but sessions end on server restart.

<br></br>

Check out the [Wiki](https://github.com/TheTaylorLee/simplemark/wiki) for more information and help.
