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
  closest() { return null; }
  get childElementCount() { return this.children.length; }
}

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
    "#add-button", "#add-menu-button", "#settings-dialog", "#add-menu-dialog",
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
