const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

class Element {
  constructor() {
    this.children = [];
    this.dataset = {};
    this.style = { values: {}, setProperty(name, value) { this.values[name] = value; } };
    this.classList = { add: (...names) => { this.className += ` ${names.join(" ")}`; }, toggle() {} };
    this.attributes = {};
    this.textContent = "";
  }
  appendChild(child) { this.children.push(child); return child; }
  append(...children) { this.children.push(...children); }
  replaceChildren() { this.children = []; this.textContent = ""; }
  setAttribute(name, value) { this.attributes[name] = value; }
  addEventListener(name, handler) { this[`on${name}`] = handler; }
  closest() { return null; }
  querySelector() { return null; }
  get childElementCount() { return this.children.length; }
}

test("bookmark settings load, save, and apply appearance values", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const applyStart = source.indexOf("const appearancePresets");
  const applyEnd = source.indexOf("\nfunction parseSearchSites(", applyStart);
  const openStart = source.indexOf("async function openSettings()");
  const openEnd = source.indexOf("\nfunction updateAuthenticationControls(", openStart);
  const saveStart = source.indexOf("async function saveSettings(");
  const saveEnd = source.indexOf('\n$("#settings-form").onsubmit', saveStart);
  const elements = new Map();
  const classes = new Set();
  let saved = {
    auth_username: "admin", glass_enabled: "true", bookmark_spacing: "compact", bookmark_panel_height: "75", bookmark_position: "bottom",
    bookmark_text_color: "#123456", folder_text_color: "#abcdef",
  };
  const context = {
    settings: {}, searchSites: [], widgets: [],
    $: selector => {
      if (!elements.has(selector)) elements.set(selector, new Element());
      return elements.get(selector);
    },
    document: {
      documentElement: new Element(),
      body: {dataset: {}, style: new Element().style, classList: {toggle: (name, enabled) => enabled ? classes.add(name) : classes.delete(name)}},
      querySelectorAll: () => [],
    },
    BUILTIN_ICON_URL: "/static/default-icon.svg",
    api: async (_path, options) => {
      if (options) saved = {...saved, ...JSON.parse(options.body)};
      return {...saved};
    },
    parseSearchSites: () => [], hexToRgba: () => "",
    loadDockerSettings() {}, dockerSettingsPayload: () => ({}),
    updateAuthenticationControls() {}, renderBackgrounds: async () => {}, renderSearchSites() {},
    renderWidgetTypeOptions() {}, selectSettingsTab() {}, updateBackgroundSettings() {}, render() {},
    alert: message => { throw new Error(message); },
  };
  vm.createContext(context);
  const themeStart = source.indexOf("function appearanceDraft()");
  const themeEnd = source.indexOf('$("#theme-mode").addEventListener', themeStart);
  vm.runInContext(source.slice(applyStart, applyEnd) + source.slice(openStart, openEnd) + source.slice(saveStart, saveEnd)
    + source.slice(themeStart, themeEnd), context);
  await context.openSettings();
  assert.equal(context.$("#bookmark-spacing").value, "compact");
  assert.equal(context.$("#theme-mode").value, "glass");
  assert.equal(context.$("#appearance-customization").hidden, false);
  assert.equal(context.$("#bookmark-panel-height").value, "75");
  assert.equal(context.$("#bookmark-position").value, "bottom");
  assert.equal(context.$("#widget-refresh-interval").value, "10");
  context.applySettings();
  assert.equal(classes.has("compact-bookmarks"), true);
  assert.equal(context.document.documentElement.style.values["--secondary-text"], "#123456");
  assert.equal(context.document.documentElement.style.values["--primary-text"], "#abcdef");
  context.$("#theme-mode").value = "material";
  context.updateThemeSettings();
  assert.equal(context.$("#appearance-customization").hidden, false);
  assert.equal(context.$("#glass-blur").value, 16);
  context.setAppearanceControls({glass_color: "#24283d", glass_opacity: 0, glass_blur: 0,
    appearance_accent: "#c4b5fd", appearance_radius: 20, appearance_depth: 75});
  context.updateThemeSettings();
  const originalTint = context.$("#folder-monochrome-matrix").attributes.values;
  context.$("#folder-monochrome-color").value = "#0088ff";
  assert.equal(context.document.body.dataset.appearanceTheme, "glass");
  context.$("#bookmark-spacing").value = "normal";
  context.$("#bookmark-panel-height").value = "60";
  context.$("#bookmark-position").value = "top";
  context.$("#widget-refresh-interval").value = "20";
  await context.saveSettings(false);
  assert.equal(saved.bookmark_spacing, "normal");
  assert.equal(saved.appearance_theme, "material");
  assert.equal(saved.glass_opacity, "0");
  assert.equal(saved.glass_blur, "0");
  assert.equal(saved.folder_monochrome_color, "#0088ff");
  assert.notEqual(context.$("#folder-monochrome-matrix").attributes.values, originalTint);
  assert.equal(context.document.body.style.values["--glass-blur"], "0px");
  assert.equal(saved.appearance_accent, "#c4b5fd");
  assert.equal(saved.appearance_radius, "20");
  assert.equal(saved.appearance_depth, "75");
  assert.equal(context.document.body.dataset.appearanceTheme, "material");
  assert.equal(saved.bookmark_panel_height, "60");
  assert.equal(saved.bookmark_position, "top");
  assert.equal(saved.widget_refresh_interval, "20");
  assert.equal(classes.has("compact-bookmarks"), false);
  context.$("#bookmark-spacing").value = "compact";
  await context.saveSettings(false);
  assert.equal(saved.bookmark_spacing, "compact");
  assert.equal(classes.has("compact-bookmarks"), true);
  delete saved.bookmark_spacing;
  delete saved.bookmark_position;
  await context.openSettings();
  assert.equal(context.$("#bookmark-spacing").value, "normal");
  assert.equal(context.$("#bookmark-position").value, "top");
});

test("Home panel ordering preserves height, visibility, and numbered pages", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderWidgetPages()");
  const end = source.indexOf('\nstackedDashboard.addEventListener(', start);
  assert.ok(start >= 0 && end > start);
  const elements = new Map();
  const classes = new Set();
  for (const id of ["bookmark-panel", "left-widget-panel", "right-widget-panel", "bottom-widget-panel", "page-widget-panel"]) {
    const element = new Element();
    element.id = id;
    element.removeAttribute = name => delete element.attributes[name];
    elements.set(`#${id}`, element);
  }
  const dashboard = new Element();
  dashboard.children = [...elements.values()];
  dashboard.append = (...children) => { dashboard.children = children; };
  dashboard.contains = element => element === focused;
  let focusRestored = false;
  const focused = {focus: () => { focusRestored = true; }};
  dashboard.classList.toggle = (name, enabled) => enabled ? classes.add(name) : classes.delete(name);
  elements.set("#dashboard-shell", dashboard);
  const context = {
    settings: {bookmark_position: "top", widget_pages: "0"},
    widgets: [], activeWidgetPage: 0, stackedDashboard: {matches: false},
    $: selector => {
      if (!elements.has(selector)) {
        const element = new Element();
        element.removeAttribute = name => delete element.attributes[name];
        elements.set(selector, element);
      }
      return elements.get(selector);
    },
    document: {createElement: () => new Element(), activeElement: focused, body: new Element()},
    window: {location: {hash: ""}},
    resetDockerStackState() {},
    bindWidgetPageDropTarget() {},
    bookmarkPanelHeight() {
      const height = Number(context.settings.bookmark_panel_height || 100);
      return context.widgets.some(widget => widget.page === 0 && widget.side === "bottom") ? Math.min(height, 80) : height;
    },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  const order = () => dashboard.children.map(panel => panel.id);
  context.settings.bookmark_panel_height = "75";
  context.renderWidgetPages();
  assert.equal(dashboard.style.gridTemplateRows, "75fr 25fr");
  assert.deepEqual(order(), ["left-widget-panel", "bookmark-panel", "bottom-widget-panel", "right-widget-panel", "page-widget-panel"]);
  assert.equal(context.$("#bottom-widget-panel").hidden, false);

  context.settings.bookmark_position = "bottom";
  context.renderWidgetPages();
  assert.equal(dashboard.style.gridTemplateRows, "25fr 75fr");
  assert.equal(classes.has("bookmarks-below"), true);
  assert.deepEqual(order(), ["left-widget-panel", "bottom-widget-panel", "bookmark-panel", "right-widget-panel", "page-widget-panel"]);

  context.stackedDashboard.matches = true;
  focusRestored = false;
  context.syncDashboardPanelOrder();
  assert.equal(focusRestored, true);
  assert.deepEqual(order(), ["left-widget-panel", "right-widget-panel", "bottom-widget-panel", "bookmark-panel", "page-widget-panel"]);
  context.settings.bookmark_position = "top";
  context.renderWidgetPages();
  assert.deepEqual(order(), ["bookmark-panel", "left-widget-panel", "right-widget-panel", "bottom-widget-panel", "page-widget-panel"]);

  context.settings.bookmark_position = "bottom";
  context.settings.bookmark_panel_height = "100";
  context.renderWidgetPages();
  assert.equal(context.$("#bottom-widget-panel").hidden, true);
  assert.equal(dashboard.style.gridTemplateRows, "0fr 1fr");
  context.widgets = [{page: 0, side: "bottom"}];
  context.renderWidgetPages();
  assert.equal(context.$("#bottom-widget-panel").hidden, false);
  assert.equal(dashboard.style.gridTemplateRows, "20fr 80fr");

  context.settings.widget_pages = "1";
  context.activeWidgetPage = 1;
  context.renderWidgetPages();
  assert.equal(context.$("#bookmark-panel").hidden, true);
  assert.equal(context.$("#bottom-widget-panel").hidden, true);
  assert.equal(context.$("#page-widget-panel").hidden, false);
  assert.equal(classes.has("bookmarks-below"), false);
  assert.equal(dashboard.style.gridTemplateRows, "1fr");
  context.settings.widget_pages = "0";
  context.settings.docker_enabled = "true";
  context.window.location.hash = "#docker";
  context.renderWidgetPages();
  assert.equal(context.$("#docker-page").hidden, false);
  assert.equal(context.$("#docker-button").attributes["aria-current"], "page");
  assert.equal(context.$("#home-button").hidden, false);
  assert.equal(dashboard.hidden, true);
  context.settings.docker_enabled = "false";
  context.renderWidgetPages();
  assert.equal(context.$("#docker-page").hidden, true);
  assert.equal(dashboard.hidden, false);
});

test("primary and secondary text colors cover their UI roles", () => {
  const css = fs.readFileSync(path.join(__dirname, "static", "app.css"), "utf8");
  for (const selector of ["button", ".folder-name", ".service-widget-title", ".widget-section-toggle"]) {
    const rule = css.slice(css.indexOf(`${selector} {`));
    assert.match(rule, /color:\s*var\(--primary-text\)/, `${selector} should use primary text color`);
  }
  for (const selector of [".bookmark-link", ".shortcut-link", ".search-wrap input", ".widget-value-label", ".service-widget"]) {
    const rule = css.slice(css.indexOf(`${selector} {`));
    assert.match(rule, /color:\s*(?:color-mix\([^;]*var\(--secondary-text\)|var\(--secondary-text\))/,
      `${selector} should use secondary text color`);
  }
});

test("text color controls are in Appearance rather than Bookmarks settings", () => {
  const template = fs.readFileSync(path.join(__dirname, "templates", "index.html"), "utf8");
  const appearanceStart = template.indexOf('id="appearance-settings-panel"');
  const bookmarksStart = template.indexOf('id="bookmarks-settings-panel"');
  const searchStart = template.indexOf('id="search-settings-panel"');
  const appearance = template.slice(appearanceStart, bookmarksStart);
  const bookmarks = template.slice(bookmarksStart, searchStart);
  assert.ok(appearance.indexOf("Primary Text Color") < appearance.indexOf("Secondary Text Color"));
  assert.match(appearance, /id="folder-text-color"/);
  assert.match(appearance, /id="bookmark-text-color"/);
  assert.doesNotMatch(bookmarks, /id="folder-text-color"|id="bookmark-text-color"/);
});

test("choosing a file starts its upload and file controls use themed buttons", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function bindFileUpload(");
  const end = source.indexOf("\nbindFileUpload($(\"#background-upload\")", start);
  assert.ok(start >= 0 && end > start);
  const alerts = [];
  const context = {alert: message => alerts.push(message)};
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);

  const input = new Element();
  const file = {name: "icon.svg"};
  input.files = [file];
  let uploaded;
  context.bindFileUpload(input, async selected => { uploaded = selected; });
  await input.onchange();
  assert.equal(uploaded, file);
  assert.equal(input.disabled, false);

  const failedInput = new Element();
  failedInput.files = [file];
  context.bindFileUpload(failedInput, async () => { throw new Error("offline"); });
  await failedInput.onchange();
  assert.deepEqual(alerts, ["Upload failed: offline"]);
  assert.equal(failedInput.disabled, false);

  const template = fs.readFileSync(path.join(__dirname, "templates", "index.html"), "utf8");
  assert.doesNotMatch(template, /id="upload-(?:background|default-icon|web-icon)"/);
  const css = fs.readFileSync(path.join(__dirname, "static", "app.css"), "utf8");
  assert.match(css, /input\[type="file"\]::file-selector-button/);
});

function widgetLoadingContext() {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const navigationStart = source.indexOf("function setActiveWidgetPage(");
  const navigationEnd = source.indexOf("\nfunction ", navigationStart + 1);
  const cacheStart = source.indexOf("const widgetDataCache =");
  const cacheEnd = source.indexOf("\nconst STREAM_STATE_ICONS", cacheStart);
  assert.ok(navigationStart >= 0 && navigationEnd > navigationStart && cacheStart >= 0 && cacheEnd > cacheStart);
  const requests = [];
  const timers = new Map();
  const events = {};
  let nextTimer = 0;
  let now = 100000;
  const context = {
    widgets: [{id: "home", type: "sonarr", page: 0}, {id: "page", type: "radarr", page: 1}],
    activeWidgetPage: 0, settings: {}, DOCKER_WIDGET_PAGE: 5,
    document: {
      createElement: () => new Element(), visibilityState: "visible", hasFocus: () => true,
      addEventListener: (name, callback) => { events[name] = callback; },
    },
    window: {
      setTimeout: (callback, delay) => { const id = ++nextTimer; timers.set(id, {callback, delay}); return id; },
      clearTimeout: id => timers.delete(id),
      addEventListener: (name, callback) => { events[name] = callback; },
    },
    Date: class extends Date { static now() { return now; } },
    api: path => new Promise((resolve, reject) => requests.push({path, resolve, reject})),
    renderWidgetValues: (target, data) => {
      target.replaceChildren();
      target.textContent = data.value;
      target.renderCount = (target.renderCount || 0) + 1;
    },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(navigationStart, navigationEnd) + source.slice(cacheStart, cacheEnd), context);
  return {context, requests, timers, events, advance: ms => { now += ms; }};
}

test("widget refresh keeps its deadline across rerenders and displays data after the response", async () => {
  const {context, requests, timers} = widgetLoadingContext();
  const widget = context.widgets[0];
  const first = Object.assign(new Element(), {isConnected: true});
  const initial = context.loadWidgetData(widget, first);
  context.scheduleWidgetRefresh(widget, first);
  requests[0].resolve({value: "old"});
  await initial;

  first.isConnected = false;
  const latest = Object.assign(new Element(), {isConnected: true});
  await context.loadWidgetData(widget, latest);
  context.scheduleWidgetRefresh(widget, latest);
  assert.equal(timers.size, 1);
  const [id, timer] = timers.entries().next().value;
  assert.equal(timer.delay, 10000);
  timers.delete(id);
  const refresh = timer.callback();
  assert.equal(requests.length, 2);
  assert.equal(latest.textContent, "old");
  requests[1].resolve({value: "new"});
  await refresh;
  assert.equal(latest.textContent, "new");
  assert.equal(timers.size, 1);
  const unchanged = context.loadWidgetData(widget, latest, true);
  const marker = new Element();
  latest.appendChild(marker);
  const renderCount = latest.renderCount;
  requests[2].resolve({value: "new"});
  await unchanged;
  assert.equal(latest.renderCount, renderCount);
  assert.equal(latest.children[0], marker);
});

test("stocks use a per-card interval and manual refresh restarts the countdown", async () => {
  const {context, requests, timers, advance} = widgetLoadingContext();
  const widget = {id: "stock", type: "stocks"};
  const target = Object.assign(new Element(), {isConnected: true});
  context.settings.widget_refresh_interval = "1";
  assert.equal(context.widgetRefreshInterval(widget), 1800000);
  widget.options = {refresh_minutes: "5"};
  const initial = context.loadWidgetData(widget, target);
  context.scheduleWidgetRefresh(widget, target);
  requests[0].resolve({value: "first"});
  await initial;
  advance(60000);
  await context.loadWidgetData(widget, target);
  assert.equal(requests.length, 1);
  const manual = context.loadWidgetData(widget, target, true);
  requests[1].resolve({value: "updated"});
  await manual;
  assert.equal(target.textContent, "updated");
  advance(240000);
  const [id, timer] = timers.entries().next().value;
  assert.equal(timer.delay, 300000);
  timers.delete(id);
  await timer.callback();
  assert.equal(requests.length, 2);
  assert.equal(timers.values().next().value.delay, 60000);
  advance(60000);
  const automatic = timers.values().next().value.callback();
  requests[2].resolve({value: "next"});
  await automatic;
  assert.equal(target.textContent, "next");
});

test("weather requests are limited to the selected interval even after a failed refresh", async () => {
  const {context, requests, timers, events, advance} = widgetLoadingContext();
  const widget = {id: "weather", type: "weather"};
  const target = Object.assign(new Element(), {isConnected: true});
  context.settings.widget_refresh_interval = "1";
  const initial = context.loadWidgetData(widget, target);
  context.scheduleWidgetRefresh(widget, target);
  assert.equal(timers.values().next().value.delay, 900000);
  assert.equal(context.widgetRefreshInterval({...widget, options: {refresh_minutes: "7"}}), 420000);

  requests[0].reject(new Error("Offline"));
  await initial;
  advance(899999);
  events.focus();
  await context.loadWidgetData(widget, target, true);
  assert.equal(requests.length, 1);

  advance(1);
  const [id, timer] = timers.entries().next().value;
  timers.delete(id);
  const refresh = timer.callback();
  assert.equal(requests.length, 2);
  requests[1].resolve({value: "forecast"});
  await refresh;
  assert.equal(target.textContent, "forecast");
});

test("widget refresh pauses while unfocused and refreshes stale data on focus", async () => {
  const {context, requests, timers, events, advance} = widgetLoadingContext();
  const widget = context.widgets[0];
  const target = Object.assign(new Element(), {isConnected: true});
  const initial = context.loadWidgetData(widget, target);
  context.scheduleWidgetRefresh(widget, target);
  requests[0].resolve({value: "old"});
  await initial;
  context.document.hasFocus = () => false;
  advance(10000);
  const [id, timer] = timers.entries().next().value;
  timers.delete(id);
  await timer.callback();
  assert.equal(requests.length, 1);
  assert.equal(target.textContent, "old");

  context.document.hasFocus = () => true;
  events.focus();
  events.visibilitychange();
  assert.equal(requests.length, 2);
  assert.equal(target.textContent, "old");
  requests[1].resolve({value: "new"});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(target.textContent, "new");

  const pending = context.loadWidgetData(widget, target, true);
  context.document.visibilityState = "hidden";
  requests[2].resolve({value: "hidden update"});
  await pending;
  assert.equal(target.textContent, "new");
  context.document.visibilityState = "visible";
  events.focus();
  requests[3].resolve({value: "visible update"});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(target.textContent, "visible update");
});

test("global refresh interval applies to Custom API widgets and replaces existing timers", () => {
  const {context, timers} = widgetLoadingContext();
  const target = Object.assign(new Element(), {isConnected: true});
  const widget = {id: "custom", type: "customapi", options: {refresh_interval: "12000"}};
  context.scheduleWidgetRefresh(widget, target);
  assert.equal(timers.values().next().value.delay, 10000);
  context.settings.widget_refresh_interval = "2";
  context.scheduleWidgetRefresh(widget, target);
  assert.equal(timers.size, 1);
  assert.equal(timers.values().next().value.delay, 2000);
});

test("changing the interval during a refresh does not restore the old timer", async () => {
  const {context, requests, timers} = widgetLoadingContext();
  const widget = context.widgets[0];
  const target = Object.assign(new Element(), {isConnected: true});
  const initial = context.loadWidgetData(widget, target);
  context.scheduleWidgetRefresh(widget, target);
  requests[0].resolve({value: "old"});
  await initial;
  const [id, timer] = timers.entries().next().value;
  timers.delete(id);
  const pending = timer.callback();
  context.settings.widget_refresh_interval = "2";
  context.scheduleWidgetRefresh(widget, target);
  requests[1].resolve({value: "new"});
  await pending;
  assert.equal(timers.size, 1);
  assert.equal(timers.values().next().value.delay, 2000);
  assert.equal(target.textContent, "new");
});

test("qBittorrent refreshes repeatedly without replacing displayed data before responses", async () => {
  const {context, requests, timers} = widgetLoadingContext();
  const widget = {id: "torrent", type: "qbittorrent"};
  const target = Object.assign(new Element(), {isConnected: true});
  const initial = context.loadWidgetData(widget, target);
  context.scheduleWidgetRefresh(widget, target);
  requests[0].resolve({value: "1 KiB/s"});
  await initial;
  for (const [index, value] of ["2 KiB/s", "3 KiB/s"].entries()) {
    const [id, timer] = timers.entries().next().value;
    assert.equal(timer.delay, 10000);
    timers.delete(id);
    const pending = timer.callback();
    assert.equal(requests[index + 1].path, "/api/widgets/torrent/data");
    assert.equal(target.textContent, index === 0 ? "1 KiB/s" : "2 KiB/s");
    requests[index + 1].resolve({value});
    await pending;
    assert.equal(target.textContent, value);
  }
});

test("widgets first rendered in an unfocused tab load when it gains focus", async () => {
  const {context, requests, events} = widgetLoadingContext();
  const widget = context.widgets[0];
  const target = Object.assign(new Element(), {isConnected: true, textContent: "Loading…"});
  context.document.hasFocus = () => false;
  await context.loadWidgetData(widget, target);
  context.scheduleWidgetRefresh(widget, target);
  assert.equal(requests.length, 0);
  context.document.hasFocus = () => true;
  events.focus();
  assert.equal(requests.length, 1);
  requests[0].resolve({value: "loaded"});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(target.textContent, "loaded");
});

test("page navigation refreshes cached widgets while keeping their previous data", async () => {
  const {context, requests} = widgetLoadingContext();
  const home = Object.assign(new Element(), {isConnected: true});
  const initial = context.loadWidgetData(context.widgets[0], home);
  requests[0].resolve({value: "old"});
  await initial;

  context.setActiveWidgetPage(1);
  const page = Object.assign(new Element(), {isConnected: true});
  const pageLoad = context.loadWidgetData(context.widgets[1], page);
  requests[1].resolve({value: "other page"});
  await pageLoad;

  context.setActiveWidgetPage(0);
  const returned = Object.assign(new Element(), {isConnected: true});
  const refresh = context.loadWidgetData(context.widgets[0], returned);
  assert.equal(returned.textContent, "old");
  assert.equal(requests.length, 3);
  assert.equal(requests[2].path, "/api/widgets/home/data");
  requests[2].resolve({value: "new"});
  await refresh;
  assert.equal(returned.textContent, "new");

  const rerender = Object.assign(new Element(), {isConnected: true});
  await context.loadWidgetData(context.widgets[0], rerender);
  assert.equal(rerender.textContent, "new");
  assert.equal(requests.length, 3);
});

test("widget refresh retains cached data on failure and reports the error", async () => {
  const {context, requests} = widgetLoadingContext();
  const target = Object.assign(new Element(), {isConnected: true});
  const initial = context.loadWidgetData(context.widgets[0], target);
  requests[0].resolve({value: "old"});
  await initial;
  const existingChild = new Element();
  target.appendChild(existingChild);
  const refresh = context.loadWidgetData(context.widgets[0], target, true);
  assert.equal(target.children[0], existingChild);
  requests[1].reject(new Error("Service unavailable"));
  await refresh;
  assert.equal(target.textContent, "old");
  assert.equal(target.children[1].textContent, "Service unavailable");
  assert.equal(target.children[1].className, "widget-error widget-refresh-error");

  const returned = Object.assign(new Element(), {isConnected: true});
  context.setActiveWidgetPage(0);
  const retry = context.loadWidgetData(context.widgets[0], returned);
  requests[2].resolve({error: "Upstream unavailable"});
  await retry;
  assert.equal(returned.textContent, "old");
  assert.equal(returned.children[0].textContent, "Upstream unavailable");
});

test("widget refresh ignores older responses and updates the latest rendered target", async () => {
  const {context, requests} = widgetLoadingContext();
  const first = Object.assign(new Element(), {isConnected: true});
  const initial = context.loadWidgetData(context.widgets[0], first);
  requests[0].resolve({value: "old"});
  await initial;
  const older = context.loadWidgetData(context.widgets[0], first, true);
  context.setActiveWidgetPage(0);
  first.isConnected = false;
  const second = Object.assign(new Element(), {isConnected: true});
  const newer = context.loadWidgetData(context.widgets[0], second);
  requests[1].resolve({value: "outdated"});
  await older;
  assert.equal(second.textContent, "old");

  second.isConnected = false;
  const latest = Object.assign(new Element(), {isConnected: true});
  const rerender = context.loadWidgetData(context.widgets[0], latest);
  requests[2].resolve({value: "new"});
  await newer;
  requests[3].resolve({value: "newest"});
  await rerender;
  assert.equal(latest.textContent, "newest");

  const pending = context.loadWidgetData(context.widgets[0], latest, true);
  latest.isConnected = false;
  const replacement = Object.assign(new Element(), {isConnected: true});
  await context.loadWidgetData(context.widgets[0], replacement);
  requests[4].resolve({value: "after rerender"});
  await pending;
  assert.equal(replacement.textContent, "after rerender");
});

test("section icons render uploaded images and preserve legacy symbols", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderWidgetSection(");
  const end = source.indexOf("\nfunction ", start + 1);
  assert.ok(start >= 0 && end > start);
  const context = {
    settings: {}, document: {
      createElement: tag => Object.assign(new Element(), {tag}),
      createElementNS: (_namespace, tag) => Object.assign(new Element(), {tag}),
    },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  const iconFor = section => context.renderWidgetSection({id: "a b", name: "Section", collapsed: true, ...section}, []).children[0].children[0].children[1];
  const uploaded = iconFor({customIcon: "image.svg", icon: "legacy"});
  assert.equal(uploaded.tag, "img");
  assert.equal(uploaded.src, "/api/widgets/a%20b/icon?v=image.svg");
  assert.equal(uploaded.alt, "");
  const legacy = iconFor({icon: "legacy"});
  assert.equal(legacy.tag, "span");
  assert.equal(legacy.textContent, "legacy");
  assert.equal(iconFor({}).className, "widget-section-name");
  const disclosure = context.renderWidgetSection({id: "section", name: "Section", collapsed: true}, []).children[0].children[0].children[0];
  assert.equal(disclosure.tag, "svg");
  assert.equal(disclosure.children[0].attributes.d, "m9 6 6 6-6 6");
});

test("widget links use configured href and never API option URLs", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const helpersStart = source.indexOf("function referenceURL(");
  const helpersEnd = source.indexOf("\nfunction renderWidget(", helpersStart);
  const renderStart = helpersEnd;
  const renderEnd = source.indexOf("\nfunction widgetDropBefore(", renderStart);
  assert.ok(helpersStart >= 0 && renderEnd > renderStart);
  let copied = "";
  let actions = [];
  const context = {
    settings: {}, widgets: [], URL, console,
    document: {createElement: tag => Object.assign(new Element(), {tag})},
    navigator: {clipboard: {writeText: async value => { copied = value; }}},
    window: {open() {}},
    showWidgetContextMenu: (_event, nextActions) => { actions = nextActions; },
    alert: message => { throw new Error(message); },
    loadWidgetData() {}, scheduleWidgetRefresh() {},
    openWidgetDialog() {}, resizeWidget() {}, invalidateWidgetCache() {}, api() {}, load() {},
  };
  vm.createContext(context);
  vm.runInContext(source.slice(helpersStart, helpersEnd) + source.slice(renderStart, renderEnd), context);

  const widget = {
    id: "shortcut", type: "shortcut", name: "Shortcut", width: 1, height: 1,
    href: "https://destination.example/path", options: {endpoint: "https://private.example/api"},
  };
  const card = context.renderWidget(widget);
  for (const show_text of ["false", "true"]) {
    for (const alignment of [undefined, "auto", "left", "center", "right"]) {
      const shortcut = context.renderWidget({...widget, options: {show_text, alignment}});
      const expected = [undefined, "auto"].includes(alignment) ? (show_text === "true" ? "left" : "center") : alignment;
      assert.equal(shortcut.children[0].style.justifyContent, expected);
    }
  }
  assert.equal(context.widgetServiceURL(widget), widget.href);
  assert.equal(context.widgetServiceURL({...widget, href: "", options: {endpoint: "https://private.example/api"}}), "");
  card.oncontextmenu({preventDefault() {}, stopPropagation() {}, clientX: 0, clientY: 0});
  const copyAction = actions.find(action => action.label === "Copy link");
  assert.ok(copyAction);
  assert.equal(copyAction.disabled, false);
  await copyAction.run();
  assert.equal(copied, widget.href);

  const endpointOnly = context.renderWidget({
    ...widget, id: "endpoint-only", href: "", options: {endpoint: "https://private.example/api"},
  });
  endpointOnly.oncontextmenu({preventDefault() {}, stopPropagation() {}, clientX: 0, clientY: 0});
  assert.equal(actions.find(action => action.label === "Copy link").disabled, true);
});

test("widget-area context actions use the clicked page and placement", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const menuStart = source.indexOf('for (const panel of document.querySelectorAll(".widget-area"))');
  const menuEnd = source.indexOf("\nconst widgetDataCache", menuStart);
  const shortcutStart = source.indexOf("function openShortcutDialog(");
  const shortcutEnd = source.indexOf("\nfunction openWidgetSectionDialog(", shortcutStart);
  assert.ok(menuStart >= 0 && menuEnd > menuStart && shortcutStart >= 0 && shortcutEnd > shortcutStart);
  const panels = ["left-widget-panel", "right-widget-panel", "bottom-widget-panel", "page-widget-panel", "docker-right-widget-panel"].map(id => {
    const panel = new Element();
    panel.id = id;
    return panel;
  });
  let actions = [];
  const calls = [];
  const context = {
    activeWidgetPage: 0, pendingWidgetPage: 0, pendingWidgetSide: "left", DOCKER_WIDGET_PAGE: 5,
    document: {querySelectorAll: () => panels},
    showWidgetContextMenu: (_event, nextActions) => { actions = nextActions; },
    openWidgetTypeDialog: (page, side) => calls.push(["widget", page, side]),
    openWidgetSectionDialog: (_section, page, side) => calls.push(["section", page, side]),
    openWidgetDialog: (type, _widget, page) => calls.push([type, page, context.pendingWidgetSide]),
  };
  vm.createContext(context);
  vm.runInContext(source.slice(menuStart, menuEnd) + source.slice(shortcutStart, shortcutEnd), context);
  const openMenu = (panel, side = null, onCard = false) => {
    let prevented = false;
    panel.oncontextmenu({
      target: {closest: selector => selector.startsWith(".service-widget")
        ? onCard : side === null ? null : {dataset: {widgetSide: side}}},
      preventDefault() { prevented = true; },
    });
    return prevented;
  };
  assert.equal(openMenu(panels[1]), true);
  assert.deepEqual(Array.from(actions, action => action.label), ["Add widget", "Add widget section", "Add widget shortcut"]);
  actions.forEach(action => action.run());
  assert.deepEqual(calls, [["widget", 0, "right"], ["section", 0, "right"], ["shortcut", 0, "right"]]);
  assert.equal(context.pendingWidgetPage, 0);
  openMenu(panels[2], "bottom");
  actions[1].run();
  actions[2].run();
  assert.deepEqual(calls.slice(-2), [["section", 0, "bottom"], ["shortcut", 0, "bottom"]]);
  context.activeWidgetPage = 2;
  openMenu(panels[3]);
  actions.forEach(action => action.run());
  assert.deepEqual(calls.slice(-3), [["widget", 2, ""], ["section", 2, ""], ["shortcut", 2, ""]]);
  assert.equal(context.pendingWidgetPage, 2);
  openMenu(panels[4]);
  assert.deepEqual(Array.from(actions, action => action.label), ["Add widget", "Add widget section", "Add widget shortcut"]);
  actions.forEach(action => action.run());
  assert.deepEqual(calls.slice(-3), [["widget", 5, "right"], ["section", 5, "right"], ["shortcut", 5, "right"]]);
  assert.equal(openMenu(panels[1], null, true), false);
});

test("bookmark context menus expose copy link and disable it for folders", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function openContext(");
  const end = source.indexOf("\nasync function openBookmarkSettings(", start);
  const copyButton = new Element();
  const resizeButton = new Element();
  const menu = new Element();
  menu.querySelector = selector => selector.includes("copy-link") ? copyButton : resizeButton;
  menu.offsetHeight = 34;
  const context = {
    $: () => menu,
    nodes: [
      {id: 1, kind: "bookmark", url: "https://destination.example"},
      {id: 2, kind: "folder"},
    ],
    contextNodeId: null, innerWidth: 1024, innerHeight: 768, URL,
    positionContextMenu: menu => { menu.hidden = false; },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(source.indexOf("function referenceURL("), source.indexOf("\nfunction widgetServiceURL(", source.indexOf("function referenceURL("))) +
    source.slice(start, end), context);

  const event = id => ({
    preventDefault() {},
    currentTarget: {dataset: {id: String(id)}},
    clientX: 10, clientY: 10,
  });
  context.openContext(event(1));
  assert.equal(copyButton.disabled, false);
  assert.equal(menu.hidden, false);
  context.openContext(event(2));
  assert.equal(copyButton.disabled, true);
  const template = fs.readFileSync(path.join(__dirname, "templates", "index.html"), "utf8");
  assert.match(template, /<button[^>]+data-action="copy-link">Copy link<\/button>/);
});

test("context menus fit the viewport using their actual size", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function positionContextMenu(");
  const end = source.indexOf("\nfunction showWidgetContextMenu(", start);
  assert.ok(start >= 0 && end > start);
  const context = {innerWidth: 320, innerHeight: 240};
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  const menu = Object.assign(new Element(), {hidden: true, offsetWidth: 180, offsetHeight: 76});
  context.positionContextMenu(menu, {clientX: 310, clientY: 235});
  assert.equal(menu.hidden, false);
  assert.equal(menu.style.left, "136px");
  assert.equal(menu.style.top, "156px");
  context.positionContextMenu(menu, {clientX: 0, clientY: 0});
  assert.equal(menu.style.left, "4px");
  assert.equal(menu.style.top, "4px");
});

test("section toggle uses one static icon", () => {
  const template = fs.readFileSync(path.join(__dirname, "templates", "index.html"), "utf8");
  const button = template.match(/<button id="sections-toggle-button"[\s\S]*?<\/button>/)?.[0];
  assert.ok(button);
  assert.equal((button.match(/<svg\b/g) || []).length, 1);
  assert.doesNotMatch(button, /\shidden(?:\s|=|>)/);
  assert.match(button, /title="expand\/collapse all sections"/);
});

test("section toggle persists the current page and switches its next action", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderSectionToggle(");
  const end = source.indexOf("\nfunction renderWidgetColumn(", start);
  assert.ok(start >= 0 && end > start);
  const elements = Object.fromEntries([
    "#sections-toggle-button", "#sections-menu-button",
  ].map(id => [id, new Element()]));
  elements["#sections-toggle-button"].title = "expand/collapse all sections";
  const changes = [];
  const context = {
    $: selector => elements[selector],
    widgets: [
      {id: "one", type: "section", page: 0},
      {id: "two", type: "section", page: 0, collapsed: true},
      {id: "elsewhere", type: "section", page: 1},
      {id: "widget", type: "shortcut", page: 0},
    ],
    settings: {}, activeWidgetPage: 0, DOCKER_WIDGET_PAGE: 5, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
    updateWidget: async (section, shouldRender) => {
      changes.push([section.id, section.collapsed, shouldRender]);
      context.widgets = context.widgets.map(widget => widget.id === section.id ? section : widget);
    },
    render: () => context.renderSectionToggle(),
    alert: message => { throw new Error(message); },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  await context.toggleAllWidgetSections();
  assert.deepEqual(changes, [["one", true, false]]);
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections");
  assert.equal(elements["#sections-toggle-button"].title, "expand/collapse all sections");
  context.activeWidgetPage = 1;
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  await context.toggleAllWidgetSections();
  assert.deepEqual(changes[1], ["elsewhere", true, false]);
  context.activeWidgetPage = 0;
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections");
  await context.toggleAllWidgetSections();
  assert.deepEqual(changes.slice(2), [["one", false, false], ["two", false, false]]);
  assert.equal(context.widgets[2].collapsed, true);
  assert.equal(elements["#sections-menu-button"].textContent, "Collapse");
  context.activeWidgetPage = 1;
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections");
  context.activeWidgetPage = 2;
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].disabled, true);
});

test("section toggle reports partial failures and keeps the failed action available", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderSectionToggle(");
  const end = source.indexOf("\nfunction renderWidgetColumn(", start);
  const elements = Object.fromEntries([
    "#sections-toggle-button", "#sections-menu-button",
  ].map(id => [id, new Element()]));
  const messages = [];
  const context = {
    $: selector => elements[selector],
    widgets: [{id: "one", type: "section", page: 0}, {id: "two", type: "section", page: 0}],
    settings: {}, activeWidgetPage: 0, DOCKER_WIDGET_PAGE: 5, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
    updateWidget: async section => {
      if (section.id === "two") throw new Error("Update failed");
      context.widgets = context.widgets.map(widget => widget.id === section.id ? section : widget);
    },
    render: () => context.renderSectionToggle(),
    alert: message => messages.push(message),
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  await context.toggleAllWidgetSections();
  assert.deepEqual(messages, ["Update failed"]);
  assert.equal(context.widgets[0].collapsed, true);
  assert.equal(context.widgets[1].collapsed, undefined);
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  assert.equal(elements["#sections-toggle-button"].disabled, false);
});

test("page changes during a section update retain each page's action", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderSectionToggle(");
  const end = source.indexOf("\nfunction renderWidgetColumn(", start);
  const elements = Object.fromEntries([
    "#sections-toggle-button", "#sections-menu-button",
  ].map(id => [id, new Element()]));
  let finishUpdate;
  const context = {
    $: selector => elements[selector],
    widgets: [{id: "one", type: "section", page: 0}, {id: "two", type: "section", page: 1}],
    settings: {}, activeWidgetPage: 0, DOCKER_WIDGET_PAGE: 5, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
    updateWidget: section => new Promise(resolve => {
      finishUpdate = () => {
        context.widgets = context.widgets.map(widget => widget.id === section.id ? section : widget);
        resolve();
      };
    }),
    render: () => context.renderSectionToggle(),
    alert: message => { throw new Error(message); },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  const update = context.toggleAllWidgetSections();
  context.activeWidgetPage = 1;
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  assert.equal(elements["#sections-toggle-button"].disabled, true);
  finishUpdate();
  await update;
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  assert.equal(elements["#sections-toggle-button"].disabled, false);
  context.activeWidgetPage = 0;
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections");
});

test("individual section toggles update the page action when all sections agree", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderSectionToggle(");
  const end = source.indexOf("\nfunction renderWidgetColumn(", start);
  const sectionStart = source.indexOf("function renderWidgetSection(");
  const sectionEnd = source.indexOf("\nfunction ", sectionStart + 1);
  const elements = Object.fromEntries([
    "#sections-toggle-button", "#sections-menu-button",
  ].map(id => [id, new Element()]));
  const context = {
    $: selector => elements[selector], settings: {},
    document: {createElement: () => new Element(), createElementNS: () => new Element()},
    widgets: [
      {id: "one", type: "section", page: 0, name: "First", collapsed: true},
      {id: "two", type: "section", page: 0, name: "Second", collapsed: true},
    ],
    activeWidgetPage: 0, DOCKER_WIDGET_PAGE: 5, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
    updateWidget: async section => {
      context.widgets = context.widgets.map(widget => widget.id === section.id ? section : widget);
    },
    render: () => context.renderSectionToggle(),
    bindWidgetDropZone: () => {},
    alert: message => { throw new Error(message); },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end) + source.slice(sectionStart, sectionEnd), context);
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections");
  await context.renderWidgetSection(context.widgets[0], context.widgets).children[0].children[0].onclick();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections");
  await context.renderWidgetSection(context.widgets[1], context.widgets).children[0].children[0].onclick();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  await context.renderWidgetSection(context.widgets[0], context.widgets).children[0].children[0].onclick();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  await context.renderWidgetSection(context.widgets[1], context.widgets).children[0].children[0].onclick();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections");
});

test("the optional Home toggle expands all bookmark folders while manual navigation remains exclusive", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderSectionToggle(");
  const end = source.indexOf("\nfunction renderWidgetColumn(", start);
  const folderStart = source.indexOf("function toggleFolder(");
  const folderEnd = source.indexOf("\nfunction openContext(", folderStart);
  const elements = Object.fromEntries(["#sections-toggle-button", "#sections-menu-button", "#search"].map(id => [id, new Element()]));
  elements["#search"].value = "";
  const context = {
    $: selector => elements[selector],
    settings: {toggle_bookmark_folders: "false"},
    widgets: [],
    nodes: [
      {id: 1, parentId: null, kind: "folder"},
      {id: 2, parentId: 1, kind: "folder"},
      {id: 3, parentId: 1, kind: "folder"},
      {id: 4, parentId: 2, kind: "folder"},
      {id: 5, parentId: 2, kind: "folder"},
      {id: 6, parentId: 3, kind: "bookmark"},
    ],
    expandedFolders: new Set([1]),
    activeWidgetPage: 0, DOCKER_WIDGET_PAGE: 5, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
    childrenOf: parent => context.nodes.filter(node => node.parentId === parent),
    render: () => context.renderSectionToggle(),
    updateWidget: async () => { throw new Error("Unexpected section update"); },
    alert: message => { throw new Error(message); },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end) + source.slice(folderStart, folderEnd), context);
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].disabled, true);
  context.settings.toggle_bookmark_folders = "true";
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].disabled, false);
  assert.equal(elements["#sections-menu-button"].textContent, "Collapse");
  await context.toggleAllWidgetSections();
  assert.equal(context.expandedFolders.size, 0);
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections and bookmark folders");
  await context.toggleAllWidgetSections();
  assert.deepEqual([...context.expandedFolders].sort(), [1, 2, 3, 4, 5]);
  context.toggleFolder(context.nodes[2]);
  assert.deepEqual([...context.expandedFolders], [1]);
  context.toggleFolder(context.nodes[1]);
  context.toggleFolder(context.nodes[3]);
  context.toggleFolder(context.nodes[4]);
  assert.deepEqual([...context.expandedFolders], [1, 2, 5]);
  context.toggleFolder(context.nodes[2]);
  assert.deepEqual([...context.expandedFolders], [1, 3]);
  context.activeWidgetPage = 1;
  context.renderSectionToggle();
  assert.equal(elements["#sections-toggle-button"].disabled, true);
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
});

test("folder icon themes share choices and preserve the selected icon while browsing", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("const defaultFolderIcon");
  const end = source.indexOf('$("#folder-icon-theme").addEventListener', start);
  const elements = Object.fromEntries([
    "#folder-icon-theme", "#folder-icon-options", "#node-icon",
  ].map(selector => [selector, new Element()]));
  const context = {
    $: selector => elements[selector],
    document: {createElement: () => new Element()},
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  elements["#node-icon"].value = "/static/icons/book.svg#material";
  const render = theme => {
    elements["#folder-icon-theme"].value = theme;
    context.renderFolderIconChoices();
    return elements["#folder-icon-options"].children;
  };
  const classic = render("classic").map(choice => choice.children[0].value);
  assert.equal(classic.length, 21);
  for (const theme of ["material", "monochrome"]) {
    const choices = render(theme);
    assert.deepEqual(choices.map(choice => choice.children[0].value), classic.map(url => `${url}#${theme}`));
    const book = choices.find(choice => choice.children[0].value === `/static/icons/book.svg#${theme}`);
    assert.equal(book.children[0].checked, theme === "material");
    assert.equal(book.children[1].children[0].dataset.iconTheme, theme);
  }
  assert.equal(elements["#node-icon"].value, "/static/icons/book.svg#material");
  assert.equal(context.folderIconGraphic("/icons/custom.svg").src, "/icons/custom.svg");
  assert.equal(context.resolveFolderIcon("/static/icons/book.svg#neumorphism"), "/static/icons/book.svg");
  assert.equal(context.folderIconGraphic("/static/icons/book.svg#neumorphism").dataset.iconTheme, undefined);
});

test("expanded bookmark siblings and their descendants are rendered together", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderNode(");
  const end = source.indexOf("\nfunction toggleFolder(", start);
  const nodes = [
    {id: 1, parentId: null, kind: "folder", name: "Root"},
    {id: 2, parentId: 1, kind: "folder", name: "First"},
    {id: 3, parentId: 1, kind: "folder", name: "Second"},
    {id: 4, parentId: 2, kind: "folder", name: "Nested"},
    {id: 5, parentId: 4, kind: "bookmark", name: "Link", url: "https://example.test"},
    {id: 6, parentId: 3, kind: "bookmark", name: "Other", url: "https://example.test"},
  ];
  const context = {
    settings: {}, BUILTIN_ICON_URL: "/static/default-icon.svg", expandedFolders: new Set([1, 2, 3, 4]),
    childrenOf: parent => nodes.filter(node => node.parentId === parent),
    nameOrDescendantMatches: () => true,
    document: {createElement: tag => Object.assign(new Element(), {tagName: tag.toUpperCase()})},
    openContext() {}, dragStart() {}, dragOver() {}, dropNode() {},
  };
  vm.createContext(context);
  const iconStart = source.indexOf("const defaultFolderIcon");
  const iconEnd = source.indexOf("function clearFolderIconUpload()", iconStart);
  vm.runInContext(source.slice(iconStart, iconEnd) + source.slice(start, end), context);
  const root = context.renderNode(nodes[0], 0, "");
  const [first, second] = root.children[1].children;
  assert.equal(first.children[1].children[0].children[1].children.length, 1);
  assert.equal(second.children[1].children.length, 1);
  context.expandedFolders.delete(3);
  const collapsed = context.renderNode(nodes[0], 0, "").children[1].children[1];
  assert.equal(collapsed.className, "tree-item collapsed");
  assert.equal(collapsed.children.length, 1);
});

test("section toggle includes folders only when enabled and retains them on section update failure", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderSectionToggle(");
  const end = source.indexOf("\nfunction renderWidgetColumn(", start);
  const elements = Object.fromEntries(["#sections-toggle-button", "#sections-menu-button"].map(id => [id, new Element()]));
  const messages = [];
  let fail = false;
  const context = {
    $: selector => elements[selector], settings: {toggle_bookmark_folders: "false"},
    nodes: [{id: 1, kind: "folder"}], expandedFolders: new Set([1]),
    widgets: [{id: "section", type: "section", page: 0}],
    activeWidgetPage: 0, DOCKER_WIDGET_PAGE: 5, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
    updateWidget: async section => {
      if (fail) throw new Error("Update failed");
      context.widgets = [section];
    },
    render: () => context.renderSectionToggle(),
    alert: message => messages.push(message),
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  await context.toggleAllWidgetSections();
  assert.equal(context.expandedFolders.has(1), true);
  context.settings.toggle_bookmark_folders = "true";
  fail = true;
  await context.toggleAllWidgetSections();
  assert.deepEqual(messages, ["Update failed"]);
  assert.equal(context.expandedFolders.has(1), true);
  fail = false;
  await context.toggleAllWidgetSections();
  assert.equal(context.expandedFolders.has(1), true);
  assert.equal(context.widgets[0].collapsed, false);
  await context.toggleAllWidgetSections();
  assert.equal(context.expandedFolders.size, 0);
  assert.equal(context.widgets[0].collapsed, true);
});

test("consecutive sections form separate grid groups while drop order stays flat", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const renderStart = source.indexOf("function renderWidgetItems(");
  const renderEnd = source.indexOf("\nfunction renderWidgetSection(", renderStart);
  const dropStart = source.indexOf("function widgetDropItems(");
  const dropEnd = source.indexOf("\nfunction widgetInsertionIndex(", dropStart);
  assert.ok(renderStart >= 0 && renderEnd > renderStart && dropStart >= 0 && dropEnd > dropStart);
  const element = (className = "", id = "") => {
    const node = new Element();
    node.className = className;
    node.dataset.widgetId = id;
    node.classList.contains = name => node.className.split(" ").includes(name);
    return node;
  };
  const context = {
    document: {createElement: () => element()},
    renderWidget: widget => element("service-widget", widget.id),
    renderWidgetSection: widget => element("widget-section", widget.id),
    draggedWidgetId: null,
  };
  vm.createContext(context);
  vm.runInContext(source.slice(renderStart, renderEnd) + source.slice(dropStart, dropEnd), context);
  const column = element();
  context.renderWidgetItems(column, [
    {id: "shortcut", type: "shortcut"},
    {id: "one", type: "section"},
    {id: "child", type: "shortcut", sectionId: "one"},
    {id: "two", type: "section"},
    {id: "widget", type: "feed"},
    {id: "three", type: "section"},
    {id: "last", type: "shortcut"},
  ]);
  assert.deepEqual(column.children.map(node => node.className), [
    "service-widget", "widget-section-group", "service-widget", "widget-section-group", "service-widget",
  ]);
  assert.deepEqual(column.children[1].children.map(node => node.dataset.widgetId), ["one", "two"]);
  assert.deepEqual(Array.from(context.widgetDropItems(column), node => node.dataset.widgetId),
    ["shortcut", "one", "two", "widget", "three", "last"]);
  context.draggedWidgetId = "one";
  assert.deepEqual(Array.from(context.widgetDropItems(column), node => node.dataset.widgetId),
    ["shortcut", "two", "widget", "three", "last"]);
});

test("dropping on a grouped section uses the containing column and flat position", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function renderWidgetSection(");
  const end = source.indexOf("\nfunction ", start + 1);
  const moves = [];
  const column = {dataset: {widgetSide: "right"}};
  const context = {
    settings: {}, document: {createElement: () => new Element(), createElementNS: () => new Element()},
    widgets: [{id: "moving", type: "section"}], draggedWidgetId: "moving",
    widgetDropItems: () => [wrapper],
    moveWidgetToPosition: async (...args) => moves.push(args),
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  const wrapper = context.renderWidgetSection({id: "target", name: "Section", page: 0, collapsed: true}, []);
  wrapper.parentElement = {closest: selector => selector === ".widget-column" ? column : null};
  const header = wrapper.children[0];
  header.classList.remove = () => {};
  header.getBoundingClientRect = () => ({top: 0, height: 100});
  await header.ondrop({clientY: 90, preventDefault() {}, stopPropagation() {}});
  assert.deepEqual(moves[0], ["moving", 0, 1, "right"]);
});

test("section editor uploads, clears and retries a failed new icon without creating another section", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("function openWidgetSectionDialog(");
  const end = source.indexOf("async function deleteWidgetSection(", start);
  assert.ok(start >= 0 && end > start);
  const elements = Object.fromEntries([
    "#widget-section-title", "#widget-section-name", "#widget-section-icon", "#widget-section-remove-icon",
    "#widget-section-remove-icon-label", "#widget-section-docker-option", "#widget-section-page", "#widget-section-width", "#widget-section-collapsed",
    "#widget-section-dialog", "#add-section-choice", "#widget-section-form",
  ].map(selector => [selector, new Element()]));
  elements["#widget-section-icon"].files = [];
  elements["#widget-section-name"].focus = () => {};
  elements["#widget-section-dialog"].showModal = () => {};
  elements["#widget-section-dialog"].close = () => {};
  const calls = [];
  const alerts = [];
  let failUpload = true;
  const context = {
    $: selector => elements[selector], widgets: [], editingSectionId: null, cloningSection: null, TextEncoder, activeWidgetPage: 0, settings: {}, DOCKER_WIDGET_PAGE: 5, selectedWidgetPage: () => 0,
    pendingSectionPage: 0, pendingSectionSide: "left",
    alert: message => alerts.push(message),
    api: async (url, options) => {
      calls.push({url, method: options.method, body: JSON.parse(options.body)});
      return {...JSON.parse(options.body), id: "created"};
    },
    uploadWidgetIcon: async (id, file) => {
      calls.push({upload: id, file});
      if (failUpload) throw new Error("upload failed");
    },
    resetWidgetIcon: async id => calls.push({reset: id}),
    load: async () => {},
    rememberUniformSectionState: () => {},
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  context.openWidgetSectionDialog();
  assert.equal(elements["#widget-section-page"].value, "0");
  elements["#widget-section-name"].value = "Services";
  elements["#widget-section-icon"].files = ["image"];
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  assert.match(alerts[0], /saved.*upload failed/);
  failUpload = false;
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  assert.deepEqual(calls.map(call => call.method || "upload"), ["POST", "upload", "PUT", "upload"]);
  context.widgets = [{id: "created", type: "section", name: "Services", width: 4, customIcon: "image.svg", icon: "legacy"}];
  context.openWidgetSectionDialog(context.widgets[0]);
  assert.equal(elements["#widget-section-remove-icon-label"].hidden, false);
  elements["#widget-section-icon"].files = [];
  elements["#widget-section-remove-icon"].checked = true;
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  assert.equal(calls.at(-2).body.icon, "");
  assert.deepEqual(calls.at(-1), {reset: "created"});
  context.widgets = [{id: "created", type: "section", name: "Services", width: 4, icon: "legacy"}];
  context.openWidgetSectionDialog(context.widgets[0]);
  elements["#widget-section-remove-icon"].checked = true;
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  assert.equal(calls.at(-1).method, "PUT");
  assert.equal(calls.at(-1).body.icon, "");
  context.widgets = [{id: "created", type: "section", name: "Services", page: 0, side: "right", width: 4}];
  context.openWidgetSectionDialog(context.widgets[0]);
  assert.equal(elements["#widget-section-page"].value, "0");
  elements["#widget-section-page"].value = "3";
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  assert.equal(calls.at(-1).body.page, 3);
  assert.equal(calls.at(-1).body.side, "");
  context.openWidgetSectionDialog(context.widgets[0]);
  assert.equal(elements["#widget-section-page"].value, "3");
  elements["#widget-section-page"].value = "0";
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  assert.equal(calls.at(-1).body.page, 0);
  assert.equal(calls.at(-1).body.side, "left");
  for (const side of ["right", "bottom"]) {
    context.widgets = [];
    context.openWidgetSectionDialog(null, 0, side);
    elements["#widget-section-name"].value = "New section";
    await elements["#widget-section-form"].onsubmit({preventDefault() {}});
    assert.equal(calls.at(-1).body.page, 0);
    assert.equal(calls.at(-1).body.side, side);
  }
  context.widgets = [];
  context.openWidgetSectionDialog(null, 2, "");
  elements["#widget-section-name"].value = "Other page";
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  assert.equal(calls.at(-1).body.page, 2);
  assert.equal(calls.at(-1).body.side, "");
  context.widgets = [];
  context.openWidgetSectionDialog(null, 2, "");
  elements["#widget-section-page"].value = "0";
  elements["#widget-section-name"].value = "Moved to Home";
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  assert.equal(calls.at(-1).body.side, "left");

  const sourceSection = {id: "original", type: "section", name: "Tools", page: 0, side: "right", width: 2, collapsed: true, icon: "★"};
  context.widgets = [sourceSection];
  context.openWidgetSectionDialog(sourceSection, 0, "right", true);
  assert.equal(elements["#widget-section-name"].value, "Clone Tools");
  await elements["#widget-section-form"].onsubmit({preventDefault() {}});
  const clone = calls.at(-1);
  assert.equal(clone.method, "POST");
  assert.equal(clone.url, "/api/widgets?cloneFrom=original");
  assert.equal(clone.body.side, "right");
  assert.equal(clone.body.icon, "★");
  assert.equal(clone.body.collapsed, true);
  assert.equal(clone.body.width, 2);
  assert.equal(context.widgets[0].name, "Tools");
});

function renderers() {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf("const STREAM_STATE_ICONS");
  const end = source.indexOf("async function moveWidgetToPosition", start);
  assert.ok(start >= 0 && end > start);
  const now = "2026-12-05T12:30:00Z";
  class FixedDate extends Date {
    constructor(...args) { super(...(args.length ? args : [now])); }
    static now() { return new Date(now).getTime(); }
  }
  const context = {
    Date: FixedDate,
    document: {
      createElement: () => new Element(),
      createElementNS: () => new Element(),
    },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);
  return context;
}

test("weather shows an abbreviated weekday and condition icon on the same line", () => {
  const {renderWeatherWidget} = renderers();
  const target = new Element();
  const dates = ["2026-12-13", "2026-12-14", "2026-12-15"];
  renderWeatherWidget(target, {unit: "°C", current: 0, days: dates.map(date => ({date, high: 7, low: 2, chance: 0, code: 0}))});
  assert.equal(target.children[0].children[0].children[1].textContent, "0°C");
  assert.equal(target.children[0].children[1].children[1].textContent, "↑7°C ↓2°C");
  const weekday = new Intl.DateTimeFormat(undefined, {weekday: "short", timeZone: "UTC"});
  assert.deepEqual(target.children[0].children.map(day => day.children[0].children[0].textContent),
    dates.map(date => weekday.format(new Date(date))));
  for (const day of target.children[0].children) {
    const [heading, temperatures] = day.children;
    assert.equal(day.children.length, 3);
    assert.equal(heading.children[1].textContent, "☀️");
    assert.equal(temperatures.className, "weather-temperatures");
  }
});

test("weather uses the chosen icon theme in daily and hourly forecasts", () => {
  const {renderWeatherWidget} = renderers();
  const forecast = {
    unit: "°C",
    days: [{date: "2026-12-13", code: 0}],
    hours: [{time: "12:00", code: 0, isDay: 1}],
  };
  for (const theme of ["Color", "Light", "Dark"]) {
    const target = new Element();
    target.dataset.weatherIconTheme = theme;
    renderWeatherWidget(target, forecast);
    const dailyIcon = target.children[0].children[0].children[0].children[1];
    const hourlyIcon = target.children[1].children[0].children[1].children[0];
    for (const icon of [dailyIcon, hourlyIcon]) {
      if (theme === "Color") {
        assert.equal(icon.textContent, "☀️");
      } else {
        assert.equal(icon.children[0].children.length, 1);
      }
    }
  }
});

test("weather displays hourly forecast times with AM and PM", () => {
  const {renderWeatherWidget} = renderers();
  const target = new Element();
  const hours = ["00:00", "09:00", "12:00", "13:00"].map(time => ({time}));
  renderWeatherWidget(target, {unit: "°C", days: [{date: "2026-12-13"}], hours});
  assert.deepEqual(target.children[1].children.map(row => row.children[0].textContent),
    ["12:00 AM", "9:00 AM", "12:00 PM", "1:00 PM"]);
});

test("calendar shows only today's time in both views and keeps dates when no time is shown", () => {
  const { renderCalendarWidget } = renderers();
  const todayTime = "2026-12-05T13:15:00Z";
  const items = [
    {label: "20261206", time: todayTime, value: "Today"},
    {label: "20261206", value: "All day"},
    {label: "20261206", time: "invalid", value: "Invalid time"},
    {label: "20261207", time: "2026-12-06T13:15:00Z", value: "Tomorrow"},
  ];
  const expectedTime = new Date(todayTime).toLocaleTimeString(undefined, {
    hour: "numeric", minute: "2-digit", timeZone: "Pacific/Kiritimati",
  });
  const todayDate = new Date("2026-12-06T12:00:00Z").toLocaleDateString(undefined, {
    month: "short", day: "numeric", timeZone: "UTC",
  });
  const tomorrowDate = new Date("2026-12-07T12:00:00Z").toLocaleDateString(undefined, {
    month: "short", day: "numeric", timeZone: "UTC",
  });
  for (const calendarView of ["agenda", "monthly"]) {
    const target = new Element();
    target.dataset.displayedMonth = "2026-12";
    renderCalendarWidget(target, {items, calendarView, showTime: true, timezone: "Pacific/Kiritimati"});
    if (calendarView === "agenda") {
      assert.equal(target.children.length, 1);
    } else {
      assert.deepEqual(target.children[0].children.map(button => button.textContent), ["‹", "›"]);
    }
    const rows = target.children.at(-1).children;
    assert.deepEqual(rows.map(row => row.children[0].textContent), [expectedTime, todayDate, todayDate, tomorrowDate]);
    const withoutTime = new Element();
    withoutTime.dataset.displayedMonth = "2026-12";
    renderCalendarWidget(withoutTime, {items, calendarView, showTime: false, timezone: "Pacific/Kiritimati"});
    assert.equal(withoutTime.children.at(-1).children[0].children[0].textContent, todayDate);
  }
});

test("Radarr release labels reserve the downloaded indicator position", () => {
  const { calendarEventRow } = renderers();
  for (const releaseType of ["Digital", "Physical", "Cinema"]) {
    const downloaded = calendarEventRow({source: "radarr", releaseType, downloaded: true, value: "Movie"}, "Dec 5");
    const missing = calendarEventRow({source: "radarr", releaseType, downloaded: false, value: "Movie"}, "Dec 5");
    for (const row of [downloaded, missing]) {
      assert.equal(row.children[0].className.split(" ")[0], "calendar-event-downloaded");
      assert.equal(row.children[3].className, "calendar-event-release-type");
      assert.equal(row.children[3].textContent, releaseType);
    }
    assert.equal(downloaded.children[0].attributes["aria-label"], "Downloaded");
    assert.match(missing.children[0].className, /calendar-event-downloaded-placeholder/);
    assert.equal(missing.children[0].attributes["aria-hidden"], "true");
  }
  const sonarr = calendarEventRow({source: "sonarr", value: "Episode"}, "Dec 5");
  assert.equal(sonarr.children.length, 2);
  const noReleaseType = calendarEventRow({source: "radarr", value: "Movie"}, "Dec 5");
  assert.equal(noReleaseType.children.length, 2);
});

test("Tracearr shows no empty-state text while preserving errors and summaries", () => {
  const { renderWidgetValues } = renderers();
  const target = new Element();
  target.dataset.widgetType = "tracearr";
  renderWidgetValues(target, {layout: "tracearr-streams"});
  assert.equal(target.textContent, "");
  assert.equal(target.childElementCount, 0);
  renderWidgetValues(target, {layout: "tracearr-streams", error: "Connection failed"});
  assert.equal(target.children[0].textContent, "Connection failed");
  renderWidgetValues(target, {layout: "tracearr-streams", fields: [{label: "Streams", value: "0"}]});
  assert.equal(target.children[0].children[1].textContent, "0");
  target.dataset.widgetType = "other";
  renderWidgetValues(target, {});
  assert.equal(target.textContent, "No fields configured.");
});

test("header actions open settings and add dialogs and close the menu", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf('$("#settings-button").onclick');
  const end = source.indexOf("async function openSettings()", start);
  const addStart = source.indexOf('$("#add-button").onclick');
  const addEnd = source.indexOf('$("#add-bookmark-choice").onclick', addStart);
  assert.ok(start >= 0 && end > start && addStart >= 0 && addEnd > addStart);

  const elements = Object.fromEntries([
    "#settings-button", "#mobile-actions-button", ".actions",
    "#add-button", "#add-menu-button", "#sections-toggle-button", "#sections-menu-button",
    "#settings-dialog", "#add-menu-dialog", "#add-bookmark-choice", "#add-folder-choice", "#add-section-choice", "#add-shortcut-choice",
  ].map(selector => [selector, new Element()]));
  const openClasses = new Set();
  elements[".actions"].classList = {
    toggle(name) {
      if (openClasses.has(name)) { openClasses.delete(name); return false; }
      openClasses.add(name);
      return true;
    },
    remove(name) { openClasses.delete(name); },
  };
  const actionButtons = [elements["#add-menu-button"], elements["#settings-button"]];
  elements[".actions"].querySelectorAll = () => actionButtons;
  for (const button of actionButtons) button.addEventListener = (_, handler) => { button.closeMenu = handler; };
  let documentClick;
  let settingsOpened = 0;
  let addOpened = 0;
  let page = 0;
  elements["#settings-dialog"].showModal = () => { settingsOpened++; };
  elements["#add-menu-dialog"].showModal = () => { addOpened++; };
  const context = {
    $: selector => elements[selector],
    document: { addEventListener: (_, handler) => { documentClick = handler; } },
    openSettings: async () => {},
    toggleAllWidgetSections: () => {},
    selectedWidgetPage: () => page, DOCKER_WIDGET_PAGE: 5,
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end) + source.slice(addStart, addEnd), context);

  const toggle = () => elements["#mobile-actions-button"].onclick({ stopPropagation() {} });
  toggle();
  assert.equal(elements["#mobile-actions-button"].attributes["aria-expanded"], "true");
  await elements["#settings-button"].onclick();
  elements["#settings-button"].closeMenu();
  assert.equal(settingsOpened, 1);
  assert.equal(elements["#mobile-actions-button"].attributes["aria-expanded"], "false");
  elements["#add-button"].onclick();
  toggle();
  elements["#add-menu-button"].onclick();
  elements["#add-menu-button"].closeMenu();
  assert.equal(addOpened, 2);
  assert.equal(elements["#add-bookmark-choice"].hidden, false);
  page = 2;
  elements["#add-button"].onclick();
  assert.equal(elements["#add-bookmark-choice"].hidden, true);
  assert.equal(elements["#add-folder-choice"].hidden, true);
  assert(!elements["#add-section-choice"].hidden);
  page = 5;
  elements["#add-menu-button"].onclick();
  assert(!elements["#add-section-choice"].hidden);
  assert(!elements["#add-shortcut-choice"].hidden);
  assert.equal(openClasses.has("is-open"), false);
  toggle();
  documentClick({ target: { closest: () => null } });
  assert.equal(elements["#mobile-actions-button"].attributes["aria-expanded"], "false");
});

test("clicking page content clears search while clicks in search controls preserve it", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const start = source.indexOf('document.addEventListener("click", event => {\n  $("#context-menu")');
  const end = source.indexOf('\ndocument.addEventListener("keydown", event => {', start);
  assert.ok(start >= 0 && end > start);
  const elements = Object.fromEntries(
    ["#context-menu", "#bookmark-area-context-menu", "#widget-context-menu", "#search"].map(selector => [selector, new Element()]),
  );
  const timers = [];
  let documentClick;
  let renders = 0;
  class ClickTarget extends Element {
    constructor(matches) { super(); this.matches = matches; }
    closest(selector) { return selector.includes(this.matches) ? this : null; }
  }
  const context = {
    Element: ClickTarget,
    $: selector => elements[selector],
    document: { addEventListener: (_, handler) => { documentClick = handler; } },
    window: { setTimeout: callback => timers.push(callback) },
    renderSearch: () => { renders++; },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);

  elements["#search"].value = "query";
  documentClick({target: new ClickTarget("body")});
  assert.equal(elements["#search"].value, "");
  assert.equal(renders, 0);
  timers.shift()();
  assert.equal(renders, 1);

  elements["#search"].value = "keep";
  documentClick({target: new ClickTarget("button"), composedPath: () => [new ClickTarget("#search-results")]});
  assert.equal(elements["#search"].value, "keep");
  documentClick({target: new ClickTarget("#search")});
  assert.equal(elements["#search"].value, "keep");
  assert.equal(timers.length, 0);
});

test("closing redeploy progress leaves service and stack jobs running", async () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "docker.js"), "utf8");
  const start = source.indexOf("function showDockerRedeployProgress(");
  const end = source.indexOf("\nconst dockerShellPicker", start);
  const elements = new Map();
  const select = selector => {
    if (!elements.has(selector)) elements.set(selector, new Element());
    return elements.get(selector);
  };
  const dialog = select("#docker-redeploy-dialog");
  dialog.showModal = () => { dialog.open = true; };
  const log = select("#docker-redeploy-log");
  log.scrollHeight = log.scrollTop = log.clientHeight = 0;
  const requests = [];
  const timers = [];
  const context = {
    $: select,
    confirm: () => true,
    dockerActionMessage: "",
    dockerPendingActions: new Map(),
    dockerProjectKey: container => container.project,
    refreshDockerPage() {},
    setTimeout: callback => timers.push(callback),
    async api(path, options) {
      requests.push(path);
      return options?.method === "POST" ?
        { id: "42", state: "running", progress: ["Checking existing mounts…"] } :
        { id: "42", state: "completed", progress: ["Recreating containers…"] };
    },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(start, end), context);

  const container = { id: "container", name: "demo-web", project: "demo", service: "web" };
  for (const action of ["redeploy", "redeploy-stack"]) {
    const operation = context.performDockerAction(container, action);
    await new Promise(setImmediate);
    assert.equal(dialog.open, true);
    assert.equal(log.textContent, "Checking existing mounts…");
    assert.equal(select("#docker-redeploy-title").textContent,
      action === "redeploy" ? "Redeploy demo/web" : "Redeploy demo");

    dialog.open = false;
    timers.shift()();
    await operation;

    assert.equal(dialog.open, false);
    assert.equal(log.textContent, "Checking existing mounts…");
    assert.deepEqual(requests.splice(0), [
      "/api/docker/containers/container/" + action,
      "/api/docker/jobs/42",
    ]);
    assert.equal(context.dockerPendingActions.size, 0);
    assert.match(select("#docker-status").textContent, /Operation completed/);
  }
});

test("search and dashboard share one widget request and refresh timer", async () => {
  const {context, requests, timers} = widgetLoadingContext();
  const widget = context.widgets[0];
  const dashboard = Object.assign(new Element(), {isConnected: true});
  const result = Object.assign(new Element(), {isConnected: true});
  result.dataset.searchResult = "true";
  const request = context.loadWidgetData(widget, dashboard);
  context.scheduleWidgetRefresh(widget, dashboard);
  await context.loadWidgetData(widget, result);
  context.scheduleWidgetRefresh(widget, result);
  assert.equal(requests.length, 1);
  assert.equal(timers.size, 1);
  requests[0].resolve({value: "shared"});
  await request;
  assert.equal(result.textContent, "shared");
  assert.equal(dashboard.textContent, "shared");
  result.isConnected = false;
  const refresh = [...timers.values()][0].callback();
  requests[1].resolve({value: "refreshed"});
  await refresh;
  assert.equal(dashboard.textContent, "refreshed");
  assert.equal(result.textContent, "shared");
});

function searchContext() {
  const elements = new Map();
  class SearchElement extends Element {
    hidePopover() {}
    replaceChildren(fragment) {
      super.replaceChildren();
      if (fragment) this.append(...fragment.children);
    }
    prepend(item) { this.children.unshift(item); }
    append(...items) {
      for (const item of items) {
        if (item instanceof SearchElement) item.remove = () => this.children.splice(this.children.indexOf(item), 1);
      }
      super.append(...items);
    }
    elements = {shell: {}};
    querySelectorAll() { return []; }
    getBoundingClientRect() { return {bottom: 60}; }
    matches() { return false; }
    contains() { return false; }
    focus() { this.focused = true; }
  }
  function select(selector) {
    if (selector === "#search-site-row .search-site-button") return null;
    if (selector === "#search-results .search-docker" || selector === ".search-docker" || selector === ".search-empty") {
      return select("#search-results").children.find(item => "." + item.className === selector.split(" ").pop());
    }
    if (!elements.has(selector)) elements.set(selector, new SearchElement());
    return elements.get(selector);
  }
  class Observer { observe() {} unobserve() {} disconnect() {} }
  const context = {
    URL, Element: SearchElement, ResizeObserver: Observer, IntersectionObserver: Observer, setInterval() {},
    window: {matchMedia: () => new SearchElement(), addEventListener() {}, setTimeout() {}},
    document: Object.assign(new SearchElement(), {
      createDocumentFragment: () => new SearchElement(),
      querySelector: select, createElement: () => new SearchElement(), createElementNS: () => new SearchElement(),
      visibilityState: "visible", hasFocus: () => true,
    }),
  };
  vm.createContext(context);
  const run = source => vm.runInContext(source, context);
  const html = fs.readFileSync(path.join(__dirname, "templates/index.html"), "utf8");
  for (const [, file] of html.matchAll(/src="\/static\/(app|search|docker)\.js/g)) {
    run(fs.readFileSync(path.join(__dirname, "static", file + ".js"), "utf8"));
  }
  const input = select("#search");
  const panel = select("#search-results");
  const type = value => { input.value = value; input.oninput(); };
  return {run, select, input, panel, type};
}

test("search arrows follow visual rows, including wrapped sites and incomplete results", () => {
  const {panel, select, input} = searchContext();
  const sites = select("#search-site-row");
  let focused;
  function target(left, top) {
    return {
      getClientRects: () => [1],
      getBoundingClientRect: () => ({left, top, width:30, height:30}),
      focus() { focused = this; },
    };
  }
  const a = target(0, 0), b = target(50, 0), c = target(0, 40);
  const d = target(0, 10), e = target(50, 10), f = target(0, 60), g = target(50, 60);
  const last = target(0, 110);
  sites.querySelectorAll = () => [a, b, c];
  panel.querySelectorAll = () => [d, e, f, g, last];
  function move(target, key, expected) {
    focused = target;
    panel.onkeydown({target, key, preventDefault() {}});
    assert.equal(focused, expected);
  }
  move(b, "ArrowRight", b);
  move(b, "ArrowDown", c);
  move(c, "ArrowDown", d);
  move(d, "ArrowRight", e);
  move(e, "ArrowDown", g);
  move(g, "ArrowDown", last);
  move(last, "ArrowDown", last);
  move(g, "ArrowLeft", f);
  move(f, "ArrowUp", d);
  move(d, "ArrowUp", c);
  sites.onkeydown({target:a, key:"ArrowUp", preventDefault() {}});
  assert.equal(input.focused, true);
});

test("search links clear results unless Ctrl is held or navigation was canceled", () => {
  const {run, type, input, panel, select} = searchContext();
  run(`
    window.open = () => {};
    searchSites = [{enabled:true, url:"https://example.test/?q=%s"}];
    nodes = [{kind:"bookmark", id:1, parentId:null, name:"Page", url:"https://example.test"}];
    rebuildSearchIndex();
  `);
  type("page");
  const target = {closest: selector => selector === "a[href]" && panel.children[2].children[0]};
  panel.onclick({target, ctrlKey:true});
  panel.onclick({target, defaultPrevented:true});
  assert.equal(input.value, "page");
  panel.onclick({target});
  assert.equal(input.value, "");
  assert.equal(panel.hidden, true);

  type("page");
  const site = select("#search-site-row").children[0];
  site.onclick({ctrlKey:true});
  assert.equal(input.value, "page");
  site.onclick({});
  assert.equal(input.value, "");
  assert.equal(panel.hidden, true);
});

test("global results preserve the tree, show paths and include enabled pages and collapsed sections", () => {
  const {run, select, panel, type, input} = searchContext();
  run(`
    settings = {widget_pages: "1"};
    nodes = [{kind:"folder", id:1, parentId:null, name:"Home"}, {kind:"folder", id:2, parentId:1, name:"Tools"},
      {kind:"bookmark", parentId:2, id:3, name:"Media", url:"https://example.test"}];
    widgets = [{type:"section", name:"Media", collapsed:true, id:"s", page:1},
      {type:"shortcut", name:"Media", sectionId:"s", page:1, id:"a", href:"https://example.test"},
      {type:"sonarr", name:"Media", page:0, id:"b"}, {type:"sonarr", name:"Media", page:2, id:"c"},
      {type:"sonarr", name:"Media", page:5, id:"d"}];
    rebuildSearchIndex();
  `);
  select("#bookmark-list").append("unchanged");
  type(" MeDia ");
  assert.equal(panel.hidden, false);
  assert.deepEqual(panel.children.filter(e => e.className === "").map(e => e.textContent),
    ["Shortcuts (1)", "Widgets (1)", "Bookmarks (1)"]);
  assert.equal(panel.children[4], select(".search-docker"));
  const link = panel.children[6].children[0];
  assert.equal(link.children[2].children[0].textContent, "Home / Tools");
  assert.equal(link.target, "_blank");
  assert.equal(panel.children[1].children[0].draggable, false);
  assert.equal(panel.children[3].children[0].dataset.widgetId, "b");
  panel.querySelectorAll = () => [link];
  link.getClientRects = () => [1];
  input.onkeydown({key:"ArrowDown", preventDefault() {}});
  assert.equal(link.focused, true);
  type("sonarr");
  assert.equal(panel.children[0].textContent, "Widgets (1)");
  for (const query of ["Tools", "HOME"]) {
    type(query);
    assert.equal(panel.children[1].textContent, "Bookmarks (1)");
    assert.equal(panel.children[2].children[0].href, "https://example.test");
  }
  run(`widgets[0].name = "Library";
    widgets[2].sectionId = "s";
    widgets[2].page = 1;
    rebuildSearchIndex();`);
  type("LIBR");
  assert.equal(panel.children[0].textContent, "Shortcuts (1)");
  assert.equal(panel.children[2].textContent, "Widgets (1)");
  assert.equal(panel.children[3].children[0].dataset.widgetId, "b");
  type("missing");
  assert.equal(select(".search-empty").hidden, false);
  type(" ");
  assert.equal(panel.hidden, true);
  assert.deepEqual(select("#bookmark-list").children, ["unchanged"]);
});

test("Docker inventory warms once, shares requests and lists matching stack members directly", async () => {
  const {run, select, type} = searchContext();
  select("#docker-page").hidden = true;
  select("#search-results").hidden = true;
  run('let calls = 0, resolveInventory; api = () => { calls++; return new Promise(resolve => resolveInventory = resolve); };');
  await run("refreshDockerPage()");
  assert.equal(run("calls"), 0);
  const pending = run('settings.docker_enabled = "true"; refreshDockerPage()');
  type("demo");
  type("dem");
  assert.equal(run("calls"), 1);
  run('resolveInventory([{name:"demo-web",project:"demo"}, {name:"db",project:"demo"}, {name:"demo-alone"}])');
  await pending;
  type("demo");
  assert.equal(select("#docker-page").hidden, true);
  const [stack, standalone] = select("#docker-containers").children;
  assert.equal(stack.dataset.project, "demo");
  assert.equal(standalone.children[0].textContent, "Standalone containers");
  const area = select(".search-docker");
  assert.equal(area.children[0].textContent, "Containers (3)");
  assert.equal(area.children[1].children.length, 3);
  assert.equal(area.children[1].children[0].children[2].children.length, 6);
  type("web");
  assert.equal(select(".search-docker").children[0].textContent, "Containers (1)");
  assert.equal(run("calls"), 1);
});

test("broad bookmark searches render ordered batches and retain complete paths", () => {
  const {run, type, panel} = searchContext();
  run(`
    nodes = [{kind:"folder", id:1, parentId:null, name:"Root".repeat(100)},
      ...Array.from({length:1001}, (_, i) => ({kind:"bookmark", parentId:1, id:i+2, name:"Page " + i}))];
    rebuildSearchIndex();
  `);
  type("page");
  const list = panel.children[2];
  assert.equal(panel.children[1].textContent, "Bookmarks (1001)");
  assert.equal(list.children.length, 101);
  list.children[100].onclick();
  assert.equal(list.children[100].title, "Page 100 — " + "Root".repeat(100));
  assert.equal(list.children.length, 201);
  const css = fs.readFileSync(path.join(__dirname, "static/app.css"), "utf8");
  assert.match(css, /\.search-path \{[^}]*text-overflow: ellipsis/);
  assert.match(css, /\.search-path \{[^}]*direction: rtl/);
});

test("Docker errors leave matching bookmarks accessible", async () => {
  const {run, type, panel, select} = searchContext();
  select("#docker-page").hidden = true;
  run(`
    nodes = [{kind:"bookmark", id:1, parentId:null, name:"Page"}];
    rebuildSearchIndex();
    settings.docker_enabled = "true";
    api = async () => { throw new Error("Docker unavailable"); };
  `);
  type("page");
  await new Promise(setImmediate);
  assert.equal(panel.children[1].textContent, "Bookmarks (1)");
  assert.equal(select(".search-docker").children[0].textContent, "Docker unavailable");
});

test("Docker logs use the saved count and Apply updates only that setting before reloading", async () => {
  const {run, select} = searchContext();
  const dialog = select("#docker-log-dialog");
  dialog.showModal = () => { dialog.open = true; };
  const count = select("#docker-log-count");
  const content = select("#docker-log-content");
  await run(`
    settings = {docker_log_lines: "50"};
    const logCalls = [];
    api = async (url, options) => {
      logCalls.push(url);
      if (options) return JSON.parse(options.body);
      return {logs: "<tag>\\r\\n\\r\\nlast\\n"};
    };
    showDockerLogs({id:"abc", name:"Example"});
  `);
  assert.equal(count.value, "50");
  assert.deepEqual(content.children.map(row => row.children[0].children.join("")), ["<tag>", "", "last"]);
  count.valueAsNumber = 250;
  await select("#docker-log-form").onsubmit({preventDefault() {}});
  assert.equal(select("#docker-log-lines").value, "250");
  assert.equal(run("dockerSettingsPayload().docker_log_lines"), "250");
  assert.equal(run("settings.docker_log_lines"), "250");
  assert.deepEqual([...run("logCalls")], ["/api/docker/containers/abc/logs", "/api/settings", "/api/docker/containers/abc/logs"]);
});

test("stock table keeps column order and colors only nonzero percentages when enabled", () => {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const context = {document: {createElement: () => new Element()}};
  vm.runInNewContext(source.slice(source.indexOf("function renderStockTable("), source.indexOf("function renderWidgetValues(")), context);
  for (const colorPercent of [true, false]) {
    const target = new Element();
    const headers = ["Symbol", "Day %", "Change"];
    context.renderStockTable(target, {headers, colorPercent, rows: [["ABC", "-3.00%", "-2.00"], ["DEF", "+1.25%", "+2.00"], ["XYZ", "+0.00%", "0.00"]]});
    const [head, body] = target.children[0].children;
    assert.deepEqual(head.children[0].children.map(cell => cell.textContent), headers);
    assert.deepEqual(body.children.map(row => row.children[1].className || ""),
      [colorPercent ? "stock-loss" : "", colorPercent ? "stock-gain" : "", ""]);
  }
});

test("widget health prioritizes Docker, respects unhealthy-only and tolerates missing data", () => {
  const {run} = searchContext();
  run(`
    settings = {docker_enabled: "true", widget_health: "true", widget_unhealthy_only: "true"};
    const sample = {name: "media", state: "running", status: "Up (healthy)"};
    dockerInventory = [sample];
    const label = document.createElement("span");
    label.healthWidget = {id:"test", healthContainer:"media"};
    const health = () => {updateWidgetHealth(label); return label.hidden ? "" : label.textContent};
    widgetDataCache.set(widgetCacheKey(label.healthWidget), {data:{health:"Stopped"}});
  `);
  assert.equal(run("health()"), "");
  assert.equal(run('sample.status = "Up (unhealthy)"; health()'), "Unhealthy");
  assert.equal(run('sample.status = "Up"; settings.widget_unhealthy_only = "false"; health()'), "Running");
  assert.equal(run('sample.state = "exited"; health()'), "Stopped");
  assert.equal(run('dockerInventory = []; health()'), "Stopped");
  assert.equal(run('label.failed = true; health()'), "Unknown");
  assert.equal(run('widgetDataCache.clear(); label.healthWidget.healthContainer = ""; health()'), "");
});

test("Docker totals include running samples only and highlight strictly above 50%", () => {
  const {run, select} = searchContext();
  run(`
    const samples = [{name:"one", state:"running", hostCPUs:4, cpu:"50%", cpuPercent:50, memory:"1 GiB",memoryBytes:1073741824,memoryPercent:50.01},
      {name:"two", state:"exited",cpuPercent:23},{name:"three",state:"running",cpuPercent:101.2}];
    settings.docker_high_usage = "true";
  `);
  assert.equal(run("dockerTotals(samples).count"), "2/3");
  assert.equal(run("dockerTotals(samples).usage"), "CPU 37.8% · RAM 1 GiB*");
  assert.equal(run('dockerTotals([{state:"running",hostCPUs:4,cpuPercent:401}]).cpu'), "100%");
  assert.equal(run('dockerTotals([{state:"running",cpuPercent:20}]).cpu'), "—");
  assert.equal(run('dockerTotals([]).cpu'), "0%");
  const metrics = run("dockerContainerRow(samples[0]).children[1].children[0].children");
  assert.ok(!metrics[0].className);
  assert.equal(metrics[2].className, "docker-high");
  run("renderDockerContainers(samples)");
  assert.equal(select("#docker-containers").children.length, 1);
  run('settings.docker_grand_totals = "true"; renderDockerContainers(samples)');
  assert.match(select("#docker-containers").children[0].textContent, /Running 2\/3/);
});

test("Docker log parsing recognizes levels, malformed JSON, ANSI, keywords and filters", () => {
  const {run, select} = searchContext();
  run(`
    settings = {docker_log_keywords:JSON.stringify([{text:"a+b",color:"#123abc"}])};
    $("#log-highlight").checked = true;
    logFollow.checked = true;
    logEntries = ['2026-12-16T12:00:00Z {"level":"WARN","message":"<script>"}',
      'panic a+b', '{bad json', 'ERR failed', 'information'].map(parseLog);
    renderLogs();
  `);
  assert.equal(run('logEntries.map(e => e.level).join(",")'), "Warning,Fatal,Other,Error,Other");
  assert.equal(run('logEntries[0].json.message'), "<script>");
  assert.equal(run('logContent.children[1].children[0].children.at(-1).style.color'), "#123abc");
  assert.equal(run('parseLog("\\x1b[31mERROR\\x1b[0m",0).plain'), "ERROR");
  assert.equal(run('const ansi = {}; applyAnsi(ansi,"\\x1b[44;31m"); ansi.backgroundColor'), "#2472c8");
  run('logFilters.add("Error"); renderLogs()');
  assert.equal(select("#docker-log-content").children[0].dataset.number, 4);
  run('logFind.value = "fail"; renderLogs()');
  assert.equal(select("#log-matches").textContent, "1/1");
  assert.equal(run('Array.from({length:10000}, (_, i) => parseLog("Info " + i, i)).at(-1).number'), 10000);
});

test("widget health automatically follows a unique name unless explicitly overridden", () => {
  const {run} = searchContext();
  run(`
    settings = {docker_enabled:"true", widget_health:"true"};
    const widget = {id:"media", name:" Plex "};
    const label = document.createElement("span");
    label.healthWidget = widget;
    const readHealth = () => {updateWidgetHealth(label); return label.hidden ? "" : label.textContent;};
    dockerInventory = [{name:"plex", state:"running",status:"Up (healthy)"}, {name:"backup",state:"exited"}];
  `);
  assert.equal(run("readHealth()"), "Healthy");
  assert.equal(run('widget.healthContainer = "backup"; readHealth()'), "Stopped");
  assert.equal(run('widget.healthContainer = "missing"; readHealth()'), "Unknown");
  assert.equal(run('widget.healthContainer = ""; widget.healthServiceOnly = true; readHealth()'), "");
  assert.equal(run('widget.healthServiceOnly = false; widget.name = "Backup"; readHealth()'), "Stopped");
  assert.equal(run('dockerInventory.push({name:"BACKUP",state:"running"}); readHealth()'), "");
  assert.equal(run('widget.name = "Plex"; settings.docker_enabled = "false"; readHealth()'), "");
});

test("host widgets show a percentage bar even without selected fields", () => {
  const {renderWidgetValues} = renderers();
  for (const [type, usagePercent] of [["cpu", 0], ["memory", 72.5]]) {
    const target = new Element();
    target.dataset.widgetType = type;
    renderWidgetValues(target, {usagePercent});
    const [bar, label] = target.children[0].children;
    assert.equal(bar.max, 100);
    assert.equal(bar.value, usagePercent);
    assert.equal(label.textContent, `${usagePercent}%`);
  }
});

test("Docker toggles both widget columns and stacks together without changing Home", async () => {
  const app = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const docker = fs.readFileSync(path.join(__dirname, "static", "docker.js"), "utf8");
  const menu = new Element();
  const groups = [{dataset: {project: "api"}, open: false}];
  const elements = {
    "#sections-menu-button": menu, "#sections-toggle-button": new Element(),
    "#docker-page": {hidden: false}, "#docker-containers": {querySelectorAll: () => groups},
  };
  const context = {
    $: selector => elements[selector], DOCKER_WIDGET_PAGE: 5, activeWidgetPage: 0,
    settings: {toggle_bookmark_folders: "true"}, nodes: [{kind: "folder", id: 1}],
    expandedFolders: new Set([1]), dockerExpandedProjects: new Set(),
    collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
    widgets: [
      {id: "left", page: 5, type: "section", side: "left", collapsed: true},
      {id: "right", page: 5, type: "section", side: "right", collapsed: true},
      {id: "home", page: 0, type: "section", collapsed: false},
    ],
    updateWidget: async section => Object.assign(context.widgets.find(w => w.id === section.id), section),
    render: () => context.renderSectionToggle(context.selectedWidgetPage()),
    alert: message => { throw new Error(message); },
  };
  vm.createContext(context);
  vm.runInContext([
    app.slice(app.indexOf("function selectedWidgetPage("), app.indexOf("function setActiveWidgetPage(")),
    app.slice(app.indexOf("function renderSectionToggle("), app.indexOf("function renderWidgetColumn(")),
    app.slice(app.indexOf("function togglePageSections("), app.indexOf("function openAddMenu(")),
    docker.slice(docker.indexOf("function dockerStackGroups("), docker.indexOf("function dockerControlsActive(")),
  ].join("\n"), context);
  context.render();
  assert.equal(menu.textContent, "Expand");
  await context.togglePageSections();
  assert.deepEqual(context.widgets.map(w => w.collapsed), [false, false, false]);
  assert.equal(groups[0].open, true);
  assert.equal(context.dockerExpandedProjects.has("api"), true);
  assert.equal(menu.textContent, "Collapse");
  await context.togglePageSections();
  assert.deepEqual(context.widgets.map(w => w.collapsed), [true, true, false]);
  assert.equal(groups[0].open, false);
  assert.equal(context.dockerExpandedProjects.size, 0);
  assert.equal(context.expandedFolders.has(1), true);
  groups.length = 0;
  context.updateDockerStackToggle();
  assert.equal(menu.disabled, false);
  await context.togglePageSections();
  assert.deepEqual(context.widgets.map(w => w.collapsed), [false, false, false]);
  context.widgets = [];
  context.updateDockerStackToggle();
  assert.equal(menu.disabled, true);
  groups.push({dataset: {project: "db"}, open: false});
  context.updateDockerStackToggle();
  assert.equal(menu.textContent, "Expand");
  await context.togglePageSections();
  assert.equal(groups[0].open, true);
  groups[0].open = false;
  context.updateDockerStackToggle();
  assert.equal(menu.textContent, "Expand");
  elements["#docker-page"].hidden = true;
  context.render();
  context.updateDockerStackToggle();
  assert.equal(menu.textContent, "Collapse");
});
