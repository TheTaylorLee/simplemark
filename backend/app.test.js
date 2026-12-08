const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

class Element {
  constructor() {
    this.children = [];
    this.dataset = {};
    this.style = { setProperty() {} };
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

function widgetLoadingContext() {
  const source = fs.readFileSync(path.join(__dirname, "static", "app.js"), "utf8");
  const navigationStart = source.indexOf("function setActiveWidgetPage(");
  const navigationEnd = source.indexOf("\nfunction ", navigationStart + 1);
  const cacheStart = source.indexOf("const widgetDataCache =");
  const cacheEnd = source.indexOf("\nconst STREAM_STATE_ICONS", cacheStart);
  assert.ok(navigationStart >= 0 && navigationEnd > navigationStart && cacheStart >= 0 && cacheEnd > cacheStart);
  const requests = [];
  const context = {
    widgets: [{id: "home", type: "sonarr", page: 0}, {id: "page", type: "radarr", page: 1}],
    activeWidgetPage: 0,
    document: {createElement: () => new Element()},
    window: {setTimeout() {}},
    api: path => new Promise((resolve, reject) => requests.push({path, resolve, reject})),
    renderWidgetValues: (target, data) => {
      target.replaceChildren();
      target.textContent = data.value;
    },
  };
  vm.createContext(context);
  vm.runInContext(source.slice(navigationStart, navigationEnd) + source.slice(cacheStart, cacheEnd), context);
  return {context, requests};
}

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
    activeWidgetPage: 0, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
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
  assert.equal(elements["#sections-menu-button"].textContent, "Collapse all sections");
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
    activeWidgetPage: 0, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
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
    activeWidgetPage: 0, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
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
    activeWidgetPage: 0, collapseAllSectionsNextByPage: new Map(), updatingAllSections: false,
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
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  await context.renderWidgetSection(context.widgets[0], context.widgets).children[0].children[0].onclick();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  await context.renderWidgetSection(context.widgets[1], context.widgets).children[0].children[0].onclick();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  await context.renderWidgetSection(context.widgets[0], context.widgets).children[0].children[0].onclick();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Collapse all sections");
  await context.renderWidgetSection(context.widgets[1], context.widgets).children[0].children[0].onclick();
  assert.equal(elements["#sections-toggle-button"].attributes["aria-label"], "Expand all sections");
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
    "#widget-section-remove-icon-label", "#widget-section-width", "#widget-section-collapsed",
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
    $: selector => elements[selector], widgets: [], editingSectionId: null, activeWidgetPage: 0,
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
    "#settings-dialog", "#add-menu-dialog",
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
  elements["#settings-dialog"].showModal = () => { settingsOpened++; };
  elements["#add-menu-dialog"].showModal = () => { addOpened++; };
  const context = {
    $: selector => elements[selector],
    document: { addEventListener: (_, handler) => { documentClick = handler; } },
    openSettings: async () => {},
    toggleAllWidgetSections: () => {},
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
    ["#context-menu", "#widget-context-menu", "#search"].map(selector => [selector, new Element()]),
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
    render: () => { renders++; },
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
  documentClick({target: new ClickTarget("#search")});
  assert.equal(elements["#search"].value, "keep");
  assert.equal(timers.length, 0);
});
