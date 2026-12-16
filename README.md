<p align="center">
  <img src="backend/static/default-icon.svg" width="64" height="64" alt="Simplemark favicon">
</p>

<h1 align="center">Simplemark</h1>

<p align="center">A lightweight, self-hosted homepage manager in one lightweight and responsivecontainer.</p>

Simplemark organizes bookmarks and folders in a searchable tree served in a simple customizable web interface. Adds widgets for api access to common selfhost services, and much more.

![dashboard](/readme/exampledash.png)

## Features

- Bookmark folders, custom icons, favicons, and HTML import and export.
- Search from Home, numbered pages, or Docker. Type a bookmark, shortcut, widget, container, or stack name, or a widget type. Matching bookmarks show their folder paths. Use the arrow keys to reach results, Enter in the search box to search the default site, and Escape to dismiss results.
- With Docker enabled, Simplemark loads container inventory in the background and shares it between search and the Docker page. Matching widget sections, bookmark folders, and Docker stacks show their contents directly, including bookmarks in nested folders. Search uses the same action controls as the Docker page.
- A vertically adjustable Home bookmarks panel, positionable above or below the middle widget area.
- A browser extension for merging or replacing bookmarks.
- Customizable service widgets with drag-and-drop layouts, resizable cards, themed styling, and multiple dashboard pages.
- Weather shows the current temperature today and highs and lows for optional future days. Edit each widget to set its refresh interval from 1 to 1440 minutes. The default is 15 minutes.
- Host CPU and Host Memory show utilization from 0 to 100% using the Linux system visible through `/proc/stat` and `/proc/meminfo`. On Docker Desktop this may be the Linux VM. No extra mounts or privileges are required. Optional Total, Used and Free fields show logical core equivalents or memory sizes. Free memory includes reclaimable memory.
- Widget shortcuts (bookmarks) that can be added to widget areas for quick access to frequently used services.
- Collapsible widget sections that can contain widgets and shortcuts.
- Right-click a section header and choose **Clone section**. Rename the copy or select a destination page before saving. Its widgets, shortcuts, credentials and icons can be changed independently.
- Configurable, sortable search providers, backgrounds, colors, and icons.
- Docker container and stack management features including start, stop, restart, redeploy, view logs, and terminal access.

Many more features exist, check out the [Wiki](https://github.com/TheTaylorLee/simplemark/wiki) for install instructions.