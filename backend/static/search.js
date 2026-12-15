const searchPanel = $("#search-results");
const searchIndex = new Map();

function rebuildSearchIndex() {
  const children = new Map();
  for (const node of nodes) {
    if (!children.has(node.parentId)) children.set(node.parentId, []);
    children.get(node.parentId).push(node);
  }
  const bookmarks = [];
  function visit(parent, path) {
    const items = children.get(parent) || [];
    items.sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id);
    for (const item of items) {
      if (item.kind === "folder") visit(item.id, [...path, item.name]);
      else bookmarks.push({item, keys: [item.name, ...path].map(name => name.toLowerCase()), path: path.join(" / ")});
    }
  }
  visit(null, []);
  searchIndex.set("Bookmarks", bookmarks);
  searchIndex.set("Shortcuts", []);
  searchIndex.set("Widgets", []);
  const sections = new Map(widgets.filter(item => item.type === "section").map(item => [item.id, item.name]));
  const types = new Map(widgetCatalog.map(type => [type.type, type.name]));
  for (const item of widgets) {
    if (item.type === "section") continue;
    if (item.page === DOCKER_WIDGET_PAGE ? settings.docker_enabled !== "true" :
        item.page > Number(settings.widget_pages || 0)) continue;
    const shortcut = item.type === "shortcut";
    const type = shortcut ? "" : " " + item.type + " " + (types.get(item.type) || "");
    const keys = [(item.name + type).toLowerCase()];
    const section = sections.get(item.sectionId);
    if (section) keys.push(section.toLowerCase());
    searchIndex.get(shortcut ? "Shortcuts" : "Widgets").push({item, keys});
  }
}

function searchElement(tag, className, text) {
  const element = document.createElement(tag);
  element.className = className;
  if (text) element.textContent = text;
  return element;
}

function searchBookmark({item, path}) {
  const link = searchElement("a", "search-bookmark");
  link.href = item.url;
  link.target = "_blank";
  link.rel = "noopener noreferrer";
  link.title = path ? item.name + " — " + path : item.name;
  const icon = searchElement("img", "node-favicon");
  icon.alt = "";
  icon.loading = "lazy";
  icon.src = item.favicon || settings.default_icon || BUILTIN_ICON_URL;
  icon.onerror = () => { icon.onerror = null; icon.src = BUILTIN_ICON_URL; };
  link.append(icon, searchElement("span", "", item.name));
  if (path) {
    const trail = searchElement("small", "search-path");
    trail.append(searchElement("bdi", "", path));
    link.append(trail);
  }
  link.addEventListener("click", () => {
    api("/api/nodes/" + item.id + "/favicon", {method: "POST"}).catch(console.error);
  });
  return link;
}

const visibleSearchWidgets = new IntersectionObserver(entries => {
  for (const {target, isIntersecting} of entries) {
    if (!isIntersecting || !target.isConnected) continue;
    visibleSearchWidgets.unobserve(target);
    const widget = searchWidgetConfigs.get(target);
    loadWidgetData(widget, target);
    scheduleWidgetRefresh(widget, target);
  }
}, {root: searchPanel});
const searchWidgetConfigs = new WeakMap();
function observeSearchWidget(widget, target) {
  target.dataset.searchResult = "true";
  searchWidgetConfigs.set(target, widget);
  visibleSearchWidgets.observe(target);
}

function positionSearch() {
  if (searchPanel.hidden) return;
  const sites = $("#search-site-row");
  const bottom = (sites.hidden ? $(".search-wrap") : sites).getBoundingClientRect().bottom;
  searchPanel.style.setProperty("--results-viewport", (window.visualViewport?.height || window.innerHeight) + "px");
  searchPanel.style.setProperty("--results-top", Math.ceil(bottom + 7) + "px");
}
new ResizeObserver(positionSearch).observe($("#search-site-row"));
window.addEventListener("resize", positionSearch);
window.visualViewport?.addEventListener("resize", positionSearch);

// Append long bookmark lists in batches so broad queries stay responsive.
const moreBookmarks = new IntersectionObserver(entries => {
  for (const {target, isIntersecting} of entries) {
    if (isIntersecting && target.isConnected) target.onclick();
  }
}, {root: searchPanel, rootMargin: "200px"});

function appendBookmarks(list, results, start = 0) {
  const end = Math.min(start + 100, results.length);
  for (let i = start; i < end; i++) list.append(searchBookmark(results[i]));
  if (end === results.length) return;
  const more = searchElement("button", "search-more", "Show more bookmarks");
  more.type = "button";
  more.onclick = () => {
    const focused = document.activeElement === more;
    moreBookmarks.unobserve(more);
    more.remove();
    appendBookmarks(list, results, end);
    if (focused) list.children[end].focus();
  };
  list.append(more);
  moreBookmarks.observe(more);
}

searchPanel.addEventListener("click", event => {
  if (!event.ctrlKey && !event.defaultPrevented && event.target.closest("a[href]")) clearSearch();
});

function clearSearch() {
  $("#search").value = "";
  renderSearch();
}

function renderSearch() {
  const search = $("#search");
  const query = search.value.trim().toLowerCase();
  $("#clear-search").hidden = !search.value;
  renderSearchSiteLinks();
  visibleSearchWidgets.disconnect();
  moreBookmarks.disconnect();
  // Release detached search cards immediately, including long-lived weather timers.
  const previousCards = searchPanel.querySelectorAll(".service-widget-data");
  searchPanel.replaceChildren();
  for (const target of previousCards) {
    const widget = searchWidgetConfigs.get(target);
    if (!widget) continue;
    const timer = widgetRefreshTimers.get(widget.id);
    const [remaining] = connectedWidgetTargets(widget.id);
    if (!timer) continue;
    if (remaining) timer.target = remaining;
    else {
      window.clearTimeout(timer.timeout);
      widgetRefreshTimers.delete(widget.id);
    }
  }
  searchPanel.hidden = !query;
  if (!query) return;
  positionSearch();
  const bookmarkSection = [];
  for (const [title, entries] of searchIndex) {
    const results = entries.filter(entry => entry.keys.some(key => key.includes(query)));
    if (!results.length) continue;
    const bookmarks = title === "Bookmarks";
    const list = searchElement("div", bookmarks ? "search-links" : "widget-column");
    if (bookmarks) {
      appendBookmarks(list, results);
    } else {
      for (const result of results) list.append(renderWidget(result.item, true));
    }
    const heading = searchElement("h2", "", title + " (" + results.length + ")");
    if (bookmarks) bookmarkSection.push(heading, list);
    else searchPanel.append(heading, list);
  }
  searchPanel.append(searchElement("div", "search-docker"), ...bookmarkSection, searchElement("p", "search-empty", "No results"));
  renderDockerSearch();
  searchPanel.scrollTop = 0;
  if (settings.docker_enabled === "true" && Date.now() - dockerInventoryTime >= 10000) refreshDockerPage();
}

function renderDockerSearch() {
  const area = $("#search-results .search-docker");
  if (!area) return;
  area.replaceChildren();
  if (settings.docker_enabled === "true") {
    const query = $("#search").value.trim().toLowerCase();
    const matches = (dockerInventory || []).filter(container =>
      container.name.toLowerCase().includes(query) || container.project?.toLowerCase().includes(query));
    const action = matches.length ? dockerActionMessage : "";
    const status = dockerInventoryError || action || (dockerInventory ? "" : "Loading Docker…");
    if (status) area.append(searchElement("p", "search-status", status));
    if (matches.length) {
      const rows = searchElement("ul", "docker-rows");
      rows.append(...matches.map(dockerContainerRow));
      area.append(searchElement("h2", "", "Containers (" + matches.length + ")"), rows);
    }
  }
  $(".search-empty").hidden = Boolean(searchPanel.querySelector("h2, .search-status"));
}

function searchTargets() {
  return [...searchPanel.querySelectorAll("a[href], button:enabled, summary, iframe")]
    .filter(element => element.getClientRects().length);
}
function firstSearchResult() {
  return searchTargets()[0];
}

function searchRows(elements) {
  const items = elements.map(element => {
    const {left, top, width, height} = element.getBoundingClientRect();
    return {element, top, x: left + width / 2, y: top + height / 2};
  }).sort((a, b) => a.top - b.top);
  const rows = [];
  for (const item of items) {
    const first = rows.at(-1)?.[0];
    // Controls can be aligned by their top edge or centered within a row.
    if (!first || (item.top - first.top > 4 && Math.abs(item.y - first.y) > 4)) rows.push([]);
    rows.at(-1).push(item);
  }
  return rows.map(row => row.sort((a, b) => a.x - b.x));
}

function navigateSearch(event) {
  if (event.defaultPrevented || !["ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight"].includes(event.key)) return;
  // The results scroll independently, so keep them below the site buttons.
  const sites = [...$("#search-site-row").querySelectorAll(".search-site-button")];
  const rows = [...searchRows(sites), ...searchRows(searchTargets())];
  const index = rows.findIndex(row => row.some(item => item.element === event.target));
  if (index < 0) return;
  event.preventDefault();
  const row = rows[index];
  const column = row.findIndex(item => item.element === event.target);
  if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
    const step = event.key === "ArrowRight" ? 1 : -1;
    row[column + step]?.element.focus();
    return;
  }
  if (event.key === "ArrowUp" && index === 0) {
    $("#search").focus();
    return;
  }
  const next = rows[index + (event.key === "ArrowDown" ? 1 : -1)];
  if (!next) return;
  const x = row[column].x;
  const closest = next.reduce((best, item) => Math.abs(item.x - x) < Math.abs(best.x - x) ? item : best);
  closest.element.focus();
}

$("#search-site-row").addEventListener("keydown", navigateSearch);
searchPanel.addEventListener("keydown", navigateSearch);
