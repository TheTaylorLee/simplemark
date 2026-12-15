const searchPanel = $("#search-results");
const searchIndex = new Map();
const searchProjects = new Set();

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
      else bookmarks.push({item, key: item.name.toLowerCase(), path: path.join(" / ")});
    }
  }
  visit(null, []);
  searchIndex.set("Bookmarks", bookmarks);
  searchIndex.set("Shortcuts", []);
  searchIndex.set("Widgets", []);
  const types = new Map(widgetCatalog.map(type => [type.type, type.name]));
  for (const item of widgets) {
    if (item.type === "section") continue;
    if (item.page === DOCKER_WIDGET_PAGE ? settings.docker_enabled !== "true" :
        item.page > Number(settings.widget_pages || 0)) continue;
    const shortcut = item.type === "shortcut";
    const type = shortcut ? "" : " " + item.type + " " + (types.get(item.type) || "");
    searchIndex.get(shortcut ? "Shortcuts" : "Widgets").push({item, key: (item.name + type).toLowerCase()});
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
    clearSearch();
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
  if (!query) {
    searchProjects.clear();
    return;
  }
  positionSearch();
  const bookmarkSection = [];
  for (const [title, entries] of searchIndex) {
    const results = entries.filter(entry => entry.key.includes(query));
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

function dockerMatches(containers, query) {
  const projects = new Map();
  const singles = [];
  for (const container of containers) {
    if (container.project?.toLowerCase().includes(query)) {
      if (!projects.has(container.project)) projects.set(container.project, []);
      projects.get(container.project).push(container);
    } else if (container.name.toLowerCase().includes(query)) singles.push(container);
  }
  return {projects, singles};
}

function renderDockerSearch() {
  const area = $("#search-results .search-docker");
  if (!area) return;
  area.replaceChildren();
  if (settings.docker_enabled === "true") {
    const {projects, singles} = dockerMatches(dockerInventory || [], $("#search").value.trim().toLowerCase());
    const action = projects.size || singles.length ? dockerActionMessage : "";
    const status = dockerInventoryError || action || (dockerInventory ? "" : "Loading Docker…");
    if (status) area.append(searchElement("p", "search-status", status));
    if (projects.size) {
      area.append(searchElement("h2", "", "Stacks (" + projects.size + ")"));
      for (const name of [...projects.keys()].sort()) area.append(dockerStack(name, projects.get(name), searchProjects));
    }
    if (singles.length) {
      const rows = searchElement("ul", "docker-rows");
      rows.append(...singles.map(dockerContainerRow));
      area.append(searchElement("h2", "", "Containers (" + singles.length + ")"), rows);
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
searchPanel.addEventListener("keydown", event => {
  if (!["ArrowUp", "ArrowDown"].includes(event.key) || event.defaultPrevented) return;
  const items = searchTargets();
  const index = items.indexOf(event.target);
  if (index < 0) return;
  event.preventDefault();
  if (event.key === "ArrowUp" && !index) {
    ($("#search-site-row .search-site-button") || $("#search")).focus();
  } else items[index + (event.key === "ArrowDown" ? 1 : -1)]?.focus();
});
