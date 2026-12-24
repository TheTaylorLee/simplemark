let nodes = [];
let settings = {};
let searchSites = [];
let widgets = [];
let widgetCatalog = [];
let contextNodeId = null;
let editingNodeId = null;
let editingKind = "bookmark";
let editingWidgetId = null;
let editingWidgetType = "";
let cloningWidget = null;
let activeWidgetPage = 0;
const DOCKER_WIDGET_PAGE = 5;
let pendingWidgetPage = 0;
let pendingWidgetSide = "left";
let initialFolderExpansionSet = false;
const expandedFolders = new Set();
const BUILTIN_ICON_URL = document.querySelector("#page-icon").href;
let draggedWidgetId = null;
let editingSectionId = null;
let cloningSection = null;
let pendingSectionPage = 0;
let pendingSectionSide = "left";
let deletingSectionId = null;
const collapseAllSectionsNextByPage = new Map();
let updatingAllSections = false;
const stackedDashboard = window.matchMedia("(max-width: 1200px)");

const $ = (selector) => document.querySelector(selector);

document.addEventListener("drop", () => document.body.classList.remove("widget-dragging"), true);
document.addEventListener("dragend", () => document.body.classList.remove("widget-dragging"), true);

async function apiResponse(path, options = {}) {
  const response = await fetch(path, options);
  if (response.status === 401) {
    window.location.replace("/login");
    throw new Error("Please sign in again.");
  }
  if (!response.ok) throw new Error(await response.text());
  return response;
}

async function api(path, options = {}) {
  const response = await apiResponse(path, options);
  return response.status === 204 ? null : response.json();
}

async function load() {
  [nodes, settings, widgets, widgetCatalog] = await Promise.all([
    api("/api/nodes"), api("/api/settings"), api("/api/widgets"), api("/api/widgets/catalog"),
  ]);
  renderWidgetTypeOptions();
  searchSites = parseSearchSites(settings.search_sites);
  if (activeWidgetPage > Number(settings.widget_pages || 0)) activeWidgetPage = 0;
  setInitialFolderExpansion();
  applySettings();
  render();
}

const appearancePresets = {
  glass: {glass_color: "#1f2937", glass_opacity: 55, glass_blur: 16, appearance_accent: "#93c5fd", appearance_radius: 16, appearance_depth: 50},
  material: {glass_color: "#24283d", glass_opacity: 92, glass_blur: 0, appearance_accent: "#c4b5fd", appearance_radius: 20, appearance_depth: 75},
  minimal: {glass_color: "#202727", glass_opacity: 90, glass_blur: 0, appearance_accent: "#8bd5bd", appearance_radius: 4, appearance_depth: 0},
};

const appearanceControls = {
  glass_color: "glass-color", glass_opacity: "glass-opacity", glass_blur: "glass-blur",
  appearance_accent: "appearance-accent", appearance_radius: "appearance-radius", appearance_depth: "appearance-depth",
};

function appearanceTheme() {
  return settings.appearance_theme || (settings.glass_enabled === "true" ? "glass" : "none");
}

function appearanceValues(theme, values) {
  const defaults = appearancePresets[theme] || appearancePresets.glass;
  return Object.fromEntries(Object.keys(appearanceControls).map(key => [key, values[key] ?? defaults[key]]));
}

function applyAppearance(target, theme, values) {
  const appearance = appearanceValues(theme, values);
  target.dataset.appearanceTheme = theme;
  target.style.setProperty("--glass", hexToRgba(appearance.glass_color, Number(appearance.glass_opacity) / 100));
  target.style.setProperty("--glass-blur", `${appearance.glass_blur}px`);
  target.style.setProperty("--appearance-accent", appearance.appearance_accent);
  target.style.setProperty("--appearance-radius", `${appearance.appearance_radius}px`);
  target.style.setProperty("--appearance-depth", String(Number(appearance.appearance_depth) / 100));
}

function tintMonochromeIcons(matrix, color) {
  const hex = /^#[0-9a-f]{6}$/i.test(color) ? color : "#ffffff";
  const channels = [1, 3, 5].map(index => parseInt(hex.slice(index, index + 2), 16) / 255);
  const rows = channels.map(channel => [0.14882, 0.50064, 0.05054, 0, 0.3].map(weight => channel * weight).join(" "));
  matrix.setAttribute("values", [...rows, "0 0 0 1 0"].join(" "));
}

function applySettings() {
  const root = document.documentElement;
  applyAppearance(document.body, appearanceTheme(), settings);
  tintMonochromeIcons($("#folder-monochrome-matrix"), settings.folder_monochrome_color);
  root.style.setProperty("--page-color", settings.background_color || "#111827");
  root.style.setProperty("--secondary-text", settings.bookmark_text_color || "#ffffff");
  root.style.setProperty("--primary-text", settings.folder_text_color || "#ffffff");
  root.style.setProperty("--widget-font-size", `${settings.widget_font_size || 15}px`);
  root.style.setProperty("--background-opacity", String(Number(settings.background_opacity ?? 100) / 100));
  root.style.setProperty("--wallpaper-brightness", String(Number(settings.wallpaper_brightness ?? 100) / 100));
  const useImage = settings.background_mode === "image" && Boolean(settings.background);
  document.body.classList.toggle("custom-background", useImage);
  document.body.classList.toggle("compact-bookmarks", settings.bookmark_spacing === "compact");
  root.style.setProperty("--bookmark-height", String(bookmarkPanelHeight()));
  root.style.setProperty("--bookmark-height-mobile", `${bookmarkPanelHeight() * 0.48}vh`);
  if (useImage) document.body.style.setProperty("--page-image", `url("/backgrounds/${encodeURIComponent(settings.background)}")`);
  $("#page-icon").href = settings.web_icon || BUILTIN_ICON_URL;
  $("#logout-button").hidden = settings.auth_enabled !== "true";
}

function bookmarkPanelHeight() {
  const saved = Number(settings.bookmark_panel_height || 100);
  const height = Number.isFinite(saved) ? Math.min(100, Math.max(30, saved)) : 100;
  return widgets.some(widget => widget.page === 0 && widget.side === "bottom") ? Math.min(height, 80) : height;
}

function parseSearchSites(raw) {
  const parsed = JSON.parse(raw || "[]");
  if (!Array.isArray(parsed) || parsed.some(site => !site || typeof site.url !== "string" ||
      typeof site.enabled !== "boolean" || typeof site.default !== "boolean")) {
    throw new Error("Saved search site settings are invalid.");
  }
  return parsed;
}

function setInitialFolderExpansion() {
  if (initialFolderExpansionSet) return;
  const roots = childrenOf(null);
  if (roots.length === 1 && roots[0].kind === "folder") {
    expandedFolders.add(roots[0].id);
  }
  initialFolderExpansionSet = true;
}

function hexToRgba(hex, opacity) {
  const value = hex.replace("#", "");
  const number = parseInt(value.length === 3 ? value.split("").map(c => c + c).join("") : value, 16);
  const r = (number >> 16) & 255, g = (number >> 8) & 255, b = number & 255;
  return `rgba(${r},${g},${b},${opacity})`;
}

function childrenOf(parentId) {
  return nodes.filter(node => node.parentId === parentId).sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id);
}

function render() {
  rebuildSearchIndex();
  const list = $("#bookmark-list");
  list.innerHTML = "";
  renderSearch();
  if (!nodes.length) {
    list.innerHTML = '<div class="tree-row">No bookmarks yet. Use + to add one.</div>';
  } else {
    for (const node of childrenOf(null)) list.appendChild(renderNode(node, 0));
  }
  renderWidgetPages();
  renderWidgets();
  refreshDockerPage();
}

function renderWidgetPages() {
  const nav = $("#widget-page-nav");
  const home = $("#home-button");
  nav.replaceChildren();
  const pageCount = Math.max(0, Math.min(4, Number(settings.widget_pages || 0)));
  if (activeWidgetPage > pageCount) activeWidgetPage = 0;
  const dockerEnabled = settings.docker_enabled === "true";
  const dockerActive = dockerEnabled && window.location.hash === "#docker";
  $("#docker-button").hidden = !dockerEnabled;
  if (dockerActive) $("#docker-button").setAttribute("aria-current", "page");
  else $("#docker-button").removeAttribute("aria-current");
  const dockerPage = $("#docker-page");
  if (dockerActive && dockerPage.hidden) resetDockerStackState();
  dockerPage.hidden = !dockerActive;
  $("#dashboard-shell").hidden = dockerActive;
  document.body.classList.toggle("docker-active", dockerActive);
  home.hidden = pageCount === 0 && !dockerEnabled;
  nav.hidden = pageCount === 0;
  const isMainPage = activeWidgetPage === 0;
  if (isMainPage && !dockerActive) home.setAttribute("aria-current", "page");
  else home.removeAttribute("aria-current");
  $("#bookmark-panel").hidden = !isMainPage;
  $("#left-widget-panel").hidden = !isMainPage;
  $("#right-widget-panel").hidden = !isMainPage;
  const bookmarkHeight = bookmarkPanelHeight();
  const bottomPanel = $("#bottom-widget-panel");
  bottomPanel.hidden = !isMainPage || bookmarkHeight >= 100;
  const dashboard = $("#dashboard-shell");
  dashboard.classList.toggle("home-bottom-active", isMainPage && bookmarkHeight < 100);
  const bookmarksBelow = settings.bookmark_position === "bottom";
  dashboard.classList.toggle("bookmarks-below", isMainPage && bookmarksBelow);
  const bookmarkRow = bookmarkHeight < 100 ? `${bookmarkHeight}fr` : "1fr";
  const middleRow = bookmarkHeight < 100 ? `${100 - bookmarkHeight}fr` : "0fr";
  dashboard.style.gridTemplateRows = activeWidgetPage > 0 ? "1fr" :
    bookmarksBelow ? `${middleRow} ${bookmarkRow}` : `${bookmarkRow} ${middleRow}`;
  $("#page-widget-panel").hidden = isMainPage;
  dashboard.classList.toggle("widget-page-active", activeWidgetPage > 0);
  syncDashboardPanelOrder();
  if (nav.hidden) return;
  for (let page = 1; page <= pageCount; page += 1) {
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = String(page - 1);
    button.setAttribute("aria-label", `Widget page ${page - 1}`);
    button.setAttribute("aria-current", String(!dockerActive && activeWidgetPage === page));
    button.onclick = () => {
      setActiveWidgetPage(page);
      render();
    };
    bindWidgetPageDropTarget(button, page);
    nav.appendChild(button);
  }
}

function syncDashboardPanelOrder() {
  const dashboard = $("#dashboard-shell");
  const bookmarksBelow = settings.bookmark_position === "bottom";
  const bookmark = $("#bookmark-panel");
  const left = $("#left-widget-panel");
  const right = $("#right-widget-panel");
  const middle = $("#bottom-widget-panel");
  const page = $("#page-widget-panel");
  let panels;
  if (stackedDashboard.matches) {
    panels = bookmarksBelow ? [left, right, middle, bookmark, page] : [bookmark, left, right, middle, page];
  } else {
    panels = bookmarksBelow ? [left, middle, bookmark, right, page] : [left, bookmark, middle, right, page];
  }
  if (panels.some((panel, index) => dashboard.children[index] !== panel)) {
    const focused = document.activeElement;
    const restoreFocus = dashboard.contains(focused);
    dashboard.append(...panels);
    if (restoreFocus) focused.focus({preventScroll: true});
  }
}

stackedDashboard.addEventListener("change", syncDashboardPanelOrder);

function selectedWidgetPage() {
  return $("#docker-page").hidden ? activeWidgetPage : DOCKER_WIDGET_PAGE;
}

function setActiveWidgetPage(page) {
  if (page === DOCKER_WIDGET_PAGE) {
    if (window.location.hash !== "#docker") history.pushState(null, "", "#docker");
  } else {
    if (settings.docker_enabled === "true" && window.location.hash === "#docker") history.pushState(null, "", window.location.pathname + window.location.search);
    activeWidgetPage = page;
  }
  for (const widget of widgets.filter(item => item.page === page)) {
    const cached = widgetDataCache.get(widgetCacheKey(widget));
    if (cached) cached.time = 0;
  }
}

function bindWidgetPageDropTarget(target, page) {
  target.addEventListener("dragover", event => {
    if (!draggedWidgetId) return;
    event.preventDefault();
    target.classList.add("widget-page-drop-target");
  });
  target.addEventListener("dragleave", () => target.classList.remove("widget-page-drop-target"));
  target.addEventListener("drop", async event => {
    event.preventDefault();
    event.stopPropagation();
    target.classList.remove("widget-page-drop-target");
    if (draggedWidgetId) await moveWidgetToPosition(draggedWidgetId, page, 0, page === 0 ? "left" : "");
  });
}

const homeButton = $("#home-button");
bindWidgetPageDropTarget(homeButton, 0);
homeButton.onclick = event => {
  if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || event.button !== 0) return;
  event.preventDefault();
  setActiveWidgetPage(0);
  render();
};

document.addEventListener("keydown", event => {
  if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.repeat) return;
  if (event.target instanceof HTMLElement && event.target.closest("input, textarea, select, [contenteditable='true'], [role='textbox']")) return;
  const match = event.code.match(/^(?:Digit|Numpad)([0-3])$/);
  if (!match && event.code !== "Home") return;
  const page = match ? Number(match[1]) + 1 : 0;
  if (page > Number(settings.widget_pages || 0)) return;
  event.preventDefault();
  setActiveWidgetPage(page);
  render();
});

function widgetSide(widget, index) {
  return widget.side === "left" || widget.side === "right" || widget.side === "bottom"
    ? widget.side : index % 2 === 0 ? "left" : "right";
}

function renderWidgets() {
  const page = selectedWidgetPage();
  const pageWidgets = widgets
    .filter(widget => widget.page === page)
    .sort((a, b) => a.sortOrder - b.sortOrder);
  renderSectionToggle(page);
  const leftList = $("#left-widget-list");
  const rightList = $("#right-widget-list");
  const bottomList = $("#bottom-widget-list");
  const fullList = $("#page-widget-list");
  const dockerLeft = $("#docker-left-widget-list");
  const dockerRight = $("#docker-right-widget-list");
  leftList.replaceChildren();
  rightList.replaceChildren();
  bottomList.replaceChildren();
  fullList.replaceChildren();
  dockerLeft.replaceChildren();
  dockerRight.replaceChildren();

  if (page === 0) {
    renderWidgetColumn(leftList, pageWidgets.filter((widget, index) => widgetSide(widget, index) === "left"), "Left widgets", "left");
    renderWidgetColumn(rightList, pageWidgets.filter((widget, index) => widgetSide(widget, index) === "right"), "Right widgets", "right");
    renderWidgetColumn(bottomList, pageWidgets.filter(widget => widget.side === "bottom"), "Middle widgets", "bottom");
    return;
  }

  if (page === DOCKER_WIDGET_PAGE) {
    const left = pageWidgets.filter(widget => widget.side !== "right");
    const right = pageWidgets.filter(widget => widget.side === "right");
    $("#docker-left-widget-panel").classList.toggle("empty-widget-area", left.length === 0);
    $("#docker-right-widget-panel").classList.toggle("empty-widget-area", right.length === 0);
    renderWidgetColumn(dockerLeft, left, "Left Docker widgets", "left", page);
    renderWidgetColumn(dockerRight, right, "Right Docker widgets", "right", page);
    return;
  }

  const column = document.createElement("div");
  column.className = "widget-column widget-page-grid";
  renderWidgetItems(column, pageWidgets);
  fullList.appendChild(column);
  bindWidgetDropZone(column, page, "");
}

function renderSectionToggle(page = activeWidgetPage) {
  const targets = sectionTargets(page);
  if (!updatingAllSections) rememberUniformSectionState(page, targets);
  const action = (collapseAllSectionsNextByPage.get(page) ?? true) ? "Collapse" : "Expand";
  const includeFolders = bookmarkFoldersIncluded(page);
  const scope = targets.stacks.length ? (targets.sections.length ? "stacks and sections" : "stacks") :
    includeFolders ? "sections and bookmark folders" : "sections";
  const label = `${action} all ${scope}`;
  const disabled = updatingAllSections || targets.empty;
  const button = $("#sections-toggle-button");
  button.setAttribute("aria-label", label);
  button.title = targets.stacks.length ? label : includeFolders ? "Expand/collapse all sections and bookmark folders" : "expand/collapse all sections";
  button.disabled = disabled;
  $("#sections-menu-button").textContent = action;
  $("#sections-menu-button").disabled = disabled;
}

function bookmarkFoldersIncluded(page) {
  return page === 0 && settings.toggle_bookmark_folders === "true";
}

function sectionTargets(page) {
  const sections = widgets.filter(widget => widget.type === "section" && widget.page === page);
  const folders = bookmarkFoldersIncluded(page) ? nodes.filter(node => node.kind === "folder") : [];
  const stacks = page === DOCKER_WIDGET_PAGE ? dockerStackGroups() : [];
  return {sections, folders, stacks, empty: !sections.length && !folders.length && !stacks.length};
}

function rememberUniformSectionState(page, targets = sectionTargets(page)) {
  if (targets.empty) return;
  const {sections, folders, stacks} = targets;
  const open = [
    ...sections.map(section => !section.collapsed),
    ...folders.map(folder => expandedFolders.has(folder.id)),
    ...stacks.map(stack => stack.open),
  ];
  if (open.every(value => value === open[0])) collapseAllSectionsNextByPage.set(page, open[0]);
}

async function toggleAllWidgetSections(page = activeWidgetPage) {
  if (updatingAllSections) return;
  const targets = sectionTargets(page);
  if (targets.empty) return;
  rememberUniformSectionState(page, targets);
  const collapse = collapseAllSectionsNextByPage.get(page) ?? true;
  const {sections, folders} = targets;
  updatingAllSections = true;
  renderSectionToggle(page);
  try {
    for (const section of sections) {
      if (Boolean(section.collapsed) !== collapse) {
        await updateWidget({...section, collapsed: collapse}, false);
      }
    }
    if (page === DOCKER_WIDGET_PAGE) setDockerStacksOpen(!collapse);
    for (const folder of folders) {
      if (collapse) expandedFolders.delete(folder.id);
      else expandedFolders.add(folder.id);
    }
    collapseAllSectionsNextByPage.set(page, !collapse);
  } catch (error) {
    alert(error.message);
  } finally {
    updatingAllSections = false;
    render();
  }
}

function renderWidgetColumn(list, items, label, side, page = 0) {
  const column = document.createElement("div");
  column.className = "widget-column";
  column.dataset.widgetSide = side;
  renderWidgetItems(column, items);
  list.appendChild(column);
  bindWidgetDropZone(column, page, side);
}

function renderWidgetItems(column, items) {
  let sectionGroup = null;
  for (const widget of items.filter(item => !item.sectionId)) {
    if (widget.type === "section") {
      if (!sectionGroup) {
        sectionGroup = document.createElement("div");
        sectionGroup.className = "widget-section-group";
        column.appendChild(sectionGroup);
      }
      sectionGroup.appendChild(renderWidgetSection(widget, items));
    } else {
      sectionGroup = null;
      column.appendChild(renderWidget(widget));
    }
  }
}

function renderWidgetSection(section, items) {
  const wrapper = document.createElement("section");
  wrapper.className = `widget-section widget-width-${section.width || 4}`;
  wrapper.dataset.widgetId = section.id;
  const header = document.createElement("div");
  header.className = "service-widget widget-section-header";
  header.draggable = true;
  const toggle = document.createElement("button");
  toggle.type = "button";
  toggle.className = "widget-section-toggle";
  toggle.setAttribute("aria-expanded", String(!section.collapsed));
  const disclosure = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  disclosure.classList.add("action-icon", "widget-section-disclosure");
  disclosure.setAttribute("viewBox", "0 0 24 24");
  disclosure.setAttribute("aria-hidden", "true");
  disclosure.setAttribute("focusable", "false");
  const chevron = document.createElementNS("http://www.w3.org/2000/svg", "path");
  chevron.setAttribute("d", section.collapsed ? "m9 6 6 6-6 6" : "m6 9 6 6 6-6");
  disclosure.appendChild(chevron);
  toggle.appendChild(disclosure);
  if (section.customIcon || section.icon) {
    const icon = document.createElement(section.customIcon ? "img" : "span");
    icon.className = "widget-section-icon";
    if (section.customIcon) {
      icon.src = `/api/widgets/${encodeURIComponent(section.id)}/icon?v=${encodeURIComponent(section.customIcon)}`;
      icon.alt = "";
    } else {
      icon.textContent = section.icon;
    }
    icon.setAttribute("aria-hidden", "true");
    toggle.appendChild(icon);
  }
  const name = document.createElement("span");
  name.className = "widget-section-name";
  name.textContent = section.name;
  toggle.appendChild(name);
  toggle.onclick = async () => {
    try {
      await updateWidget({...section, collapsed: !section.collapsed}, false);
      rememberUniformSectionState(section.page);
      render();
    } catch (error) {
      alert(error.message);
    }
  };
  header.appendChild(toggle);
  header.addEventListener("contextmenu", event => {
    event.preventDefault();
    event.stopPropagation();
    showWidgetContextMenu(event, [
      {label: "Edit section", run: () => openWidgetSectionDialog(section)},
      {label: "Clone section", run: () => openWidgetSectionDialog(section, section.page, section.side, true)},
      {label: "Delete section", run: () => {
        deletingSectionId = section.id;
        $("#widget-section-delete-message").textContent = `Delete "${section.name}"? Choose whether to keep its items or delete them too.`;
        $("#widget-section-delete-dialog").showModal();
      }},
    ]);
  });
  header.addEventListener("dragstart", event => {
    draggedWidgetId = section.id;
    document.body.classList.add("widget-dragging");
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", section.id);
    header.classList.add("dragging");
  });
  const dropMode = event => {
    const bounds = header.getBoundingClientRect();
    const fraction = (event.clientY - bounds.top) / bounds.height;
    if (fraction < 0.25) return "before";
    if (fraction > 0.75) return "after";
    return widgets.find(item => item.id === draggedWidgetId)?.type === "section"
      ? (fraction < 0.5 ? "before" : "after") : "inside";
  };
  const clearDrop = () => header.classList.remove("widget-section-drop-before", "widget-section-drop-after", "widget-section-drop-inside");
  header.addEventListener("dragover", event => {
    if (!draggedWidgetId || draggedWidgetId === section.id) return;
    event.preventDefault();
    event.stopPropagation();
    clearDrop();
    header.classList.add(`widget-section-drop-${dropMode(event)}`);
  });
  header.addEventListener("dragleave", clearDrop);
  header.addEventListener("drop", async event => {
    event.preventDefault();
    event.stopPropagation();
    const mode = dropMode(event);
    clearDrop();
    if (!draggedWidgetId || draggedWidgetId === section.id) return;
    const column = wrapper.parentElement?.closest(".widget-column");
    if (!column) return;
    if (mode === "inside") {
      const count = items.filter(item => item.sectionId === section.id && item.id !== draggedWidgetId).length;
      await moveWidgetToPosition(draggedWidgetId, section.page, count, column.dataset.widgetSide || "", section.id);
    } else {
      const siblings = widgetDropItems(column);
      const index = siblings.indexOf(wrapper) + (mode === "after" ? 1 : 0);
      await moveWidgetToPosition(draggedWidgetId, section.page, index, column.dataset.widgetSide || "");
    }
  });
  header.addEventListener("dragend", () => {
    draggedWidgetId = null;
    document.body.classList.remove("widget-dragging");
    header.classList.remove("dragging");
    clearDrop();
    document.querySelectorAll(".widget-drop-active, .widget-page-drop-target").forEach(element => element.classList.remove("widget-drop-active", "widget-page-drop-target"));
  });
  wrapper.appendChild(header);
  if (!section.collapsed) {
    const contents = document.createElement("div");
    contents.className = "widget-column widget-section-contents";
    contents.dataset.widgetSide = section.page === DOCKER_WIDGET_PAGE ? section.side || "left" : section.page === 0 ? section.side : "";
    contents.dataset.sectionId = section.id;
    for (const child of items.filter(item => item.sectionId === section.id)) contents.appendChild(renderWidget(child));
    wrapper.appendChild(contents);
    bindWidgetDropZone(contents, section.page, contents.dataset.widgetSide, section.id);
  }
  return wrapper;
}

function referenceURL(rawURL) {
  if (!rawURL) return "";
  try {
    const url = new URL(String(rawURL).trim());
    return url.protocol === "http:" || url.protocol === "https:" ? String(rawURL).trim() : "";
  } catch {
    return "";
  }
}

function widgetServiceURL(widget) {
  return widget?.type === "disk-space" ? "" : referenceURL(widget?.href);
}

async function copyReferenceLink(rawURL) {
  const url = referenceURL(rawURL);
  if (!url) throw new Error("No valid HTTP or HTTPS link is configured.");
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(url);
      return;
    } catch (error) {
      console.warn("Clipboard API failed; trying the browser fallback.", error);
    }
  }
  const input = document.createElement("textarea");
  input.value = url;
  input.setAttribute("readonly", "");
  input.style.position = "fixed";
  input.style.opacity = "0";
  document.body.appendChild(input);
  input.select();
  try {
    if (!document.execCommand?.("copy")) throw new Error("The browser denied clipboard access.");
  } finally {
    input.remove();
  }
}

function copyLinkAction(rawURL) {
  return {
    label: "Copy link",
    disabled: !referenceURL(rawURL),
    run: async () => {
      try {
        await copyReferenceLink(rawURL);
      } catch (error) {
        alert(`Could not copy link: ${error.message}`);
      }
    },
  };
}

function renderWidget(widget, searchResult = false) {
  const card = document.createElement("article");
  const shortcut = widget.type === "shortcut";
  card.className = `service-widget${shortcut ? " shortcut" : ""} widget-width-${widget.width || 4} widget-height-${widget.height || 1}`;
  card.dataset.widgetId = widget.id;
  card.dataset.widgetRows = String(widget.height || 1);
  card.draggable = !searchResult;
  const serviceURL = widgetServiceURL(widget);
  card.addEventListener("click", event => {
    if (!serviceURL || event.target.closest("button,a,iframe")) return;
    window.open(serviceURL, "_blank", "noopener,noreferrer");
    if (searchResult && !event.ctrlKey) clearSearch();
  });
  if (!searchResult) enableWidgetEditing(card, widget, shortcut);

  if (shortcut) {
    const link = document.createElement("a");
    link.className = "shortcut-link";
    link.href = serviceURL;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    link.title = widget.name;
    link.setAttribute("aria-label", widget.name);
    link.draggable = false;
    const image = document.createElement("img");
    image.alt = "";
    image.draggable = false;
    if (searchResult) image.loading = "lazy";
    image.src = `/api/widgets/${encodeURIComponent(widget.id)}/icon?v=${encodeURIComponent(widget.customIcon || widget.href)}`;
    image.onerror = () => { image.onerror = null; image.src = settings.default_icon || BUILTIN_ICON_URL; };
    link.appendChild(image);
    const showText = widget.options?.show_text === "true";
    const alignment = widget.options?.alignment;
    link.style.justifyContent = alignment && alignment !== "auto" ? alignment : (showText ? "left" : "center");
    if (showText) {
      link.classList.add("shortcut-has-text");
      const text = document.createElement("span");
      text.textContent = widget.name;
      link.appendChild(text);
    }
    card.appendChild(link);
    return card;
  }

  if (widget.type !== "calendar" && widget.type !== "weather") {
    const header = document.createElement("header");
    header.className = "service-widget-header";
    const icon = document.createElement("span");
    icon.className = "service-widget-icon";
    icon.setAttribute("aria-hidden", "true");
    icon.textContent = widget.name.trim().slice(0, 1).toUpperCase();
    const serviceIcon = document.createElement("img");
    serviceIcon.alt = "";
    const iconURL = `/api/widgets/${encodeURIComponent(widget.id)}/icon?style=${encodeURIComponent(settings.widget_icon_style || "colored")}&v=${encodeURIComponent(widget.customIcon || (["disk-space", "cpu", "memory", "stocks"].includes(widget.type) ? widget.type : "global"))}`;
    serviceIcon.src = iconURL;
    serviceIcon.onload = () => {
      if (icon.isConnected) icon.replaceChildren(serviceIcon);
    };
    for (const [retry, delay] of [[1, 15000], [2, 60000]]) {
      window.setTimeout(() => {
        if (serviceIcon.isConnected) serviceIcon.src = `${iconURL}&retry=${retry}`;
      }, delay);
    }
    const title = document.createElement(widget.type === "disk-space" ? "span" : "a");
    title.className = "service-widget-title";
    title.classList.toggle("disk-space-label", widget.type === "disk-space");
    title.textContent = widget.name;
    if (widget.type !== "disk-space") {
      title.href = serviceURL || "#";
      if (!serviceURL) title.addEventListener("click", event => event.preventDefault());
      title.target = "_blank";
      title.rel = "noopener noreferrer";
    }
    title.title = widget.name;
    header.append(icon, title);
    if (widget.type === "stocks") {
      const refresh = document.createElement("button");
      refresh.type = "button";
      refresh.className = "stock-refresh";
      refresh.textContent = "↻";
      refresh.title = "Refresh stock prices";
      refresh.setAttribute("aria-label", refresh.title);
      refresh.onclick = async event => {
        event.stopPropagation();
        refresh.disabled = true;
        try {
          await loadWidgetData(widget, data, true);
        } finally {
          refresh.disabled = false;
        }
      };
      header.appendChild(refresh);
    }
    if (settings.widget_health === "true") {
      const health = document.createElement("span");
      health.healthWidget = widget;
      health.className = "widget-health";
      updateWidgetHealth(health);
      header.appendChild(health);
    }
    card.appendChild(header);
  }

  const data = document.createElement("div");
  data.className = "service-widget-data";
  data.dataset.widgetType = widget.type;
  if (widget.type === "weather") data.dataset.weatherIconTheme = widget.options?.icon_theme || "Color";
  data.textContent = "Loading…";
  card.appendChild(data);
  if (searchResult) observeSearchWidget(widget, data);
  else {
    loadWidgetData(widget, data);
    scheduleWidgetRefresh(widget, data);
  }

  return card;
}

function enableWidgetEditing(card, widget, shortcut) {
  card.addEventListener("contextmenu", event => {
    event.preventDefault();
    event.stopPropagation();
    showWidgetContextMenu(event, [
      ...(widget.type === "disk-space" ? [] : [copyLinkAction(widget.href)]),
      {label: shortcut ? "Edit shortcut" : "Edit widget", run: () => openWidgetDialog(widget.type, widget)},
      {label: shortcut ? "Clone shortcut" : "Clone widget", run: () => openWidgetDialog(
        widget.type, {...widget, side: card.parentElement?.dataset.widgetSide || widget.side}, widget.page, true,
      )},
      ...(widget.width > 1 ? [{label: "Make narrower", run: () => resizeWidget(widget, widget.width - 1, widget.height)}] : []),
      ...(widget.width < (shortcut ? 8 : 4) ? [{label: "Make wider", run: () => resizeWidget(widget, widget.width + 1, widget.height)}] : []),
      ...(widget.height > 1 ? [{label: "Make shorter", run: () => resizeWidget(widget, widget.width, widget.height - 1)}] : []),
      ...(widget.height < (shortcut ? 6 : 3) ? [{label: "Make taller", run: () => resizeWidget(widget, widget.width, widget.height + 1)}] : []),
      {label: shortcut ? "Delete shortcut" : "Delete widget", run: async () => {
        if (!confirm(`Remove "${widget.name}"?`)) return;
        try {
          await api(`/api/widgets/${encodeURIComponent(widget.id)}`, {method: "DELETE"});
          invalidateWidgetCache(widget);
          await load();
        } catch (error) {
          alert(error.message);
        }
      }},
    ]);
  });
  card.addEventListener("dragstart", event => {
    draggedWidgetId = widget.id;
    document.body.classList.add("widget-dragging");
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", widget.id);
    card.classList.add("dragging");
  });
  card.addEventListener("dragover", event => {
    if (card.parentElement?.dataset.sectionId && widgets.find(item => item.id === draggedWidgetId)?.type === "section") {
      event.stopPropagation();
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    if (draggedWidgetId && draggedWidgetId !== widget.id) {
      const before = widgetDropBefore(card, event);
      card.classList.toggle("widget-drop-before", before);
      card.classList.toggle("widget-drop-after", !before);
    }
  });
  card.addEventListener("dragleave", () => card.classList.remove("widget-drop-before", "widget-drop-after"));
  card.addEventListener("drop", async event => {
    event.preventDefault();
    event.stopPropagation();
    card.classList.remove("widget-drop-before", "widget-drop-after");
    if (!draggedWidgetId || draggedWidgetId === widget.id) return;
    const column = card.parentElement;
    if (!column) return;
    if (column.dataset.sectionId && widgets.find(item => item.id === draggedWidgetId)?.type === "section") return;
    const cards = widgetDropItems(column);
    const index = cards.indexOf(card) + (widgetDropBefore(card, event) ? 0 : 1);
    await moveWidgetToPosition(draggedWidgetId, widget.page, index, column.dataset.widgetSide || "", column.dataset.sectionId || "");
  });
  card.addEventListener("dragend", () => {
    draggedWidgetId = null;
    document.body.classList.remove("widget-dragging");
    card.classList.remove("dragging", "widget-drop-before", "widget-drop-after");
    document.querySelectorAll(".widget-drop-active, .widget-page-drop-target").forEach(element => element.classList.remove("widget-drop-active", "widget-page-drop-target"));
  });
}

function widgetDropBefore(card, event) {
  const bounds = card.getBoundingClientRect();
  const x = (event.clientX - bounds.left) / bounds.width - 0.5;
  const y = (event.clientY - bounds.top) / bounds.height - 0.5;
  return Math.abs(x) >= Math.abs(y) ? x < 0 : y < 0;
}

function widgetDropItems(column) {
  return [...column.children].flatMap(element =>
    element.classList.contains("widget-section-group") ? [...element.children] : [element]
  ).filter(element =>
    (element.classList.contains("service-widget") || element.classList.contains("widget-section")) && element.dataset.widgetId !== draggedWidgetId);
}

function widgetInsertionIndex(column, event) {
  const cards = widgetDropItems(column);
  let closest = -1;
  let distance = Infinity;
  for (let index = 0; index < cards.length; index += 1) {
    const bounds = cards[index].getBoundingClientRect();
    const dx = Math.max(bounds.left - event.clientX, 0, event.clientX - bounds.right);
    const dy = Math.max(bounds.top - event.clientY, 0, event.clientY - bounds.bottom);
    if (dx * dx + dy * dy < distance) {
      distance = dx * dx + dy * dy;
      closest = index;
    }
  }
  return closest < 0 ? 0 : closest + (widgetDropBefore(cards[closest], event) ? 0 : 1);
}

function bindWidgetDropZone(column, page, side, sectionId = "") {
  column.ondragover = event => {
    if (!draggedWidgetId) return;
    if (sectionId && widgets.find(item => item.id === draggedWidgetId)?.type === "section") {
      event.stopPropagation();
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    column.classList.add("widget-drop-active");
  };
  column.ondragleave = event => {
    if (!column.contains(event.relatedTarget)) column.classList.remove("widget-drop-active");
  };
  column.ondrop = async event => {
    if (!draggedWidgetId) return;
    if (sectionId && widgets.find(item => item.id === draggedWidgetId)?.type === "section") {
      event.stopPropagation();
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    column.classList.remove("widget-drop-active");
    await moveWidgetToPosition(draggedWidgetId, page, widgetInsertionIndex(column, event), side, sectionId);
  };
}

function positionContextMenu(menu, event) {
  menu.hidden = false;
  menu.style.left = `${Math.max(4, Math.min(event.clientX, innerWidth - menu.offsetWidth - 4))}px`;
  menu.style.top = `${Math.max(4, Math.min(event.clientY, innerHeight - menu.offsetHeight - 8))}px`;
}

function showWidgetContextMenu(event, actions) {
  const menu = $("#widget-context-menu");
  menu.replaceChildren();
  for (const action of actions) {
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = action.label;
    button.disabled = Boolean(action.disabled);
    button.onclick = async () => {
      menu.hidden = true;
      await action.run();
    };
    menu.appendChild(button);
  }
  positionContextMenu(menu, event);
}

for (const panel of document.querySelectorAll(".widget-area")) {
  panel.addEventListener("contextmenu", event => {
    if (event.target.closest(".service-widget, .widget-section")) return;
    event.preventDefault();
    const onDocker = panel.id === "docker-left-widget-panel" || panel.id === "docker-right-widget-panel";
    const page = onDocker ? DOCKER_WIDGET_PAGE : activeWidgetPage;
    const side = onDocker ? panel.id === "docker-right-widget-panel" ? "right" : "left" :
      page === 0 ? event.target.closest("[data-widget-side]")?.dataset.widgetSide ||
        (panel.id === "bottom-widget-panel" ? "bottom" : panel.id === "right-widget-panel" ? "right" : "left") : "";
    showWidgetContextMenu(event, [
      {label: "Add widget", run: () => openWidgetTypeDialog(page, side)},
      {label: "Add widget section", run: () => openWidgetSectionDialog(null, page, side)},
      {label: "Add widget shortcut", run: () => openShortcutDialog(page, side)},
    ]);
  });
}

const widgetDataCache = new Map();
const widgetCacheGeneration = new Map();
const widgetDataTargets = new Map();
const widgetRefreshTimers = new Map();
const widgetFocusRefreshes = new Set();
const widgetRequestTimes = new Map();

function widgetCacheKey(widget) {
  return JSON.stringify({
    id: widget.id,
    name: widget.name,
    type: widget.type,
    options: widget.options,
    fields: widget.fields,
  });
}
function invalidateWidgetCache(widget) {
  if (!widget) return;
  if (widget.id) {
    widgetDataCache.delete(widgetCacheKey(widget));
    widgetRequestTimes.delete(widgetCacheKey(widget));
    widgetDataTargets.delete(widget.id);
    widgetCacheGeneration.set(widget.id, (widgetCacheGeneration.get(widget.id) || 0) + 1);
    const timer = widgetRefreshTimers.get(widget.id);
    if (timer) window.clearTimeout(timer.timeout);
    widgetRefreshTimers.delete(widget.id);
  }
  if (widget.type === "sonarr" || widget.type === "radarr") {
    for (const calendar of widgets.filter(item => item.type === "calendar")) {
      widgetDataCache.delete(widgetCacheKey(calendar));
      widgetCacheGeneration.set(calendar.id, (widgetCacheGeneration.get(calendar.id) || 0) + 1);
    }
  }
}
function widgetRefreshInterval(widget) {
  if (widget?.type === "weather" || widget?.type === "stocks") {
    const fallback = widget.type === "weather" ? 15 : 30;
    const minutes = Number(widget.options?.refresh_minutes);
    return (Number.isInteger(minutes) && minutes >= 1 && minutes <= 1440 ? minutes : fallback) * 60000;
  }
  const seconds = Number(settings.widget_refresh_interval ?? "10");
  if (!Number.isInteger(seconds) || seconds < 1 || seconds > 3600) {
    console.error("Invalid widget refresh interval; using 10 seconds.");
    return 10000;
  }
  return seconds * 1000;
}
function widgetTabFocused() {
  return document.visibilityState === "visible" && document.hasFocus();
}
function connectedWidgetTargets(id) {
  const targets = widgetDataTargets.get(id)?.targets;
  if (!targets) return [];
  for (const target of targets) {
    if (!target.isConnected) targets.delete(target);
  }
  return [...targets];
}

function scheduleWidgetRefresh(widget, target) {
  const existing = widgetRefreshTimers.get(widget.id);
  const interval = widgetRefreshInterval(widget);
  if (existing && existing.interval === interval) {
    existing.widget = widget;
    existing.target = target;
    return;
  }
  if (existing) window.clearTimeout(existing.timeout);
  const timer = {widget, target, interval, timeout: null};
  widgetRefreshTimers.set(widget.id, timer);
  const refresh = async () => {
    if (widgetRefreshTimers.get(widget.id) !== timer) return;
    timer.target = connectedWidgetTargets(widget.id)[0] || timer.target;
    if (!timer.target.isConnected) {
      widgetRefreshTimers.delete(widget.id);
      return;
    }
    if (widgetTabFocused()) await loadWidgetData(timer.widget, timer.target, timer.widget.type !== "stocks");
    if (widgetRefreshTimers.get(widget.id) === timer) {
      const lastRequest = widgetRequestTimes.get(widgetCacheKey(timer.widget));
      const delay = lastRequest && widgetTabFocused()
        ? Math.max(1000, timer.interval - (Date.now() - lastRequest)) : timer.interval;
      timer.timeout = window.setTimeout(refresh, delay);
    }
  };
  timer.timeout = window.setTimeout(refresh, timer.interval);
}
function refreshFocusedWidgets() {
  if (!widgetTabFocused()) return;
  for (const timer of widgetRefreshTimers.values()) {
    const {widget} = timer;
    const target = connectedWidgetTargets(widget.id)[0] || timer.target;
    if (!target.isConnected || widgetFocusRefreshes.has(widget.id)) continue;
    widgetFocusRefreshes.add(widget.id);
    loadWidgetData(widget, target).finally(() => widgetFocusRefreshes.delete(widget.id));
  }
}
window.addEventListener("focus", refreshFocusedWidgets);
document.addEventListener("visibilitychange", refreshFocusedWidgets);
async function loadWidgetData(widget, target, force = false) {
  const cacheKey = widgetCacheKey(widget);
  let entry = widgetDataTargets.get(widget.id);
  if (entry?.cacheKey !== cacheKey) {
    entry = {cacheKey, targets: new Set()};
    widgetDataTargets.set(widget.id, entry);
  }
  connectedWidgetTargets(widget.id);
  const added = !entry.targets.has(target);
  entry.targets.add(target);
  const scheduled = widget.type === "weather" || widget.type === "stocks";
  const cached = widgetDataCache.get(cacheKey);
  if (cached) {
    if (added) renderWidgetValues(target, cached.data);
    if (!scheduled && !force && Date.now() - cached.time < widgetRefreshInterval(widget)) return;
  }
  if (!widgetTabFocused()) return;
  if (entry.pending && !force && (target.dataset?.searchResult || entry.targets.size > 1)) return;
  if (scheduled) {
    if (entry.pending) return;
    const manual = widget.type === "stocks" && force;
    const lastRequest = widgetRequestTimes.get(cacheKey);
    if (!manual && lastRequest !== undefined && Date.now() - lastRequest < widgetRefreshInterval(widget)) return;
    widgetRequestTimes.set(cacheKey, Date.now());
  }
  const generation = (widgetCacheGeneration.get(widget.id) || 0) + 1;
  widgetCacheGeneration.set(widget.id, generation);
  entry.pending = generation;
  try {
    const query = widget.type === "calendar"
      ? "?" + new URLSearchParams({now: new Date().toISOString(), timezone: Intl.DateTimeFormat().resolvedOptions().timeZone})
      : "";
    const data = await api(`/api/widgets/${encodeURIComponent(widget.id)}/data${query}`);
    if (entry !== widgetDataTargets.get(widget.id) || generation !== widgetCacheGeneration.get(widget.id)) return;
    if (!scheduled && !widgetTabFocused()) {
      if (cached) cached.time = 0;
      return;
    }
    if (data.error) throw new Error(data.error);
    widgetDataCache.set(cacheKey, { time: Date.now(), data });
    if (settings.widget_health === "true") refreshHealthLabels(widget.id, false);
    for (const element of connectedWidgetTargets(widget.id)) {
      if (cached && JSON.stringify(cached.data) === JSON.stringify(data)) {
        element.querySelector(".widget-refresh-error")?.remove();
      } else {
        renderWidgetValues(element, data);
      }
    }
  } catch (error) {
    if (entry !== widgetDataTargets.get(widget.id) || generation !== widgetCacheGeneration.get(widget.id)) return;
    if (!scheduled && !widgetTabFocused()) {
      if (cached) cached.time = 0;
      return;
    }
    if (settings.widget_health === "true") refreshHealthLabels(widget.id, true);
    if (scheduled && !cached) widgetDataCache.set(cacheKey, {time: Date.now(), data: {error: error.message}});
    for (const element of connectedWidgetTargets(widget.id)) {
      if (!cached || cached.data.error) element.replaceChildren();
      else element.querySelector(".widget-refresh-error")?.remove();
      const message = document.createElement("p");
      message.className = cached && !cached.data.error ? "widget-error widget-refresh-error" : "widget-error";
      message.textContent = error.message || "Unable to load widget data.";
      element.appendChild(message);
    }
  } finally {
    if (entry.pending === generation) entry.pending = null;
  }
}

const STREAM_STATE_ICONS = {
  playing: "M8 5v14l11-7z",
  paused: "M6 19h4V5H6v14zm8-14v14h4V5h-4z",
  buffering: "M6 2v6h.01L6 8.01 10 12l-4 4 .01.01H6V22h12v-5.99h-.01L18 16l-4-4 4-3.99-.01-.01H18V2H6zm10 14.5V20H8v-3.5l4-4 4 4z",
};

function streamStateIcon(state) {
  const key = String(state || "").toLowerCase();
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", "stream-state-icon");
  svg.setAttribute("role", "img");
  svg.setAttribute("aria-label", state || "Playing");
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", STREAM_STATE_ICONS[key] || STREAM_STATE_ICONS.playing);
  svg.appendChild(path);
  return svg;
}

// Card heights in px for 1-3 rows; mirrors the .widget-height-N rules in app.css.
const WIDGET_ROW_HEIGHTS = [110, 228, 346];

function fitStreamWidgetHeight(card, data) {
  if (!card) return;
  const baseRows = Number(card.dataset.widgetRows) || 1;
  let rows = baseRows;
  const streams = data.layout === "tracearr-streams" && !data.error ? (data.items || []).length : 0;
  if (streams) {
    const needed = 46 + streams * 42 + ((data.fields || []).length ? 40 : 0);
    rows = WIDGET_ROW_HEIGHTS.findIndex(height => height >= needed) + 1 || 3;
    rows = Math.max(baseRows, rows);
  }
  for (let value = 1; value <= 3; value += 1) card.classList.toggle(`widget-height-${value}`, value === rows);
}

function renderStockTable(target, stocks) {
  const table = document.createElement("table");
  table.className = "stock-table";
  const head = document.createElement("thead");
  const header = document.createElement("tr");
  for (const label of stocks.headers) {
    const cell = document.createElement("th");
    cell.scope = "col";
    cell.textContent = label === "Change percent" ? "Day %" : label;
    header.appendChild(cell);
  }
  head.appendChild(header);
  const body = document.createElement("tbody");
  for (const values of stocks.rows) {
    const row = document.createElement("tr");
    values.forEach((value, index) => {
      const cell = document.createElement(index ? "td" : "th");
      if (!index) cell.scope = "row";
      cell.textContent = value;
      if (index && stocks.colorPercent && value.endsWith("%")) {
        const change = Number.parseFloat(value);
        if (change > 0) cell.className = "stock-gain";
        if (change < 0) cell.className = "stock-loss";
      }
      row.appendChild(cell);
    });
    body.appendChild(row);
  }
  table.append(head, body);
  target.appendChild(table);
}

function renderWidgetValues(target, data) {
  const stockScroll = data.stocks && [target.scrollTop, target.scrollLeft];
  const weatherScroll = target.dataset.widgetType === "weather" ? target.querySelector(".weather-hours")?.scrollTop : 0;
  target.replaceChildren();
  if (target.dataset.widgetType === "tracearr") fitStreamWidgetHeight(target.closest(".service-widget"), data);
  target.closest(".service-widget")?.classList.toggle("widget-expanded-stream", data.layout === "expanded-stream");
  target.classList.toggle("widget-fields-centered", !(data.items || []).length && !data.embedUrl);
  if (data.error) {
    const message = document.createElement("p");
    message.className = "widget-error";
    message.textContent = data.error;
    target.appendChild(message);
    return;
  }
  if (data.stocks) {
    renderStockTable(target, data.stocks);
    [target.scrollTop, target.scrollLeft] = stockScroll;
    return;
  }
  if (target.dataset.widgetType === "calendar") {
    renderCalendarWidget(target, data);
    return;
  }
  if (target.dataset.widgetType === "weather" && data.weather) {
    renderWeatherWidget(target, data.weather, weatherScroll);
    return;
  }
  if (data.embedUrl && target.dataset.widgetType === "mjpeg") {
    target.style.gridTemplateColumns = "1fr";
    const stream = document.createElement("img");
    stream.className = "service-widget-image";
    stream.src = data.embedUrl;
    stream.alt = "MJPEG camera stream";
    target.appendChild(stream);
    return;
  }
  if (data.embedUrl) {
    target.style.gridTemplateColumns = "1fr";
    const frame = document.createElement("iframe");
    frame.className = "service-widget-frame";
    frame.src = data.embedUrl;
    frame.title = "Embedded service";
    frame.loading = "lazy";
    frame.referrerPolicy = "no-referrer";
    frame.sandbox = "allow-forms allow-scripts allow-popups";
    target.appendChild(frame);
    return;
  }
  const fieldCount = (data.fields || []).length;
  if ((data.items || []).length) {
    target.style.gridTemplateColumns = data.layout === "grid"
      ? "repeat(auto-fit, minmax(130px, 1fr))"
      : "1fr";
    target.classList.toggle("widget-feed-grid", data.layout === "grid");
  } else {
    target.style.gridTemplateColumns = `repeat(${Math.max(1, Math.min(4, fieldCount))}, minmax(0, 1fr))`;
    target.style.columnGap = `${Math.max(6, 16 - fieldCount * 2)}px`;
    target.style.rowGap = `${Math.max(4, 12 - fieldCount * 2)}px`;
  }
  for (const item of data.items || []) {
    const row = document.createElement(item.href ? "a" : "div");
    row.className = "widget-feed-item";
    const widgetType = target.dataset.widgetType;
    const mediaSession = ["jellyfin", "emby"].includes(widgetType) && item.sessionId;
    const expandedStream = data.layout === "expanded-stream" && (item.position || item.duration);
    const leechProgress = data.layout === "leech-progress";
    if (mediaSession) row.classList.add("media-session-item");
    if (item.href) {
      row.href = item.href;
      row.target = "_blank";
      row.rel = "noopener noreferrer";
    }
    if (data.layout === "expanded-stream" && (data.items || []).length === 1) {
      row.classList.add("expanded-stream-item");
    }
    if (data.layout === "tracearr-streams") {
      row.classList.add("tracearr-stream-item");
      row.style.setProperty("--stream-progress", `${Math.max(0, Math.min(100, Number(item.progress) || 0))}%`);
      const details = document.createElement("div");
      details.className = "tracearr-stream-details";
      const name = document.createElement("span");
      name.className = "tracearr-stream-title";
      name.textContent = item.value;
      name.title = item.value;
      const info = document.createElement("span");
      info.className = "tracearr-stream-info";
      info.textContent = item.additional;
      info.title = item.additional;
      details.append(name, info);
      row.append(streamStateIcon(item.label), details);
      target.appendChild(row);
      continue;
    }
    if (item.imageUrl) {
      const image = document.createElement("img");
      image.className = "widget-feed-image";
      image.src = item.imageUrl;
      image.alt = "";
      image.loading = "lazy";
      image.referrerPolicy = "no-referrer";
      row.appendChild(image);
    }
    if (item.label) {
      const date = document.createElement("span");
      date.className = data.layout === "dynamic-list" ? "widget-dynamic-name" : "widget-feed-date";
      date.textContent = item.label;
      row.appendChild(date);
    }
    const title = document.createElement(data.layout === "dynamic-list" || mediaSession ? "span" : "strong");
    if (data.layout === "dynamic-list") title.className = "widget-dynamic-value";
    if (mediaSession) title.className = "media-session-title";
    title.textContent = item.value;
    row.appendChild(title);
    if (mediaSession || expandedStream || leechProgress) {
      const progressRow = document.createElement("div");
      progressRow.className = "media-progress-row";
      const track = document.createElement("div");
      track.className = "media-progress-track";
      const progress = document.createElement("span");
      progress.style.width = `${Math.max(0, Math.min(100, Number(item.progress) || 0))}%`;
      track.appendChild(progress);
      progressRow.appendChild(track);
      if (item.position || item.duration) {
        const time = document.createElement("span");
        time.className = "media-progress-time";
        time.textContent = [item.position, item.duration].filter(Boolean).join(" / ");
        progressRow.appendChild(time);
      }
      if (mediaSession && data.mediaControl) {
        const control = document.createElement("button");
        control.type = "button";
        control.className = "media-control-button";
        control.textContent = item.paused ? "▶" : "Ⅱ";
        control.setAttribute("aria-label", item.paused ? "Resume playback" : "Pause playback");
        control.onclick = async event => {
          event.preventDefault();
          event.stopPropagation();
          const widget = widgets.find(candidate => candidate.id === target.closest(".service-widget")?.dataset.widgetId);
          if (!widget) return;
          try {
            await api(`/api/widgets/${encodeURIComponent(widget.id)}/control`, {
              method: "POST",
              headers: {"Content-Type":"application/json"},
              body: JSON.stringify({sessionId: item.sessionId, command: item.paused ? "Unpause" : "Pause"}),
            });
            await loadWidgetData(widget, target, true);
          } catch (error) {
            alert(error.message);
          }
        };
        progressRow.appendChild(control);
      }
      row.appendChild(progressRow);
    }
    if (item.additional) {
      const additional = document.createElement("span");
      additional.className = "widget-value-additional";
      additional.textContent = item.additional;
      additional.style.color = widgetAdditionalColor(item.additionalColor);
      row.appendChild(additional);
    }
    target.appendChild(row);
  }
  for (const field of data.fields || []) {
    const value = document.createElement("div");
    value.className = "widget-value";
    const label = document.createElement("span");
    label.className = "widget-value-label";
    label.textContent = field.label;
    const text = document.createElement("strong");
    text.className = "widget-value-text";
    text.textContent = field.value || "—";
    value.append(label, text);
    if (field.additional) {
      const additional = document.createElement("span");
      additional.className = "widget-value-additional";
      additional.textContent = field.additional;
      additional.style.color = widgetAdditionalColor(field.additionalColor);
      value.appendChild(additional);
    }
    target.appendChild(value);
  }
  const usage = data.usagePercent ?? data.diskUsedPercent;
  if (Number.isFinite(usage)) {
    const row = document.createElement("div");
    row.className = "disk-space-usage";
    const bar = document.createElement("progress");
    bar.max = 100;
    bar.value = usage;
    bar.setAttribute("aria-label", data.usagePercent == null ? "Disk space used" : "Utilization");
    const percentage = document.createElement("span");
    percentage.textContent = `${Math.round(bar.value * 10) / 10}%`;
    percentage.setAttribute("aria-hidden", "true");
    row.append(bar, percentage);
    target.appendChild(row);
  }

  if (!target.childElementCount && !(target.dataset.widgetType === "tracearr" && data.layout === "tracearr-streams")) {
    target.textContent = "No fields configured.";
  }
}

function widgetAdditionalColor(color) {
  if (color === "black") return "#111";
  if (color === "white") return "#fff";
  return "var(--secondary-text)";
}

const WEATHER_CLOUD_PATH = "M5 16a3 3 0 0 1-.5-6A5 5 0 0 1 14 9a3.5 3.5 0 1 1 2 7Z";
const WEATHER_ICON_PATHS = {
  sun: "M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0ZM12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5",
  moon: "M21 14.5A9 9 0 0 1 9.5 3 9 9 0 1 0 21 14.5Z",
  partly: WEATHER_CLOUD_PATH + " M14 5a3 3 0 0 1 5 3M17 2v1m4 1-1 1m2 3h-1",
  cloud: WEATHER_CLOUD_PATH,
  fog: WEATHER_CLOUD_PATH + " M4 19h16M7 22h10",
  rain: WEATHER_CLOUD_PATH + " M7 19l-1 2m6-2-1 2m6-2-1 2",
  snow: "M12 3v18M4 7.5l16 9m0-9-16 9M9 5l3 3 3-3M9 19l3-3 3 3M4 11l4-1-1-4m13 7-4 1 1 4M4 13l4 1-1 4m13-7-4-1 1-4",
  storm: WEATHER_CLOUD_PATH + " M13 16l-3 4h4l-2 3",
};

function weatherCondition(code, isDay) {
  if (code === 0) return isDay === 0 ? ["☾", "Clear", "moon"] : ["☀️", "Sunny", "sun"];
  if (code === 1 || code === 2) return isDay === 0 ? ["☁️", "Partly cloudy", "cloud"] : ["🌤️", "Partly cloudy", "partly"];
  if (code === 3) return ["☁️", "Cloudy", "cloud"];
  if (code === 45 || code === 48) return ["🌫️", "Fog", "fog"];
  if ([51, 53, 55].includes(code)) return ["🌦️", "Drizzle", "rain"];
  if ([56, 57, 66, 67].includes(code)) return ["🌧️", "Freezing rain", "rain"];
  if ([61, 63, 65, 80, 81, 82].includes(code)) return ["🌧️", "Rain", "rain"];
  if ([71, 73, 75, 77, 85, 86].includes(code)) return ["❄️", "Snow", "snow"];
  if ([95, 96, 99].includes(code)) return ["⛈️", "Thunderstorms", "storm"];
  return ["", "Unavailable"];
}

function weatherIcon([emoji, condition, shape], theme) {
  const symbol = document.createElement("span");
  symbol.className = "weather-symbol";
  const pathData = WEATHER_ICON_PATHS[shape];
  if (pathData && (theme === "Light" || theme === "Dark")) {
    const namespace = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(namespace, "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("aria-hidden", "true");
    const path = document.createElementNS(namespace, "path");
    path.setAttribute("d", pathData);
    svg.appendChild(path);
    symbol.appendChild(svg);
  } else {
    symbol.textContent = emoji || "—";
  }
  return symbol;
}

function renderWeatherWidget(target, forecast, scrollTop = 0) {
  const text = (value, className) => {
    const span = document.createElement("span");
    span.textContent = value;
    if (className) span.className = className;
    return span;
  };
  const temperature = value => value == null ? "—" : `${Math.round(value)}${forecast.unit}`;
  const chance = value => {
    const label = value == null ? "—" : `${value}%`;
    const result = text(`☂ ${label}`, "weather-chance");
    result.setAttribute("aria-label", `Precipitation chance ${label}`);
    result.title = "Precipitation chance";
    return result;
  };
  const summary = document.createElement("div");
  summary.className = "weather-summary";
  const weekday = new Intl.DateTimeFormat(undefined, {weekday: "short", timeZone: "UTC"});
  for (const [index, day] of forecast.days.entries()) {
    const condition = weatherCondition(day.code);
    const card = document.createElement("div");
    card.className = "weather-day";
    const dayHeading = document.createElement("div");
    dayHeading.className = "weather-day-heading";
    const dayLabel = text(weekday.format(new Date(day.date)), "weather-day-label");
    const symbol = weatherIcon(condition, target.dataset.weatherIconTheme);
    symbol.setAttribute("role", "img");
    symbol.setAttribute("aria-label", condition[1]);
    symbol.title = condition[1];
    dayHeading.append(dayLabel, symbol);
    const temperatures = text(index === 0 ? temperature(forecast.current) : `↑${temperature(day.high)} ↓${temperature(day.low)}`, "weather-temperatures");
    temperatures.setAttribute("aria-label", index === 0 ? `Current temperature ${temperature(forecast.current)}` : `High ${temperature(day.high)}, low ${temperature(day.low)}`);
    card.append(dayHeading, temperatures, chance(day.chance));
    summary.appendChild(card);
  }
  target.classList.toggle("weather-has-hours", Boolean(forecast.hours?.length));
  target.appendChild(summary);
  if (!forecast.hours?.length) return;

  const list = document.createElement("div");
  list.className = "weather-hours";
  list.tabIndex = 0;
  list.setAttribute("role", "region");
  list.setAttribute("aria-label", "Today's hourly forecast");
  for (const hour of forecast.hours) {
    const condition = weatherCondition(hour.code, hour.isDay);
    const row = document.createElement("div");
    row.className = "calendar-event-item";
    const sky = document.createElement("span");
    sky.className = "calendar-event-title weather-hour-condition";
    sky.title = condition[1];
    const symbol = weatherIcon(condition, target.dataset.weatherIconTheme);
    symbol.setAttribute("aria-hidden", "true");
    sky.append(symbol, text(condition[1]));
    const [hours, minutes] = hour.time.split(":");
    const hourOfDay = Number(hours);
    const time = `${hourOfDay % 12 || 12}:${minutes} ${hourOfDay < 12 ? "AM" : "PM"}`;
    row.append(text(time, "calendar-event-date"), sky, text(temperature(hour.temperature)), chance(hour.chance));
    list.appendChild(row);
  }
  target.appendChild(list);
  list.scrollTop = scrollTop;
}

function calendarEventDate(value) {
  const datePart = String(value || "").split("T", 1)[0].replaceAll("-", "");
  if (!/^\d{8}$/.test(datePart)) return null;
  return new Date(Date.UTC(Number(datePart.slice(0, 4)), Number(datePart.slice(4, 6)) - 1, Number(datePart.slice(6, 8)), 12));
}

function calendarEventRow(event, dateText) {
  const row = document.createElement(event.href ? "a" : "div");
  row.className = "calendar-event-item";
  if (event.source === "sonarr" || event.source === "radarr") {
    row.classList.add(`calendar-event-${event.source}`);
  }
  if (event.href) {
    row.href = event.href;
    row.target = "_blank";
    row.rel = "noopener noreferrer";
  }
  if (event.downloaded || (event.source === "radarr" && event.releaseType)) {
    const downloaded = document.createElement("span");
    downloaded.className = "calendar-event-downloaded";
    if (event.downloaded) {
      downloaded.setAttribute("role", "img");
      downloaded.setAttribute("aria-label", "Downloaded");
      downloaded.title = "Downloaded";
    } else {
      downloaded.classList.add("calendar-event-downloaded-placeholder");
      downloaded.setAttribute("aria-hidden", "true");
    }
    row.appendChild(downloaded);
  }
  const date = document.createElement("time");
  date.className = "calendar-event-date";
  date.textContent = dateText;
  const title = document.createElement("span");
  title.className = "calendar-event-title";
  title.textContent = event.value;
  row.append(date, title);
  if (event.source === "radarr" && event.releaseType) {
    const releaseType = document.createElement("span");
    releaseType.className = "calendar-event-release-type";
    releaseType.textContent = event.releaseType;
    row.appendChild(releaseType);
  }
  row.title = event.tooltip || event.label;
  return row;
}

function renderCalendarWidget(target, data) {
  const items = data.items || [];
  const message = data.message || "";
  const maxEvents = Math.max(1, Number(data.maxEvents) || 10);
  const timezone = data.timezone || undefined;
  const formatDate = (date, options) => {
    try {
      return date.toLocaleDateString(undefined, {...options, timeZone: timezone});
    } catch {
      return date.toLocaleDateString(undefined, options);
    }
  };
  const formatTime = date => {
    try {
      return date.toLocaleTimeString(undefined, {hour: "numeric", minute: "2-digit", timeZone: timezone});
    } catch {
      return date.toLocaleTimeString(undefined, {hour: "numeric", minute: "2-digit"});
    }
  };
  const isToday = date => {
    const options = {year: "numeric", month: "2-digit", day: "2-digit"};
    return date.toLocaleDateString(undefined, {...options, timeZone: "UTC"}) === formatDate(new Date(), options);
  };
  const eventDateText = event => {
    const date = calendarEventDate(event.label);
    if (!date) return "";
    if (data.showTime && event.time && isToday(date)) {
      const time = new Date(event.time);
      if (!Number.isNaN(time.getTime())) return formatTime(time);
    }
    return date.toLocaleDateString(undefined, {month: "short", day: "numeric", timeZone: "UTC"});
  };
  if (data.calendarView === "agenda") {
    if (message) {
      const status = document.createElement("p");
      status.className = "calendar-message";
      status.textContent = message;
      target.appendChild(status);
    }
    const eventList = document.createElement("div");
    eventList.className = "calendar-events";
    for (const event of items.slice(0, maxEvents)) {
      eventList.appendChild(calendarEventRow(event, eventDateText(event)));
    }
    target.appendChild(eventList);
    return;
  }
  const now = new Date();
  const initialMonth = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}`;
  if (!target.dataset.displayedMonth) target.dataset.displayedMonth = initialMonth;
  const [year, month] = target.dataset.displayedMonth.split("-").map(Number);
  const firstDay = new Date(year, month - 1, 1);
  const weekStart = data.firstDayInWeek === "sunday" ? 0 : 1;
  const monthStart = new Date(year, month - 1, 1 - ((firstDay.getDay() - weekStart + 7) % 7));
  const monthName = formatDate(firstDay, {month: "long", year: "numeric"});
  const eventDates = new Map();
  for (const item of items) {
    const date = calendarEventDate(item.label);
    if (!date) continue;
    const key = `${date.getUTCFullYear()}-${date.getUTCMonth()}-${date.getUTCDate()}`;
    if (!eventDates.has(key)) eventDates.set(key, []);
    eventDates.get(key).push(item.value);
  }

  const header = document.createElement("div");
  header.className = "calendar-header";
  const previous = document.createElement("button");
  previous.type = "button";
  previous.textContent = "‹";
  previous.setAttribute("aria-label", "Previous month");
  previous.onclick = () => {
    const date = new Date(year, month - 2, 1);
    target.dataset.displayedMonth = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}`;
    renderCalendarWidget(target, data);
  };
  const next = document.createElement("button");
  next.type = "button";
  next.textContent = "›";
  next.setAttribute("aria-label", "Next month");
  next.onclick = () => {
    const date = new Date(year, month, 1);
    target.dataset.displayedMonth = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}`;
    renderCalendarWidget(target, data);
  };
  header.append(previous, next);
  target.appendChild(header);

  const grid = document.createElement("div");
  grid.className = "calendar-grid";
  grid.setAttribute("role", "group");
  grid.setAttribute("aria-label", monthName);
  const dayNames = weekStart === 0
    ? ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]
    : ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
  for (const dayName of dayNames) {
    const weekday = document.createElement("span");
    weekday.className = "calendar-weekday";
    weekday.textContent = dayName;
    grid.appendChild(weekday);
  }
  const todayKey = `${now.getFullYear()}-${now.getMonth()}-${now.getDate()}`;
  for (let index = 0; index < 42; index += 1) {
    const date = new Date(monthStart.getFullYear(), monthStart.getMonth(), monthStart.getDate() + index);
    const key = `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`;
    const day = document.createElement("button");
    day.type = "button";
    day.className = "calendar-day";
    if (date.getMonth() !== month - 1) day.classList.add("outside-month");
    if (key === todayKey) day.classList.add("today");
    day.textContent = date.getDate() === 1 && date.getMonth() === month - 1
      ? date.toLocaleDateString(undefined, {month: "short", day: "numeric"}) : String(date.getDate());
    const titles = eventDates.get(key) || [];
    if (titles.length) {
      day.classList.add("has-events");
      day.title = titles.join("\n");
    }
    grid.appendChild(day);
  }
  target.appendChild(grid);

  if (message) {
    const status = document.createElement("p");
    status.className = "calendar-message";
    status.textContent = message;
    target.appendChild(status);
  }
  const monthEvents = items.filter(item => {
    const date = calendarEventDate(item.label);
    return date && date.getUTCFullYear() === year && date.getUTCMonth() === month - 1;
  }).slice(0, maxEvents);
  const eventList = document.createElement("div");
  eventList.className = "calendar-events";
  for (const event of monthEvents) {
    eventList.appendChild(calendarEventRow(event, eventDateText(event)));
  }
  target.appendChild(eventList);
}

async function moveWidgetToPosition(movingID, page, position, side = "", sectionId = "") {
  try {
    await api("/api/widgets/move", {
      method: "POST",
      headers: {"Content-Type":"application/json"},
      body: JSON.stringify({id: movingID, page, side, sectionId, position}),
    });
    setActiveWidgetPage(page);
    await load();
  } catch (error) {
    alert(error.message);
    await load();
  }
}

async function updateWidget(widget, shouldRender = true) {
  const existing = widgets.find(item => item.id === widget.id);
  invalidateWidgetCache(existing || widget);
  const response = await api(`/api/widgets/${encodeURIComponent(widget.id)}`, {
    method: "PUT",
    headers: {"Content-Type":"application/json"},
    body: JSON.stringify(widget),
  });
  widgets = widgets.map(item => item.id === widget.id ? response : item);
  if (shouldRender) render();
}

async function resizeWidget(widget, width, height) {
  try {
    await updateWidget({...widget, width, height});
  } catch (error) {
    alert(error.message);
  }
}

function renderSearchSiteLinks() {
  const row = $("#search-site-row");
  row.replaceChildren();
  const query = $("#search").value.trim();
  const enabledSites = searchSites.filter(site => site.enabled);
  row.hidden = !query || enabledSites.length === 0;
  if (row.hidden) return;

  for (const site of enabledSites) {
    let origin;
    try {
      origin = new URL(site.url.replaceAll("%s", "simplemark-query")).origin;
    } catch (error) {
      console.error("Could not parse search site URL:", error);
      continue;
    }
    const button = document.createElement("button");
    button.type = "button";
    button.className = "search-site-button";
    button.title = site.url;
    button.setAttribute("aria-label", `Search ${origin}`);
    button.onclick = event => {
      window.open(site.url.replaceAll("%s", encodeURIComponent(query)), "_blank", "noopener,noreferrer");
      if (!event.ctrlKey) clearSearch();
    };
    const icon = document.createElement("img");
    icon.alt = "";
    const candidates = [
      `/api/search-site-icon?origin=${encodeURIComponent(origin)}`,
      `${origin}/favicon.ico`,
      `${origin}/favicon.svg`,
      `${origin}/favicon.png`,
      `${origin}/apple-touch-icon.png`,
      BUILTIN_ICON_URL,
    ];
    let candidateIndex = 0;
    icon.src = candidates[candidateIndex];
    icon.onerror = () => {
      candidateIndex += 1;
      if (candidateIndex < candidates.length) icon.src = candidates[candidateIndex];
    };
    button.appendChild(icon);
    row.appendChild(button);
  }
}

function renderNode(node, depth) {
  const descendants = childrenOf(node.id);
  const isExpanded = expandedFolders.has(node.id);
  const wrapper = document.createElement("div");
  wrapper.className = `tree-item${descendants.length && !isExpanded ? " collapsed" : ""}`;
  const row = document.createElement("div");
  row.className = "tree-row";
  row.dataset.id = node.id;
  row.draggable = true;
  row.style.paddingLeft = `${9 + depth * 3}px`;
  row.addEventListener("contextmenu", openContext);
  row.addEventListener("dragstart", dragStart);
  row.addEventListener("dragover", dragOver);
  row.addEventListener("drop", dropNode);
  row.addEventListener("dragend", event => {
    event.currentTarget.classList.remove("dragging");
    clearDropIndicators();
    draggedId = null;
  });

  if (node.kind === "folder") {
    row.classList.add("folder-row");
    const icon = folderIconGraphic(node.icon || defaultFolderIcon);
    icon.classList.add(icon.tagName === "IMG" ? "folder-icon-image" : "folder-icon");
    if (icon.tagName === "IMG") {
      icon.addEventListener("error", () => {
        icon.removeAttribute("data-icon-theme");
        icon.src = defaultFolderIcon;
      }, { once: true });
    }
    row.appendChild(icon);
    const name = document.createElement("span");
    name.className = "folder-name";
    name.textContent = node.name;
    row.appendChild(name);
    row.addEventListener("click", event => {
      if (event.target.closest("a,button,input,select")) return;
      toggleFolder(node);
    });
  } else {
    row.classList.add("bookmark-row");
    const favicon = document.createElement("img");
    favicon.className = "node-favicon";
    favicon.src = node.favicon || settings.default_icon || BUILTIN_ICON_URL;
    favicon.onerror = () => { favicon.src = BUILTIN_ICON_URL; };
    row.appendChild(favicon);
    const link = document.createElement("a");
    link.className = "bookmark-link";
    link.href = node.url || "#";
    link.target = "_blank";
    link.rel = "noopener";
    link.textContent = node.name;
    link.addEventListener("keydown", event => {
      const bookmarks = [...document.querySelectorAll("#bookmark-list .bookmark-link")];
      const index = bookmarks.indexOf(link);
      if (event.key === "ArrowDown" && index < bookmarks.length - 1) {
        event.preventDefault();
        bookmarks[index + 1].focus();
      } else if (event.key === "ArrowUp") {
        event.preventDefault();
        if (index > 0) {
          bookmarks[index - 1].focus();
        } else {
          const searchButtons = $("#search-site-row").querySelectorAll(".search-site-button");
          (searchButtons[searchButtons.length - 1] || $("#search")).focus();
        }
      }
    });
    const refresh = () => {
      api(`/api/nodes/${node.id}/favicon`, { method: "POST" })
        .then(() => load())
        .catch(error => console.error("Could not refresh bookmark favicon:", error));
    };
    link.addEventListener("click", refresh);
    row.addEventListener("click", event => {
      if (event.target.closest("a,button,input,select") || !node.url) return;
      window.open(node.url, "_blank", "noopener,noreferrer");
      refresh();
    });
    row.appendChild(link);
  }
  wrapper.appendChild(row);
  if (descendants.length && isExpanded) {
    const children = document.createElement("div");
    children.className = "children";
    for (const child of descendants) children.appendChild(renderNode(child, depth + 1));
    wrapper.appendChild(children);
  }
  return wrapper;
}

function toggleFolder(node) {
  const wasExpanded = expandedFolders.has(node.id);
  for (const sibling of childrenOf(node.parentId)) {
    if (sibling.kind === "folder" && sibling.id !== node.id && expandedFolders.has(sibling.id)) {
      collapseFolderTree(sibling.id);
    }
  }
  if (wasExpanded) {
    collapseFolderTree(node.id);
  } else {
    expandedFolders.add(node.id);
  }
  if (bookmarkFoldersIncluded(0)) rememberUniformSectionState(0);
  render();
}

function collapseFolderTree(folderId) {
  expandedFolders.delete(folderId);
  for (const child of childrenOf(folderId)) {
    if (child.kind === "folder") collapseFolderTree(child.id);
  }
}

function openContext(event) {
  event.preventDefault();
  contextNodeId = Number(event.currentTarget.dataset.id);
  const menu = $("#context-menu");
  const node = nodes.find(item => item.id === contextNodeId);
  menu.querySelector("[data-action='copy-link']").disabled = !referenceURL(node?.url);
  menu.querySelector("[data-action='resize-bookmarks']").hidden = node?.kind !== "bookmark";
  positionContextMenu(menu, event);
}

async function openBookmarkSettings() {
  try {
    await openSettings();
    selectSettingsTab("bookmarks");
    $("#settings-dialog").showModal();
    $("#bookmark-panel-height").focus();
  } catch (error) {
    alert(error.message);
  }
}

document.addEventListener("click", event => {
  $("#context-menu").hidden = true;
  $("#bookmark-area-context-menu").hidden = true;
  $("#widget-context-menu").hidden = true;
  // Action handlers can replace a Docker row before the click reaches document.
  const path = event.composedPath?.() || [event.target];
  if (path.some(item => item instanceof Element && item.closest("#search, #clear-search, #search-site-row, #search-results, #docker-shell-picker, dialog"))) return;
  const search = $("#search");
  if (!search.value) return;
  search.value = "";
  window.setTimeout(renderSearch, 0);
});
document.addEventListener("keydown", event => {
  if (event.key === "Escape") {
    $("#context-menu").hidden = true;
    $("#bookmark-area-context-menu").hidden = true;
    $("#widget-context-menu").hidden = true;
  }
});
$("#bookmark-panel").addEventListener("contextmenu", event => {
  if (event.target.closest(".tree-row, .shortcut, .service-widget")) return;
  event.preventDefault();
  const menu = $("#bookmark-area-context-menu");
  positionContextMenu(menu, event);
});
$("#bookmark-area-context-menu").addEventListener("click", async event => {
  if (event.target.dataset.action !== "resize-bookmarks") return;
  $("#bookmark-area-context-menu").hidden = true;
  await openBookmarkSettings();
});
$("#context-menu").addEventListener("click", async event => {
  const action = event.target.dataset.action;
  if (!action) return;
  const node = nodes.find(item => item.id === contextNodeId);
  if (!node) return;
  if (action === "resize-bookmarks") {
    await openBookmarkSettings();
    return;
  }
  if (action === "copy-link") {
    try {
      await copyReferenceLink(node.url);
    } catch (error) {
      alert(`Could not copy link: ${error.message}`);
    }
    return;
  }
  if (action === "add-bookmark") openNodeDialog(null, node.kind === "folder" ? node.id : node.parentId, false, "bookmark");
  if (action === "add-folder") openNodeDialog(null, node.kind === "folder" ? node.id : node.parentId, false, "folder");
  if (action === "edit") openNodeDialog(node);
  if (action === "move") openNodeDialog(node, null, true);
  if (action === "delete" && confirm(`Delete "${node.name}"${node.kind === "folder" ? " and all of its contents" : ""}?`)) {
    await api(`/api/nodes/${node.id}`, { method: "DELETE" });
    await load();
  }
});

function fillParentOptions(selected = "") {
  const select = $("#node-parent");
  select.innerHTML = '<option value="">Top level</option>';
  const appendFolders = (parentId, depth) => {
    for (const folder of childrenOf(parentId).filter(node => node.kind === "folder")) {
      if (editingNodeId && (folder.id === editingNodeId || isDescendant(folder.id, editingNodeId))) continue;
      const option = document.createElement("option");
      option.value = folder.id;
      option.textContent = `${"\u00a0\u00a0".repeat(depth)}${folder.name}`;
      select.appendChild(option);
      appendFolders(folder.id, depth + 1);
    }
  };
  appendFolders(null, 0);
  if (selected === null) {
    select.value = "";
  } else {
    select.value = String(selected ?? "");
  }
}

function isDescendant(folderId, nodeId) {
  const folder = nodes.find(node => node.id === folderId);
  if (!folder) return false;
  return folder.parentId === nodeId || (folder.parentId && isDescendant(folder.parentId, nodeId));
}

const defaultFolderIcon = "/static/icons/folder.svg";
const folderIconThemes = ["classic", "material", "monochrome"];
let folderIconPreviewURL = "";
let savingNode = false;

const folderIconChoices = [
  ["folder", "Folder"], ["folder-open", "Folder open"], ["star", "Star"],
  ["bookmark", "Bookmark"], ["home", "Home"], ["office", "Office building"],
  ["briefcase", "Work"], ["globe", "Web"], ["computer", "Computer"],
  ["code", "Code"], ["server", "Server"],
  ["network-switch", "Network switch"], ["cloud", "Cloud"],
  ["lock", "Security"], ["heart", "Health"], ["shopping", "Shopping"],
  ["book", "Books"], ["music", "Music"], ["gamepad", "Games"],
  ["tools", "Tools"], ["calendar", "Calendar"],
];

function folderIconTheme(url) {
  const [path, theme] = url.split("#");
  return folderIconThemes.includes(theme) &&
    folderIconChoices.some(([file]) => path === `/static/icons/${file}.svg`) ? theme : "classic";
}

function resolveFolderIcon(url) {
  const [path, theme] = url.split("#");
  if (theme === "neumorphism" && folderIconChoices.some(([file]) => path === `/static/icons/${file}.svg`)) {
    return path;
  }
  return url;
}

function folderIconGraphic(url) {
  url = resolveFolderIcon(url);
  if (!url.startsWith("/") && !url.startsWith("blob:")) {
    const text = document.createElement("span");
    text.className = "folder-icon-legacy";
    text.textContent = url;
    return text;
  }
  const image = document.createElement("img");
  const theme = folderIconTheme(url);
  image.src = theme === "classic" ? url : url.split("#")[0];
  if (theme !== "classic") image.dataset.iconTheme = theme;
  image.alt = "";
  return image;
}

function clearFolderIconUpload() {
  if (folderIconPreviewURL) URL.revokeObjectURL(folderIconPreviewURL);
  folderIconPreviewURL = "";
  $("#folder-icon-upload").value = "";
}

function updateFolderIconPreview(url, name) {
  $("#folder-icon-preview").replaceChildren(folderIconGraphic(url));
  $("#folder-icon-name").textContent = name;
}

function renderFolderIconChoices() {
  const options = $("#folder-icon-options");
  options.replaceChildren();
  const selected = $("#node-icon").value;
  const theme = $("#folder-icon-theme").value;
  const choices = folderIconChoices.map(([file, label]) => {
    const url = `/static/icons/${file}.svg`;
    return [theme === "classic" ? url : `${url}#${theme}`, label];
  });
  for (const [url, name] of choices) {
    const label = document.createElement("label");
    const input = document.createElement("input");
    input.type = "radio";
    input.name = "folder-icon";
    input.value = url;
    input.checked = !folderIconPreviewURL && url === selected;
    const tile = document.createElement("span");
    tile.className = "folder-icon-choice";
    const text = document.createElement("span");
    text.textContent = name;
    tile.append(folderIconGraphic(url), text);
    label.append(input, tile);
    options.appendChild(label);
  }
}

$("#folder-icon-theme").addEventListener("change", renderFolderIconChoices);
$("#folder-icon-options").addEventListener("change", event => {
  const input = event.target;
  if (!(input instanceof HTMLInputElement) || input.name !== "folder-icon") return;
  clearFolderIconUpload();
  $("#node-icon").value = input.value;
  updateFolderIconPreview(input.value, input.closest("label").textContent);
});

$("#folder-icon-upload").addEventListener("change", event => {
  const file = event.target.files[0];
  if (!file) return;
  if (folderIconPreviewURL) URL.revokeObjectURL(folderIconPreviewURL);
  folderIconPreviewURL = URL.createObjectURL(file);
  updateFolderIconPreview(folderIconPreviewURL, file.name);
  renderFolderIconChoices();
});

$("#node-dialog").addEventListener("close", clearFolderIconUpload);
$("#node-dialog").addEventListener("cancel", event => {
  if (savingNode) event.preventDefault();
});

function openNodeDialog(node = null, parentId = null, moveOnly = false, kind = "bookmark") {
  editingNodeId = node?.id || null;
  editingKind = node?.kind || kind;
  $("#node-dialog-title").textContent = moveOnly ? "Move" : node ? "Edit" : "Add";
  $("#node-name").value = node?.name || "";
  $("#node-url").value = node?.url || "";
  if (editingKind === "folder" && !moveOnly) {
    clearFolderIconUpload();
    const selected = resolveFolderIcon(node?.icon || defaultFolderIcon);
    const path = selected.split("#")[0];
    const choice = folderIconChoices.find(([file]) => path === `/static/icons/${file}.svg`);
    $("#node-icon").value = selected;
    $("#folder-icon-theme").value = folderIconTheme(selected);
    updateFolderIconPreview(selected, choice?.[1] || "Current icon");
    renderFolderIconChoices();
    $("#folder-icon-picker").open = false;
  }
  $("#node-name").disabled = moveOnly;
  $("#node-url").disabled = moveOnly;
  updateNodeFields(moveOnly);
  fillParentOptions(moveOnly ? node?.parentId : parentId ?? node?.parentId);
  $("#node-dialog").showModal();
  if (!moveOnly) $("#node-name").focus();
}

function updateNodeFields(moveOnly = false) {
  const isBookmark = editingKind === "bookmark";
  $("#url-field").hidden = moveOnly || !isBookmark;
  $("#node-url").required = !moveOnly && isBookmark;
  $("#icon-field").hidden = moveOnly || isBookmark;
  $("#icon-field").disabled = moveOnly || isBookmark;
}

$("#node-form").onsubmit = async event => {
  event.preventDefault();
  if (savingNode) return;
  const isBookmark = editingKind === "bookmark";
  const iconField = $("#icon-field");
  const payload = {
    kind: editingKind,
    name: $("#node-name").value.trim(),
    url: isBookmark ? $("#node-url").value.trim() : "",
    parentId: $("#node-parent").value ? Number($("#node-parent").value) : null,
    ...(!iconField.disabled ? {icon: $("#node-icon").value} : {}),
  };
  if (!payload.name) return;
  savingNode = true;
  const form = event.currentTarget;
  form.inert = true;
  try {
    const file = !iconField.disabled && $("#folder-icon-upload").files[0];
    if (file) {
      const upload = new FormData();
      upload.append("file", file);
      const result = await api("/api/icons/folder", { method: "POST", body: upload });
      payload.icon = result.url;
      $("#node-icon").value = result.url;
      clearFolderIconUpload();
      updateFolderIconPreview(result.url, file.name);
    }
    if (editingNodeId) {
      await api(`/api/nodes/${editingNodeId}`, { method: "PUT", headers: {"Content-Type":"application/json"}, body: JSON.stringify(payload) });
    } else {
      await api("/api/nodes", { method: "POST", headers: {"Content-Type":"application/json"}, body: JSON.stringify(payload) });
    }
    $("#node-dialog").close();
    editingNodeId = null;
    await load();
  } catch (error) {
    alert(error.message);
  } finally {
    form.inert = false;
    savingNode = false;
  }
};

document.querySelectorAll("[data-close]").forEach(button => button.onclick = async () => {
  const dialog = button.closest("dialog");
  dialog.close();
  if (dialog.id === "settings-dialog") await load();
});

let draggedId = null;
function dragStart(event) {
  draggedId = Number(event.currentTarget.dataset.id);
  event.dataTransfer.effectAllowed = "move";
  event.dataTransfer.setData("text/plain", String(draggedId));
  event.currentTarget.classList.add("dragging");
}

function dropPlacement(row, event) {
  const target = nodes.find(node => node.id === Number(row.dataset.id));
  if (!target) return null;
  const bounds = row.getBoundingClientRect();
  const fraction = (event.clientY - bounds.top) / bounds.height;
  if (target.kind === "folder" && fraction >= 0.25 && fraction <= 0.75) return "inside";
  return fraction < 0.5 ? "before" : "after";
}

function clearDropIndicators() {
  document.querySelectorAll(".drop-target, .drop-before, .drop-after, .drop-inside").forEach(row => {
    row.classList.remove("drop-target", "drop-before", "drop-after", "drop-inside");
  });
}

function dragOver(event) {
  event.preventDefault();
  const row = event.currentTarget;
  if (!draggedId || Number(row.dataset.id) === draggedId) return;
  clearDropIndicators();
  const placement = dropPlacement(row, event);
  if (!placement) return;
  row.classList.add("drop-target", `drop-${placement}`);
  event.dataTransfer.dropEffect = "move";
}

async function dropNode(event) {
  event.preventDefault();
  const dragged = nodes.find(node => node.id === draggedId);
  const target = nodes.find(node => node.id === Number(event.currentTarget.dataset.id));
  const placement = dropPlacement(event.currentTarget, event);
  clearDropIndicators();
  if (!dragged || !target || dragged.id === target.id || !placement) return;

  const parentId = placement === "inside" ? target.id : target.parentId;
  if (dragged.kind === "folder" &&
      (parentId === dragged.id || (parentId !== null && isDescendant(parentId, dragged.id)))) return;

  const siblings = childrenOf(parentId).filter(node => node.id !== dragged.id);
  let insertionIndex = siblings.length;
  if (placement !== "inside") {
    const targetIndex = siblings.findIndex(node => node.id === target.id);
    if (targetIndex < 0) return;
    insertionIndex = targetIndex + (placement === "after" ? 1 : 0);
  }
  siblings.splice(insertionIndex, 0, dragged);
  try {
    await api("/api/nodes/reorder", {
      method: "POST",
      headers: {"Content-Type": "application/json"},
      body: JSON.stringify({ parentId, ids: siblings.map(node => node.id) }),
    });
    await load();
  } catch (error) {
    alert(error.message);
  }
}

$("#search").addEventListener("input", () => renderSearch());
document.addEventListener("keydown", event => {
  if (document.querySelector("dialog[open], #docker-shell-picker:popover-open") || event.isComposing || event.ctrlKey || event.metaKey || event.altKey) return;
  const search = $("#search");
  if (event.target === search) return;
  const target = event.target;
  if (event.key === " " && target instanceof Element && target.closest("button, summary")) return;
  if (target instanceof Element && target.closest("input, textarea, select, [contenteditable='true']")) return;

  if (event.key === "Backspace") {
    event.preventDefault();
    search.value = search.value.slice(0, -1);
  } else if (Array.from(event.key).length === 1 && event.key >= " ") {
    event.preventDefault();
    search.value += event.key;
  } else {
    return;
  }
  search.focus();
  search.setSelectionRange(search.value.length, search.value.length);
  renderSearch();
}, true);
document.addEventListener("keydown", event => {
  if (event.key !== "Escape" || !$("#search").value) return;
  const target = event.target;
  const inSearchResults = target instanceof Element && target.closest("#search-site-row, #search-results");
  if (target !== $("#search") && !inSearchResults) return;
  event.preventDefault();
  $("#search").value = "";
  $("#search").focus();
  renderSearch();
});
$("#search").addEventListener("keydown", event => {
  if (event.key === "ArrowDown") {
    const firstSearchSite = $("#search-site-row .search-site-button");
    const firstResult = firstSearchResult();
    const target = firstSearchSite || firstResult;
    if (target) {
      event.preventDefault();
      target.focus();
    }
    return;
  }
  if (event.key !== "Enter") return;
  const query = $("#search").value.trim();
  const site = searchSites.find(item => item.enabled && item.default);
  if (!query || !site) return;
  event.preventDefault();
  window.open(site.url.replaceAll("%s", encodeURIComponent(query)), "_blank", "noopener,noreferrer");
});
$("#clear-search").onclick = () => { $("#search").value = ""; $("#search").focus(); renderSearch(); };
window.addEventListener("DOMContentLoaded", () => $("#search").focus());

$("#open-import-export-settings").onclick = () => $("#import-dialog").showModal();
$("#delete-all-bookmarks").onclick = async () => {
  if (!confirm("Permanently delete every bookmark and folder from Simplemark? This cannot be undone. Your settings, widgets, backgrounds, and other application data will remain.")) return;
  const button = $("#delete-all-bookmarks");
  button.disabled = true;
  try {
    const result = await api("/api/nodes", { method: "DELETE" });
    await load();
    alert(`Deleted ${result.count} bookmarks and folders.`);
  } catch (error) {
    alert(`Could not delete bookmarks: ${error.message}`);
  } finally {
    button.disabled = false;
  }
};
$("#import-button").onclick = async () => {
  const file = $("#import-file").files[0];
  if (!file) return;
  const form = new FormData();
  form.append("file", file);
  try {
    const result = await api("/api/import", { method:"POST", body:form });
    $("#import-dialog").close();
    await load();
    alert(`Imported ${result.count} bookmarks and folders. Skipped ${result.skipped} unsupported bookmarks.`);
  } catch (error) {
    alert(error.message);
  }
};
$("#export-button").onclick = () => { location.href = "/api/export"; };

$("#export-backup").onclick = () => {
  location.href = "/api/backup";
};
$("#restore-backup").onclick = async () => {
  const file = $("#restore-backup-file").files[0];
  if (!file) {
    alert("Select a backup ZIP to restore.");
    return;
  }
  if (!confirm("Replace all application data with this backup? New backups replace the website login; older backups keep it. This cannot be undone.")) return;
  const form = new FormData();
  form.append("file", file);
  const button = $("#restore-backup");
  button.disabled = true;
  try {
    await api("/api/backup", { method: "POST", body: form });
    location.reload();
  } catch (error) {
    alert(`Restore failed: ${error.message}`);
    button.disabled = false;
  }
};

$("#settings-button").onclick = async () => {
  await openSettings();
  $("#settings-dialog").showModal();
};

const mobileActionsButton = $("#mobile-actions-button");
const mobileActions = $(".actions");
mobileActionsButton.onclick = event => {
  event.stopPropagation();
  const open = mobileActions.classList.toggle("is-open");
  mobileActionsButton.setAttribute("aria-expanded", String(open));
};
document.addEventListener("click", event => {
  if (event.target.closest("#mobile-actions-button") || event.target.closest(".actions")) return;
  mobileActions.classList.remove("is-open");
  mobileActionsButton.setAttribute("aria-expanded", "false");
});
for (const button of mobileActions.querySelectorAll("button")) {
  button.addEventListener("click", () => {
    mobileActions.classList.remove("is-open");
    mobileActionsButton.setAttribute("aria-expanded", "false");
  });
}

async function openSettings() {
  settings = await api("/api/settings");
  searchSites = parseSearchSites(settings.search_sites);
  loadDockerSettings();
  $("#auth-username").value = settings.auth_username || "";
  $("#auth-current-password").value = "";
  $("#auth-password").value = "";
  updateAuthenticationControls();
  $("#background-mode").value = settings.background_mode || "color";
  $("#background-color").value = settings.background_color || "#111827";
  $("#background-opacity").value = settings.background_opacity ?? 100;
  $("#wallpaper-brightness").value = settings.wallpaper_brightness ?? 100;
  $("#theme-mode").value = appearanceTheme();
  setAppearanceControls(appearanceValues(appearanceTheme(), settings));
  $("#folder-monochrome-color").value = settings.folder_monochrome_color || "#ffffff";
  $("#bookmark-text-color").value = settings.bookmark_text_color || "#ffffff";
  $("#folder-text-color").value = settings.folder_text_color || "#ffffff";
  $("#bookmark-spacing").value = settings.bookmark_spacing || "normal";
  $("#bookmark-position").value = settings.bookmark_position || "top";
  $("#bookmark-panel-height").value = String(bookmarkPanelHeight());
  $("#bookmark-panel-height").max = widgets.some(widget => widget.page === 0 && widget.side === "bottom") ? "80" : "100";
  $("#bookmark-panel-height-value").textContent = `${$("#bookmark-panel-height").value}%`;
  $("#widget-page-count").value = settings.widget_pages || "0";
  $("#toggle-bookmark-folders").checked = settings.toggle_bookmark_folders === "true";
  $("#widget-icon-style").value = settings.widget_icon_style || "colored";
  $("#widget-font-size").value = settings.widget_font_size || "15";
  $("#widget-health").checked = settings.widget_health === "true";
  $("#widget-unhealthy-only").checked = settings.widget_unhealthy_only === "true";
  $("#widget-refresh-interval").value = settings.widget_refresh_interval ?? "10";
  $("#background-opacity-value").textContent = `${$("#background-opacity").value}%`;
  $("#wallpaper-brightness-value").textContent = `${$("#wallpaper-brightness").value}%`;
  updateThemeSettings();
  $("#widget-font-size-value").textContent = `${$("#widget-font-size").value}px`;
  await renderBackgrounds();
  renderSearchSites();
  renderWidgetTypeOptions();
  selectSettingsTab("general");
  $("#default-icon-preview").textContent = settings.default_icon ? "Custom bookmark fallback icon selected" : "Using project default icon";
  $("#web-icon-preview").textContent = settings.web_icon ? "Custom webpage icon selected" : "Using project default tab icon";
  updateBackgroundSettings();
}

function updateAuthenticationControls() {
  $("#auth-username").required = true;
  $("#auth-password").placeholder = "Leave blank unless changing credentials";
  $("#logout-button").hidden = settings.auth_enabled !== "true";
}

$("#logout-button").addEventListener("click", async () => {
  try {
    await fetch("/logout", {method:"POST"});
    window.location.replace("/login");
  } catch (error) {
    alert(error.message);
  }
});

function selectSettingsTab(tabName) {
  for (const button of document.querySelectorAll("[data-settings-tab]")) {
    const selected = button.dataset.settingsTab === tabName;
    button.setAttribute("aria-selected", String(selected));
  }
  $("#general-settings-panel").hidden = tabName !== "general";
  $("#appearance-settings-panel").hidden = tabName !== "appearance";
  $("#bookmarks-settings-panel").hidden = tabName !== "bookmarks";
  $("#search-settings-panel").hidden = tabName !== "search";
  $("#widgets-settings-panel").hidden = tabName !== "widgets";
  $("#docker-settings-panel").hidden = tabName !== "docker";
}

document.querySelectorAll("[data-settings-tab]").forEach(button => {
  button.addEventListener("click", () => selectSettingsTab(button.dataset.settingsTab));
});

function renderSearchSites() {
  const list = $("#search-site-list");
  list.replaceChildren();
  for (const [index, site] of searchSites.entries()) {
    const row = document.createElement("div");
    row.className = "search-site-setting";

    const url = document.createElement("input");
    url.type = "text";
    url.value = site.url;
    url.placeholder = "https://example.com/search?q=%s";
    url.setAttribute("aria-label", "Search URL template");
    url.addEventListener("input", () => { site.url = url.value; });

    const enabledLabel = document.createElement("label");
    enabledLabel.className = "search-site-enabled";
    const enabled = document.createElement("input");
    enabled.type = "checkbox";
    enabled.checked = site.enabled;
    enabled.addEventListener("change", () => {
      site.enabled = enabled.checked;
      if (!site.enabled && site.default) {
        site.default = false;
        const nextDefault = searchSites.find(item => item.enabled);
        if (nextDefault) nextDefault.default = true;
      }
      renderSearchSites();
    });
    enabledLabel.append(enabled, document.createTextNode("Enabled"));

    const defaultLabel = document.createElement("label");
    defaultLabel.className = "search-site-default";
    const defaultInput = document.createElement("input");
    defaultInput.type = "radio";
    defaultInput.name = "default-search-site";
    defaultInput.checked = site.default;
    defaultInput.disabled = !site.enabled;
    defaultInput.addEventListener("change", () => {
      if (!defaultInput.checked) return;
      for (const item of searchSites) item.default = item === site;
      renderSearchSites();
    });
    defaultLabel.append(defaultInput, document.createTextNode("Default"));

    const orderControls = document.createElement("div");
    orderControls.className = "search-site-order";
    for (const [direction, label, symbol] of [[-1, "up", "↑"], [1, "down", "↓"]]) {
      const move = document.createElement("button");
      move.type = "button";
      move.textContent = symbol;
      move.title = `Move search site ${label}`;
      move.setAttribute("aria-label", `Move search site ${label}`);
      move.disabled = index + direction < 0 || index + direction >= searchSites.length;
      move.addEventListener("click", () => {
        const target = index + direction;
        [searchSites[index], searchSites[target]] = [searchSites[target], searchSites[index]];
        renderSearchSites();
        const newRow = list.children[target];
        const buttons = newRow.querySelectorAll(".search-site-order button");
        const preferred = direction < 0 ? 0 : 1;
        (buttons[preferred].disabled ? buttons[1 - preferred] : buttons[preferred]).focus();
      });
      orderControls.appendChild(move);
    }

    const remove = document.createElement("button");
    remove.type = "button";
    remove.className = "search-site-remove";
    remove.textContent = "×";
    remove.title = "Remove search site";
    remove.setAttribute("aria-label", "Remove search site");
    remove.addEventListener("click", () => {
      searchSites = searchSites.filter(item => item !== site);
      renderSearchSites();
    });

    row.append(url, enabledLabel, defaultLabel, orderControls, remove);
    list.appendChild(row);
  }
}

function renderWidgetTypeOptions() {
  const select = $("#widget-type-select");
  const selected = select.value;
  select.replaceChildren();
  const definitions = [...widgetCatalog].sort((a, b) => a.name.localeCompare(b.name, undefined, {sensitivity: "base"}));
  for (const definition of definitions) {
    if (definition.type === "shortcut") continue;
    const option = document.createElement("option");
    option.value = definition.type;
    option.textContent = definition.name;
    select.appendChild(option);
  }
  if ([...select.options].some(option => option.value === selected)) select.value = selected;
}

async function uploadWidgetIcon(widgetId, file) {
  const form = new FormData();
  form.append("file", file);
  return api(`/api/widgets/${encodeURIComponent(widgetId)}/icon`, {method:"POST", body:form});
}

async function resetWidgetIcon(widgetId) {
  return api(`/api/widgets/${encodeURIComponent(widgetId)}/icon`, {method:"DELETE"});
}

function addWidgetFormControl(parent, option, value = "") {
  const label = document.createElement("label");
  label.dataset.widgetOption = option.name;
  const savedValue = value === "" ? option.default || "" : value;
  const isCheckbox = option.type === "checkbox";
  const isPeekable = option.type === "password" || option.secret;
  if (isCheckbox) {
    label.className = "widget-option-checkbox";
  } else {
    const caption = document.createElement("span");
    caption.textContent = option.label;
    if (option.tooltip) {
      const helpIcon = document.createElement("span");
      helpIcon.setAttribute("aria-hidden", "true");
      helpIcon.textContent = " ⓘ";
      caption.appendChild(helpIcon);
    }
    label.appendChild(caption);
  }
  const input = document.createElement(
    isPeekable ? "input" : option.type === "select" ? "select" :
      option.type === "textarea" ? "textarea" : "input",
  );
  input.name = option.name;
  if (isPeekable) {
    input.id = `widget-password-${option.name}`;
    input.type = "password";
  }
  if (isCheckbox) {
    input.type = "checkbox";
    input.checked = savedValue === "true";
    label.append(input, document.createTextNode(option.label));
  } else if (option.type === "select") {
    for (const choice of option.choices || []) {
      const optionElement = document.createElement("option");
      optionElement.value = choice;
      optionElement.textContent = choice;
      input.appendChild(optionElement);
    }
    input.value = savedValue || option.choices?.[0] || "";
    label.appendChild(input);
  } else {
    if (option.type !== "textarea" && !isPeekable) input.type = option.type;
    input.value = savedValue;
    input.autocomplete = option.secret ? "new-password" : "off";
    if (option.placeholder) input.placeholder = option.placeholder;
    if (option.type === "number") {
      if (option.min !== undefined) input.min = String(option.min);
      if (option.max !== undefined) input.max = String(option.max);
      if (option.step !== undefined) input.step = String(option.step);
    }
    if (isPeekable) {
      const wrapper = document.createElement("span");
      wrapper.className = "password-input-wrap";
      const peek = document.createElement("button");
      peek.type = "button";
      peek.className = "password-peek";
      peek.dataset.passwordPeekFor = input.id;
      peek.dataset.passwordLabel = option.label;
      peek.textContent = "Show";
      peek.setAttribute("aria-label", `Show ${option.label}`);
      peek.setAttribute("aria-pressed", "false");
      peek.title = `Show ${option.label}`;
      wrapper.append(input, peek);
      label.appendChild(wrapper);
    } else {
      label.appendChild(input);
    }
  }
  if (option.required && !(option.secret && (editingWidgetId || cloningWidget))) input.required = true;
  if (option.secret && (editingWidgetId || cloningWidget)) {
    input.placeholder = "Leave blank to keep the saved value";
  }
  if (option.tooltip) {
    const tooltip = document.createElement("span");
    tooltip.className = "widget-option-tooltip";
    tooltip.id = `widget-option-tooltip-${option.name}`;
    tooltip.setAttribute("role", "tooltip");
    tooltip.textContent = option.tooltip;
    input.setAttribute("aria-label", option.label);
    input.setAttribute("aria-describedby", tooltip.id);
    label.classList.add("widget-option-with-tooltip");
    label.appendChild(tooltip);
  }
  parent.appendChild(label);
}

function createFieldDragHandle() {
  const handle = document.createElement("span");
  handle.className = "field-drag-handle";
  handle.title = "Drag to reorder";
  handle.setAttribute("aria-label", "Drag to reorder");
  handle.addEventListener("click", event => event.preventDefault());
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", "M11 18c0 1.1-.9 2-2 2s-2-.9-2-2 .9-2 2-2 2 .9 2 2zm-2-8c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm0-6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm6 4c1.1 0 2-.9 2-2s-.9-2-2-2-2 .9-2 2 .9 2 2 2zm0 2c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2zm0 6c-1.1 0-2 .9-2 2s.9 2 2 2 2-.9 2-2-.9-2-2-2z");
  svg.appendChild(path);
  handle.appendChild(svg);
  return handle;
}

// Rows become draggable only while the handle is pressed, so text inputs stay usable.
function makeFieldRowSortable(list, row, handle) {
  handle.addEventListener("pointerdown", () => { row.draggable = true; });
  row.addEventListener("dragstart", event => {
    if (!row.draggable) return;
    event.stopPropagation();
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", "");
    row.classList.add("field-dragging");
    list.fieldDragRow = row;
  });
  row.addEventListener("dragend", () => {
    row.draggable = false;
    row.classList.remove("field-dragging");
    list.fieldDragRow = null;
    for (const item of list.children) item.classList.remove("field-drop-before", "field-drop-after");
  });
  row.addEventListener("dragover", event => {
    const dragged = list.fieldDragRow;
    if (!dragged || dragged === row) return;
    event.preventDefault();
    const bounds = row.getBoundingClientRect();
    const before = event.clientY < bounds.top + bounds.height / 2;
    row.classList.toggle("field-drop-before", before);
    row.classList.toggle("field-drop-after", !before);
  });
  row.addEventListener("dragleave", () => row.classList.remove("field-drop-before", "field-drop-after"));
  row.addEventListener("drop", event => {
    const dragged = list.fieldDragRow;
    if (!dragged || dragged === row) return;
    event.preventDefault();
    event.stopPropagation();
    const before = row.classList.contains("field-drop-before");
    row.classList.remove("field-drop-before", "field-drop-after");
    list.insertBefore(dragged, before ? row : row.nextSibling);
  });
}

function addStockSymbols(parent, value = "") {
  const heading = document.createElement("h3");
  heading.textContent = "Stock symbols (up to 20, drag to reorder)";
  const list = document.createElement("div");
  list.className = "widget-field-options";
  const add = document.createElement("button");
  add.type = "button";
  add.className = "secondary-button";
  add.textContent = "Add stock";
  const addRow = symbol => {
    const row = document.createElement("div");
    row.className = "stock-symbol-row";
    const handle = createFieldDragHandle();
    const input = document.createElement("input");
    input.name = "stock-symbol";
    input.required = true;
    input.pattern = "[^,]+";
    input.placeholder = "NASDAQ";
    input.setAttribute("aria-label", "Stock symbol");
    input.value = symbol.trim();
    const remove = document.createElement("button");
    remove.type = "button";
    remove.className = "secondary-button";
    remove.textContent = "Remove";
    remove.onclick = () => {
      if (list.children.length === 1) {
        input.value = "";
        input.focus();
      } else row.remove();
      add.disabled = false;
    };
    row.append(handle, input, remove);
    makeFieldRowSortable(list, row, handle);
    list.appendChild(row);
    add.disabled = list.children.length >= 20;
    return input;
  };
  for (const symbol of value.split(",")) addRow(symbol);
  add.onclick = () => addRow("").focus();
  parent.append(heading, list, add);
}

function addWidgetFieldOptions(section, definition, widget) {
  const heading = document.createElement("h3");
  const stocks = definition.type === "stocks";
  heading.textContent = stocks ? "Displayed columns (drag to reorder)" : "Displayed fields (choose up to 4, drag to reorder)";
  const help = document.createElement("p");
  help.className = "settings-help";
  help.textContent = definition.fieldHelp || "Choose which values appear on this widget.";
  const list = document.createElement("div");
  list.className = "widget-field-options";
  if (definition.type === "customapi") {
    list.classList.add("customapi-field-list");
    const formats = ["text", "number", "float", "percent", "duration", "bytes", "bitrate", "size", "date", "relativeDate"];
    const addRow = field => {
      if (list.children.length >= 4) return;
      const row = document.createElement("div");
      row.className = "customapi-field-row";
      const controls = document.createElement("div");
      controls.className = "customapi-field-controls";
      const labelInput = document.createElement("input");
      labelInput.type = "text";
      labelInput.name = "customapi-field-label";
      labelInput.placeholder = "Label";
      labelInput.maxLength = 60;
      labelInput.value = field?.label || "";
      const pathInput = document.createElement("input");
      pathInput.type = "text";
      pathInput.name = "customapi-field-path";
      pathInput.placeholder = "JSON path";
      pathInput.maxLength = 200;
      pathInput.value = field?.path || "";
      const formatSelect = document.createElement("select");
      formatSelect.name = "customapi-field-format";
      for (const format of formats) {
        const option = document.createElement("option");
        option.value = format;
        option.textContent = format;
        formatSelect.appendChild(option);
      }
      formatSelect.value = field?.format || "text";
      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "secondary-button";
      remove.textContent = "Remove";
      remove.onclick = () => {
        row.remove();
        add.disabled = list.children.length >= 4;
      };
      const handle = createFieldDragHandle();
      controls.append(handle, labelInput, pathInput, formatSelect, remove);
      const advanced = document.createElement("details");
      advanced.className = "customapi-field-advanced";
      const summary = document.createElement("summary");
      summary.textContent = "Advanced formatting options (JSON)";
      const optionsInput = document.createElement("textarea");
      optionsInput.name = "customapi-field-options";
      optionsInput.placeholder = '{"prefix":"$","scale":0.001}';
      optionsInput.value = field?.options ? JSON.stringify(field.options) : "";
      advanced.append(summary, optionsInput);
      row.append(controls, advanced);
      makeFieldRowSortable(list, row, handle);
      list.appendChild(row);
      add.disabled = list.children.length >= 4;
    };
    const add = document.createElement("button");
    add.type = "button";
    add.className = "secondary-button";
    add.textContent = "Add field";
    add.onclick = () => addRow(null);
    for (const field of (widget?.fields || []).slice(0, 4)) addRow(field);
    if (!list.childElementCount) addRow(null);
    section.append(heading, help, list, add);
    return;
  }
  const fields = new Map();
  const isKubernetes = definition.type === "portainer" &&
    (document.querySelector("#widget-form [name='kubernetes']")?.checked ?? widget?.options?.kubernetes === "true");
  const candidateFields = [
    ...(definition.defaultFields || []), ...(definition.optionalFields || []), ...(widget?.fields || []),
  ].filter(field => {
    if (definition.type !== "portainer") return true;
    return isKubernetes
      ? ["applications", "services", "namespaces"].includes(field.path)
      : ["running", "stopped", "total"].includes(field.path);
  });
  for (const field of candidateFields) {
    if (field.label && field.path && !fields.has(field.path)) fields.set(field.path, field);
  }
  const selection = widget ? widget.fields || [] : definition.defaultFields || [];
  const savedOrder = (stocks ? selection : selection.slice(0, 4)).map(field => field.path);
  const selectedFields = new Set(savedOrder);
  if (!fields.size) {
    const empty = document.createElement("p");
    empty.className = "settings-help";
    empty.textContent = "This widget does not provide selectable fields.";
    list.appendChild(empty);
  }
  const updateAvailability = () => {
    if (stocks) return;
    const checkedCount = list.querySelectorAll("input:checked").length;
    for (const input of list.querySelectorAll("input")) input.disabled = !input.checked && checkedCount >= 4;
  };
  // Selected fields come first, in their saved order, so the list mirrors the widget.
  const orderedFields = [
    ...savedOrder.filter(path => fields.has(path)).map(path => fields.get(path)),
    ...[...fields.values()].filter(field => !savedOrder.includes(field.path)),
  ];
  for (const field of orderedFields) {
    const label = document.createElement("label");
    label.className = "widget-field-option";
    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";
    checkbox.name = "widget-field";
    checkbox.dataset.label = field.label;
    checkbox.dataset.path = field.path;
    checkbox.checked = selectedFields.has(field.path);
    checkbox.addEventListener("change", updateAvailability);
    const text = document.createElement("span");
    text.textContent = field.label;
    const handle = createFieldDragHandle();
    label.append(handle, checkbox, text);
    makeFieldRowSortable(list, label, handle);
    list.appendChild(label);
  }
  updateAvailability();
  section.append(heading, help, list);
}

function openWidgetTypeDialog(page = selectedWidgetPage(), side = page === 0 || page === DOCKER_WIDGET_PAGE ? "left" : "") {
  pendingWidgetPage = page;
  pendingWidgetSide = side;
  $("#widget-type-dialog").showModal();
}

function openWidgetDialog(type, widget = null, page = pendingWidgetPage, clone = false) {
  const definition = widgetCatalog.find(item => item.type === type);
  if (!definition) {
    alert("That widget type is not available.");
    return;
  }
  cloningWidget = clone ? widget : null;
  editingWidgetId = clone ? null : widget?.id || null;
  editingWidgetType = type;
  $("#widget-dialog-title").textContent = clone ? (type === "shortcut" ? "Clone shortcut" : "Clone widget") : widget ? `Edit ${widget.name}` : `Add ${definition.name}`;
  $("#widget-form button[type='submit']").textContent = type === "shortcut" ? "Save shortcut" : "Save widget";
  const formFields = $("#widget-form-fields");
  formFields.replaceChildren();

  const nameLabel = document.createElement("label");
  nameLabel.textContent = type === "disk-space" ? "Label" : type === "shortcut" ? "Shortcut name" : "Widget name";
  const nameInput = document.createElement("input");
  nameInput.name = "widget-name";
  nameInput.value = widgetEditorName(widget?.name || definition.name, clone);
  nameInput.required = true;
  nameInput.maxLength = 120;
  nameLabel.appendChild(nameInput);
  formFields.appendChild(nameLabel);
  if (!["shortcut", "calendar", "weather"].includes(type) &&
      (widget?.healthContainer || widget?.healthServiceOnly || (settings.widget_health === "true" && settings.docker_enabled === "true"))) {
    const label = document.createElement("label");
    label.textContent = "Health monitoring container";
    const select = document.createElement("select");
    select.name = "health-container";
    const automatic = new Option("Automatic", "");
    select.add(automatic);
    select.add(new Option("Service health only", ":service"));
    const updateSuggestion = () => {
      const match = suggestedHealthContainer(nameInput.value);
      automatic.text = match ? "Automatic · " + match : "Automatic · match widget name";
    };
    nameInput.addEventListener("input", updateSuggestion);
    updateSuggestion();
    const names = new Set((dockerInventory || []).map(c => c.name));
    if (widget?.healthContainer) names.add(widget.healthContainer);
    for (const name of [...names].sort()) {
      select.add(new Option(name, name));
    }
    select.value = widget?.healthServiceOnly ? ":service" : widget?.healthContainer || "";
    label.append(select);
    formFields.append(label);
  }

  const hrefLabel = document.createElement("label");
  hrefLabel.textContent = type === "shortcut" ? "Shortcut link (href)" : "Service link (href)";
  const hrefInput = document.createElement("input");
  hrefInput.name = "widget-href";
  hrefInput.type = "url";
  hrefInput.required = type === "shortcut";
  hrefInput.placeholder = "https://service.example";
  hrefInput.value = widget?.href || "";
  hrefLabel.appendChild(hrefInput);
  if (type !== "disk-space") formFields.appendChild(hrefLabel);

  const layout = document.createElement("div");
  layout.className = "widget-layout-fields";
  const pageLabel = document.createElement("label");
  pageLabel.textContent = "Page";
  const pageSelect = document.createElement("select");
  pageSelect.name = "widget-page";
  const currentPage = widget?.page ?? page;
  const pages = [0, 1, 2, 3, 4];
  if (currentPage === DOCKER_WIDGET_PAGE || settings.docker_enabled === "true") pages.unshift(DOCKER_WIDGET_PAGE);
  for (const value of pages) {
    const option = document.createElement("option");
    option.value = String(value);
    option.textContent = value === DOCKER_WIDGET_PAGE ? "Docker" : value === 0 ? "Home" : String(value - 1);
    pageSelect.appendChild(option);
  }
  pageSelect.value = String(widget?.page ?? page);
  pageLabel.appendChild(pageSelect);
  layout.appendChild(pageLabel);
  for (const [name, label, min, max, fallback] of [
    ["widget-width", "Width (columns)", 1, type === "shortcut" ? 8 : 4, widget?.width || (type === "shortcut" ? 1 : 4)],
    ["widget-height", "Height (rows)", 1, type === "shortcut" ? 6 : 3, widget?.height || (type === "calendar" ? 3 : 1)],
  ]) {
    const sizeLabel = document.createElement("label");
    sizeLabel.textContent = label;
    const sizeSelect = document.createElement("select");
    sizeSelect.name = name;
    for (let value = min; value <= max; value += 1) {
      const option = document.createElement("option");
      option.value = String(value);
      option.textContent = String(value);
      sizeSelect.appendChild(option);
    }
    sizeSelect.value = String(fallback);
    sizeLabel.appendChild(sizeSelect);
    layout.appendChild(sizeLabel);
  }
  formFields.appendChild(layout);

  const iconSection = document.createElement("section");
  const iconHeading = document.createElement("h3");
  iconHeading.textContent = "Custom icon";
  const iconHelp = document.createElement("p");
  iconHelp.className = "settings-help";
  iconHelp.textContent = type === "shortcut"
    ? "Upload an SVG, PNG, JPEG, or GIF. Without a custom icon, the site's favicon is used."
    : "Upload an SVG, PNG, JPEG, or GIF. If no custom icon is set, the global widget icon is used.";
  const iconLabel = document.createElement("label");
  iconLabel.textContent = widget?.customIcon ? "Replace custom icon" : "Upload custom icon";
  const iconInput = document.createElement("input");
  iconInput.name = "widget-custom-icon";
  iconInput.type = "file";
  iconInput.accept = ".svg,image/png,image/jpeg,image/gif";
  iconLabel.appendChild(iconInput);
  iconSection.append(iconHeading, iconHelp, iconLabel);
  if (widget?.customIcon) {
    const removeLabel = document.createElement("label");
    removeLabel.className = "widget-option-checkbox";
    const removeInput = document.createElement("input");
    removeInput.name = "widget-remove-icon";
    removeInput.type = "checkbox";
    const removeText = document.createElement("span");
    removeText.textContent = type === "shortcut"
      ? "Clear custom icon and use the site's favicon"
      : "Remove custom icon and use the global widget icon";
    removeLabel.append(removeInput, removeText);
    removeInput.addEventListener("change", () => {
      if (removeInput.checked) iconInput.value = "";
    });
    iconInput.addEventListener("change", () => {
      if (iconInput.files?.length) removeInput.checked = false;
    });
    iconSection.appendChild(removeLabel);
  }
  if (type !== "calendar" && type !== "weather") formFields.appendChild(iconSection);

  if (type === "calendar" || type === "weather") {
    const help = document.createElement("p");
    help.className = "settings-help";
    help.textContent = definition.fieldHelp;
    formFields.appendChild(help);
  } else if (type === "qbittorrent") {
    const help = document.createElement("p");
    help.className = "settings-help";
    help.textContent = "Authentication is optional. Leave the credentials blank for an unauthenticated API, " +
      "or provide both username and password. An API key can be used instead.";
    formFields.appendChild(help);
  }

  const options = widget?.options || {};
  for (const option of definition.options) {
    if (type === "stocks" && option.name === "symbol") addStockSymbols(formFields, options.symbol ?? option.default);
    else addWidgetFormControl(formFields, option, options[option.name]);
  }
  if (type === "customapi") {
    const updateDisplayOptions = () => {
      const display = formFields.querySelector("[name='display']")?.value || "block";
      const dynamicList = display === "dynamic-list";
      for (const name of ["items_path", "name_path", "label_path", "target", "list_limit"]) {
        const label = formFields.querySelector(`[data-widget-option='${name}']`);
        if (label) label.hidden = !dynamicList;
      }
      const mappings = formFields.querySelector("[data-customapi-mappings]");
      if (mappings) mappings.hidden = dynamicList;
    };
    formFields.querySelector("[name='display']")?.addEventListener("change", updateDisplayOptions);
    updateDisplayOptions();
  }
  if (type === "calendar") {
    const updateICalendarOptions = () => {
      const hasFeed = Boolean(formFields.querySelector("[name='endpoint']")?.value.trim());
      const showName = formFields.querySelector("[name='ical_show_name']");
      const showNameLabel = formFields.querySelector("[data-widget-option='ical_show_name']");
      const nameLabel = formFields.querySelector("[data-widget-option='ical_name']");
      if (showNameLabel) showNameLabel.hidden = !hasFeed;
      if (nameLabel) nameLabel.hidden = !hasFeed || !showName?.checked;
    };
    formFields.querySelector("[name='endpoint']")?.addEventListener("input", updateICalendarOptions);
    formFields.querySelector("[name='ical_show_name']")?.addEventListener("change", updateICalendarOptions);
    updateICalendarOptions();
  }
  if (widget?.hasSecret) {
    const saved = document.createElement("p");
    saved.className = "settings-help";
    saved.textContent = "Saved credentials are retained when their fields are left blank.";
    formFields.appendChild(saved);
  }

  if (!["calendar", "feed", "iframe", "mjpeg", "shortcut", "weather"].includes(type)) {
    const section = document.createElement("section");
    section.className = "widget-metrics-section";
    if (type === "customapi") section.dataset.customapiMappings = "true";
    addWidgetFieldOptions(section, definition, widget);
    formFields.appendChild(section);
    if (type === "portainer") {
      formFields.querySelector("[name='kubernetes']")?.addEventListener("change", () => {
        section.replaceChildren();
        addWidgetFieldOptions(section, definition, widget);
      });
    }
  }

  $("#widget-dialog").showModal();
  nameInput.focus();
}

$("#add-button").onclick = openAddMenu;
$("#add-menu-button").onclick = openAddMenu;
$("#sections-toggle-button").onclick = togglePageSections;
$("#sections-menu-button").onclick = togglePageSections;

function togglePageSections() {
  return toggleAllWidgetSections(selectedWidgetPage());
}

function openAddMenu() {
  const page = selectedWidgetPage();
  $("#add-bookmark-choice").hidden = page !== 0;
  $("#add-folder-choice").hidden = page !== 0;
  $("#add-menu-dialog").showModal();
}

$("#add-bookmark-choice").onclick = () => {
  $("#add-menu-dialog").close();
  openNodeDialog(null, null, false, "bookmark");
};
$("#add-folder-choice").onclick = () => {
  $("#add-menu-dialog").close();
  openNodeDialog(null, null, false, "folder");
};
$("#add-widget-choice").onclick = () => {
  $("#add-menu-dialog").close();
  openWidgetTypeDialog();
};
$("#add-shortcut-choice").onclick = () => {
  $("#add-menu-dialog").close();
  openShortcutDialog();
};
function openShortcutDialog(page = selectedWidgetPage(), side = page === 0 || page === DOCKER_WIDGET_PAGE ? "left" : "") {
  pendingWidgetPage = page;
  pendingWidgetSide = side;
  openWidgetDialog("shortcut", null, page);
}
function openWidgetSectionDialog(section = null, page = selectedWidgetPage(), side = page === 0 || page === DOCKER_WIDGET_PAGE ? "left" : "", clone = false) {
  pendingSectionPage = page;
  pendingSectionSide = side;
  cloningSection = clone ? section : null;
  editingSectionId = clone ? null : section?.id || null;
  $("#widget-section-title").textContent = clone ? "Clone section and contents" : section ? "Edit widget section" : "Add widget section";
  $("#widget-section-name").value = widgetEditorName(section?.name || "", clone);
  $("#widget-section-icon").value = "";
  $("#widget-section-remove-icon").checked = false;
  $("#widget-section-remove-icon-label").hidden = !(section?.customIcon || section?.icon);
  const sectionPage = section?.page ?? page;
  $("#widget-section-docker-option").hidden = sectionPage !== DOCKER_WIDGET_PAGE &&
    settings.docker_enabled !== "true";
  $("#widget-section-page").value = String(sectionPage);
  $("#widget-section-width").value = String(section?.width || 4);
  $("#widget-section-collapsed").checked = Boolean(section?.collapsed);
  $("#widget-section-dialog").showModal();
  $("#widget-section-name").focus();
}

function widgetEditorName(value, clone) {
  let name = clone ? "Clone " : "";
  const encoder = new TextEncoder();
  for (const character of value) {
    if (encoder.encode(name + character).length > 120) break;
    name += character;
  }
  return name;
}

$("#widget-section-remove-icon").addEventListener("change", () => {
  if ($("#widget-section-remove-icon").checked) $("#widget-section-icon").value = "";
});
$("#widget-section-icon").addEventListener("change", () => {
  if ($("#widget-section-icon").files.length) $("#widget-section-remove-icon").checked = false;
});

$("#add-section-choice").onclick = () => {
  $("#add-menu-dialog").close();
  openWidgetSectionDialog();
};
$("#widget-section-form").onsubmit = async event => {
  event.preventDefault();
  const existing = widgets.find(widget => widget.id === editingSectionId);
  const original = existing || cloningSection;
  const page = Number($("#widget-section-page").value);
  const section = {
    ...(existing || {type: "section", width: 4, height: 1}),
    page,
    side: original && page === original.page ? original.side :
      page === 0 || page === DOCKER_WIDGET_PAGE ? (!existing && page === pendingSectionPage ? pendingSectionSide : "left") : "",
    name: $("#widget-section-name").value.trim(),
    icon: $("#widget-section-remove-icon").checked ? "" : (original?.icon || ""),
    width: Number($("#widget-section-width").value),
    collapsed: $("#widget-section-collapsed").checked,
  };
  if (!section.name) {
    alert("Enter a section title.");
    return;
  }
  const iconFile = $("#widget-section-icon").files[0];
  const removeIcon = $("#widget-section-remove-icon").checked;
  let saved;
  try {
    const query = cloningSection ? `?cloneFrom=${encodeURIComponent(cloningSection.id)}${removeIcon ? "&clearIcon=true" : ""}` : "";
    saved = await api(existing ? `/api/widgets/${encodeURIComponent(existing.id)}` : "/api/widgets" + query, {
      method: existing ? "PUT" : "POST",
      headers: {"Content-Type":"application/json"},
      body: JSON.stringify(section),
    });
  } catch (error) {
    alert(error.message);
    return;
  }
  cloningSection = null;
  editingSectionId = saved.id;
  if (existing) widgets = widgets.map(widget => widget.id === saved.id ? saved : widget);
  else widgets.push(saved);
  if (existing && Boolean(existing.collapsed) !== Boolean(saved.collapsed)) {
    rememberUniformSectionState(saved.page);
  }
  try {
    if (iconFile) await uploadWidgetIcon(saved.id, iconFile);
    else if (removeIcon && existing?.customIcon) await resetWidgetIcon(saved.id);
  } catch (error) {
    try {
      await load();
    } catch (refreshError) {
      alert(`Section settings were saved, but the custom icon could not be updated: ${error.message}. The dashboard could not be refreshed: ${refreshError.message}`);
      return;
    }
    alert(`Section settings were saved, but the custom icon could not be updated: ${error.message}`);
    return;
  }
  $("#widget-section-dialog").close();
  editingSectionId = null;
  try {
    await load();
  } catch (error) {
    alert(`Section settings were saved, but the dashboard could not be refreshed: ${error.message}`);
  }
};
async function deleteWidgetSection(contents) {
  const section = widgets.find(widget => widget.id === deletingSectionId && widget.type === "section");
  if (!section) return;
  try {
    await api(`/api/widgets/${encodeURIComponent(section.id)}?contents=${contents}`, {method: "DELETE"});
    if (contents === "delete") {
      for (const widget of widgets.filter(item => item.sectionId === section.id)) invalidateWidgetCache(widget);
    }
    $("#widget-section-delete-dialog").close();
    deletingSectionId = null;
    await load();
  } catch (error) {
    alert(error.message);
  }
}
$("#delete-section-keep").onclick = () => deleteWidgetSection("keep");
$("#delete-section-contents").onclick = () => deleteWidgetSection("delete");
$("#create-widget-button").onclick = () => openWidgetTypeDialog();
$("#choose-widget-type").onclick = () => {
  const type = $("#widget-type-select").value;
  $("#widget-type-dialog").close();
  openWidgetDialog(type, null, pendingWidgetPage);
};
$("#widget-form").onsubmit = async event => {
  event.preventDefault();
  const form = event.currentTarget;
  const read = name => form.elements.namedItem(name)?.value ?? "";
  const existing = widgets.find(widget => widget.id === editingWidgetId);
  const type = existing?.type || editingWidgetType;
  let fieldOptionsError = "";
  const fields = type === "customapi"
    ? read("display") === "dynamic-list" ? [] : [...form.querySelectorAll(".customapi-field-row")].map(row => {
      let fieldOptions = {};
      const rawOptions = row.querySelector("[name='customapi-field-options']").value.trim();
      if (rawOptions) {
        try {
          fieldOptions = JSON.parse(rawOptions);
          if (!fieldOptions || Array.isArray(fieldOptions) || typeof fieldOptions !== "object") {
            fieldOptionsError = "Custom API formatting options must be a JSON object.";
            fieldOptions = {};
          }
        } catch {
          fieldOptionsError = "Custom API formatting options must be valid JSON.";
        }
      }
      return {
        label: row.querySelector("[name='customapi-field-label']").value.trim(),
        path: row.querySelector("[name='customapi-field-path']").value.trim(),
        format: row.querySelector("[name='customapi-field-format']").value,
        ...(Object.keys(fieldOptions).length ? {options: fieldOptions} : {}),
      };
    }).filter(field => field.label || field.path)
    : [...form.querySelectorAll("[name='widget-field']:checked")].map(input => ({
    label: input.dataset.label,
    path: input.dataset.path,
  }));
  if (fieldOptionsError) {
    alert(fieldOptionsError);
    return;
  }
  if (type !== "stocks" && fields.length > 4) {
    alert("Select no more than four displayed fields.");
    return;
  }
  const options = {};
  for (const option of widgetCatalog.find(item => item.type === type)?.options || []) {
    const control = form.elements.namedItem(option.name);
    options[option.name] = option.type === "checkbox"
      ? String(control?.checked ?? option.default === "true")
      : String(control?.value ?? "").trim();
  }
  if (type === "stocks") {
    options.symbol = [...form.querySelectorAll("[name='stock-symbol']")].map(input => input.value.trim().toUpperCase()).join(",");
  }
  const page = Number(read("widget-page"));
  const original = existing || cloningWidget;
  let side = original?.side || "";
  if (page === 0 && !(original?.page === page && original.sectionId)) side = side || pendingWidgetSide || "left";
  if (page === DOCKER_WIDGET_PAGE && original?.page !== page) {
    side = (original?.side || pendingWidgetSide) === "right" ? "right" : "left";
  }
  const healthChoice = form.elements.namedItem("health-container")?.value || "";
  const widget = {
    ...(existing || {}),
    type,
    name: read("widget-name").trim(),
    healthContainer: healthChoice === ":service" ? "" : healthChoice,
    healthServiceOnly: healthChoice === ":service",
    page,
    href: read("widget-href").trim(),
    width: Number(read("widget-width")),
    height: Number(read("widget-height")),
    side,
    sectionId: original?.page === page && (original.side || "") === side ? original.sectionId || "" : "",
    fields,
    options,
  };
  const customIconFile = form.elements.namedItem("widget-custom-icon")?.files?.[0];
  const removeCustomIcon = Boolean(form.elements.namedItem("widget-remove-icon")?.checked);
  let clonedIcon = null;
  let saved;
  try {
    if (cloningWidget?.customIcon && !customIconFile && !removeCustomIcon) {
      const response = await apiResponse(`/api/widgets/${encodeURIComponent(cloningWidget.id)}/icon`);
      clonedIcon = await response.blob();
    }
    if (editingWidgetId) {
      const existing = widgets.find(widget => widget.id === editingWidgetId);
      invalidateWidgetCache(existing);
      saved = await api(`/api/widgets/${encodeURIComponent(editingWidgetId)}`, {
        method: "PUT", headers: {"Content-Type":"application/json"}, body: JSON.stringify(widget),
      });
    } else {
      const query = cloningWidget ? `?cloneFrom=${encodeURIComponent(cloningWidget.id)}` : "";
      saved = await api("/api/widgets" + query, {
        method: "POST", headers: {"Content-Type":"application/json"}, body: JSON.stringify(widget),
      });
      invalidateWidgetCache(saved);
    }
  } catch (error) {
    alert(error.message);
    return;
  }
  editingWidgetId = saved.id;
  try {
    if (customIconFile) await uploadWidgetIcon(saved.id, customIconFile);
    else if (clonedIcon) await uploadWidgetIcon(saved.id, clonedIcon);
    else if (removeCustomIcon) await resetWidgetIcon(saved.id);
  } catch (error) {
    try {
      await load();
    } catch (refreshError) {
      alert(`Widget settings were saved, but the dashboard could not be refreshed: ${refreshError.message}`);
      return;
    }
    alert(`Widget settings were saved, but the custom icon could not be updated: ${error.message}`);
    return;
  }
  $("#widget-dialog").close();
  editingWidgetId = null;
  editingWidgetType = "";
  cloningWidget = null;
  pendingWidgetPage = Number(widget.page);
  pendingWidgetSide = widget.side || "";
  try {
    await load();
  } catch (error) {
    alert(`Widget settings were saved, but the dashboard could not be refreshed: ${error.message}`);
  }
};

$("#add-search-site").addEventListener("click", () => {
  searchSites.push({ url: "", enabled: true, default: false });
  renderSearchSites();
  const inputs = $("#search-site-list").querySelectorAll("input[type='text']");
  inputs[inputs.length - 1]?.focus();
});

["background-opacity","wallpaper-brightness","widget-font-size"].forEach(id => {
  $(`#${id}`).addEventListener("input", () => {
    if (id === "background-opacity") $("#background-opacity-value").textContent = `${$(`#${id}`).value}%`;
    if (id === "wallpaper-brightness") $("#wallpaper-brightness-value").textContent = `${$(`#${id}`).value}%`;
    if (id === "widget-font-size") $("#widget-font-size-value").textContent = `${$(`#${id}`).value}px`;
  });
});

$("#bookmark-panel-height").addEventListener("input", () => {
  $("#bookmark-panel-height-value").textContent = `${$("#bookmark-panel-height").value}%`;
});

async function renderBackgrounds() {
  const names = await api("/api/backgrounds");
  const grid = $("#background-grid");
  grid.innerHTML = "";
  for (const name of names) {
    const thumb = document.createElement("div");
    thumb.className = `background-thumb${settings.background === name ? " selected" : ""}`;
    thumb.style.backgroundImage = `url("/backgrounds/${encodeURIComponent(name)}")`;
    thumb.onclick = () => {
      settings.background = name;
      grid.querySelectorAll(".background-thumb").forSelected = null;
      grid.querySelectorAll(".background-thumb").forEach(item => item.classList.remove("selected"));
      thumb.classList.add("selected");
    };
    const remove = document.createElement("button");
    remove.type = "button";
    remove.textContent = "×";
    remove.onclick = async event => {
      event.stopPropagation();
      await api(`/api/backgrounds/${encodeURIComponent(name)}`, { method:"DELETE" });
      if (settings.background === name) settings.background = "";
      await renderBackgrounds();
    };
    thumb.appendChild(remove);
    grid.appendChild(thumb);
  }
}

function bindFileUpload(input, upload) {
  input.addEventListener("change", async () => {
    const file = input.files[0];
    if (!file) return;
    input.disabled = true;
    try {
      await upload(file);
    } catch (error) {
      alert(`Upload failed: ${error.message}`);
    } finally {
      input.disabled = false;
    }
  });
}

bindFileUpload($("#background-upload"), async file => {
  const form = new FormData();
  form.append("file", file);
  const result = await api("/api/backgrounds", {method:"POST", body:form});
  settings.background = result.name;
  $("#background-mode").value = "image";
  updateBackgroundSettings();
  await renderBackgrounds();
});

bindFileUpload($("#default-icon-upload"), async file => {
  const form = new FormData();
  form.append("file", file);
  const result = await api("/api/icons", {method:"POST", body:form});
  settings.default_icon = result.url;
  $("#default-icon-preview").textContent = "Default icon selected";
});

bindFileUpload($("#web-icon-upload"), async file => {
  const form = new FormData();
  form.append("file", file);
  const result = await api("/api/icons", {method:"POST", body:form});
  settings.web_icon = result.url;
  $("#web-icon-preview").textContent = "Custom webpage icon selected";
  $("#page-icon").href = result.url;
});

$("#reset-default-icon").onclick = () => {
  settings.default_icon = "";
  $("#default-icon-preview").textContent = "Using project default icon";
};

$("#reset-web-icon").onclick = () => {
  settings.web_icon = "";
  $("#page-icon").href = BUILTIN_ICON_URL;
  $("#web-icon-preview").textContent = "Using project default tab icon";
};

async function saveSettings(closeAfterSave) {
  const previousAuthUsername = settings.auth_username || "";
  const nextAuthUsername = $("#auth-username").value.trim();
  const authPassword = $("#auth-password").value;
  const authCurrentPassword = $("#auth-current-password").value;
  const authChanged = previousAuthUsername !== nextAuthUsername || authPassword !== "";
  if (authChanged && (!authCurrentPassword || !authPassword)) {
    alert("Enter the current password and desired password to change credentials.");
    return;
  }
  const payload = {
    ...dockerSettingsPayload(),
    auth_username: nextAuthUsername,
    auth_password: authPassword,
    auth_current_password: authCurrentPassword,
    search_sites: JSON.stringify(searchSites),
    background: settings.background || "",
    background_mode: $("#background-mode").value,
    background_color: $("#background-color").value,
    background_opacity: $("#background-opacity").value,
    wallpaper_brightness: $("#wallpaper-brightness").value,
    appearance_theme: $("#theme-mode").value,
    ...appearanceDraft(),
    folder_monochrome_color: $("#folder-monochrome-color").value,
    bookmark_text_color: $("#bookmark-text-color").value,
    folder_text_color: $("#folder-text-color").value,
    bookmark_spacing: $("#bookmark-spacing").value,
    bookmark_position: $("#bookmark-position").value,
    bookmark_panel_height: $("#bookmark-panel-height").value,
    default_icon: settings.default_icon || "",
    web_icon: settings.web_icon || "",
    widget_pages: $("#widget-page-count").value,
    toggle_bookmark_folders: String($("#toggle-bookmark-folders").checked),
    widget_icon_style: $("#widget-icon-style").value,
    widget_font_size: $("#widget-font-size").value,
    widget_health: String($("#widget-health").checked),
    widget_unhealthy_only: String($("#widget-unhealthy-only").checked),
    widget_refresh_interval: $("#widget-refresh-interval").value,
  };
  try {
    settings = await api("/api/settings", { method:"PUT", headers:{"Content-Type":"application/json"}, body:JSON.stringify(payload) });
    $("#auth-password").value = "";
    $("#auth-current-password").value = "";
    updateAuthenticationControls();
    if (authChanged) {
      window.location.replace("/");
      return;
    }
    searchSites = parseSearchSites(settings.search_sites);
    applySettings();
    render();
    if (closeAfterSave) $("#settings-dialog").close();
  } catch (error) {
    alert(error.message);
  }
}

$("#settings-form").onsubmit = async event => {
  event.preventDefault();
  await saveSettings(true);
};

$("#apply-settings").onclick = async () => {
  const form = $("#settings-form");
  if (!form.reportValidity()) return;
  await saveSettings(false);
};

function appearanceDraft() {
  return Object.fromEntries(Object.entries(appearanceControls).map(([key, id]) => [key, String($(`#${id}`).value)]));
}

function setAppearanceControls(values) {
  for (const [key, id] of Object.entries(appearanceControls)) $(`#${id}`).value = values[key];
}

function updateThemeSettings() {
  const theme = $("#theme-mode").value;
  const draft = appearanceDraft();
  $("#appearance-customization").hidden = theme === "none";

  $("#glass-blur-value").textContent = `${draft.glass_blur}px`;
  $("#glass-opacity-value").textContent = `${draft.glass_opacity}%`;
  $("#appearance-radius-value").textContent = `${draft.appearance_radius}px`;
  $("#appearance-depth-value").textContent = `${draft.appearance_depth}%`;
}

$("#theme-mode").addEventListener("change", updateThemeSettings);
for (const id of ["glass-opacity", "glass-blur", "appearance-radius", "appearance-depth"]) {
  $(`#${id}`).addEventListener("input", updateThemeSettings);
}

function updateBackgroundSettings() {
  const imageMode = $("#background-mode").value === "image";
  $("#background-color-settings").hidden = imageMode;
  $("#background-image-settings").hidden = !imageMode;
}
$("#background-mode").addEventListener("change", updateBackgroundSettings);

document.addEventListener("DOMContentLoaded", () => load().catch(error => alert(error.message)));
