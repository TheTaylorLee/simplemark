<p align="center">
  <img src="backend/static/default-icon.svg" width="64" height="64" alt="Simplemark favicon">
</p>

<h1 align="center">Simplemark</h1>

<p align="center">A lightweight, self-hosted homepage manager in one lightweight and responsivecontainer.</p>

Simplemark organizes bookmarks and folders in a searchable tree served in a simple customizable web interface. Adds widgets for api access to common selfhost services, and much more.

![dashboard](/readme/exampledash.png)

## Features

- Searchable bookmark folder tree, custom icons, favicons, and html import and export.
- A vertically adjustable Home bookmarks panel, positionable above or below the middle widget area.
- A browser extension for merging or replacing bookmarks.
- Customizable service widgets with drag-and-drop layouts, resizable cards, themed styling, and multiple dashboard pages.
- Widget shortcuts (bookmarks) that can be added to widget areas for quick access to frequently used services.
- Collapsible widget sections that can contain widgets and shortcuts.
- Configurable, sortable search providers, backgrounds, colors, and icons.

## Weather widget

Choose **Weather** in the widget picker, name your location, and enter its latitude
and longitude. The card defaults to today's forecast in the location's time zone
and fits in a four-column, one-row slot on either side of the bookmarks. It shows
sky conditions, high and low temperatures, and precipitation chance. Celsius is the
default, with Fahrenheit available in the editor. The weather icon theme can use
color icons or flat monochrome icons in light or dark.

Enable **Show the next two days** for a three-day summary, or **Show today's hourly
forecast** for a scrollable list of local times, conditions, temperatures, and
precipitation chances. Forecast data comes from [Open-Meteo](https://open-meteo.com/). Simplemark requests it
on page load and at most once per hour per widget while the tab is focused.

Many more features exist, check out the [Wiki](https://github.com/TheTaylorLee/simplemark/wiki) for install instructions.
