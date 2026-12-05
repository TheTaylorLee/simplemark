let nodes = [];
let settings = {};
let searchSites = [];
let contextNodeId = null;
let editingNodeId = null;
let editingKind = "bookmark";
let initialFolderExpansionSet = false;
const expandedByParent = new Map();
const BUILTIN_ICON_URL = "/static/default-icon.svg?v=2";

const $ = (selector) => document.querySelector(selector);

async function api(path, options = {}) {
  const response = await fetch(path, options);
  if (!response.ok) throw new Error(await response.text());
  return response.status === 204 ? null : response.json();
}

async function load() {
  [nodes, settings] = await Promise.all([api("/api/nodes"), api("/api/settings")]);
  searchSites = parseSearchSites(settings.search_sites);
  setInitialFolderExpansion();
  applySettings();
  render();
}

function applySettings() {
  const root = document.documentElement;
  root.style.setProperty("--page-color", settings.background_color || "#111827");
  root.style.setProperty("--bookmark-text", settings.bookmark_text_color || "#ffffff");
  root.style.setProperty("--folder-text", settings.folder_text_color || "#ffffff");
  root.style.setProperty("--glass-blur", `${settings.glass_blur || 16}px`);
  root.style.setProperty("--glass", hexToRgba(settings.glass_color || "#1f2937", Number(settings.glass_opacity || 55) / 100));
  root.style.setProperty("--background-opacity", String(Number(settings.background_opacity ?? 100) / 100));
  const useImage = settings.background_mode === "image" && Boolean(settings.background);
  document.body.classList.toggle("custom-background", useImage);
  if (useImage) document.body.style.setProperty("--page-image", `url("/backgrounds/${encodeURIComponent(settings.background)}")`);
  $("#page-icon").href = settings.web_icon || BUILTIN_ICON_URL;
  $("#home-button").href = settings.home_url || "/";
  $("#bookmark-list").classList.toggle("no-glass", settings.glass_enabled !== "true");
}

function parseSearchSites(raw) {
  const parsed = JSON.parse(raw || "[]");
  if (!Array.isArray(parsed) || parsed.some(site => !site || typeof site.url !== "string" ||
      typeof site.enabled !== "boolean" || typeof site.default !== "boolean")) {
    throw new Error("Saved search site settings are invalid.");
  }
  return parsed;
}

function sortableSearchURL(value) {
  return value.trim().replace(/^https?:\/\//i, "").replace(/^www\./i, "").toLowerCase();
}

function sortSearchSites(sites) {
  return [...sites].sort((a, b) => sortableSearchURL(a.url).localeCompare(sortableSearchURL(b.url)));
}

function setInitialFolderExpansion() {
  if (initialFolderExpansionSet) return;
  const roots = childrenOf(null);
  if (roots.length === 1 && roots[0].kind === "folder") {
    expandedByParent.set(0, roots[0].id);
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
  const query = $("#search").value.trim().toLowerCase();
  const list = $("#bookmark-list");
  list.innerHTML = "";
  $("#clear-search").hidden = $("#search").value.length === 0;
  renderSearchSiteLinks();
  if (!nodes.length) {
    list.innerHTML = '<div class="tree-row">No bookmarks yet. Use + to add one.</div>';
    return;
  }
  for (const node of childrenOf(null)) list.appendChild(renderNode(node, 0, query));
}

function renderSearchSiteLinks() {
  const row = $("#search-site-row");
  row.replaceChildren();
  const query = $("#search").value.trim();
  const enabledSites = sortSearchSites(searchSites.filter(site => site.enabled));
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
    button.onclick = () => {
      window.open(site.url.replaceAll("%s", encodeURIComponent(query)), "_blank", "noopener,noreferrer");
    };
    button.addEventListener("keydown", event => {
      const buttons = [...row.querySelectorAll(".search-site-button")];
      const index = buttons.indexOf(button);
      if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
        event.preventDefault();
        const direction = event.key === "ArrowRight" ? 1 : -1;
        buttons[(index + direction + buttons.length) % buttons.length]?.focus();
      } else if (event.key === "ArrowDown") {
        const firstBookmark = $("#bookmark-list .bookmark-link");
        if (firstBookmark) {
          event.preventDefault();
          firstBookmark.focus();
        }
      } else if (event.key === "ArrowUp") {
        event.preventDefault();
        $("#search").focus();
      }
    });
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

function renderNode(node, depth, query) {
  const matches = !query || node.name.toLowerCase().includes(query);
  const descendants = childrenOf(node.id);
  const descendantMatches = descendants.some(child => nameOrDescendantMatches(child, query));
  if (query && !matches && !descendantMatches) return document.createDocumentFragment();
  const isExpanded = Boolean(query) || expandedByParent.get(node.parentId ?? 0) === node.id;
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
    if (node.icon && !node.icon.startsWith("/")) {
      const icon = document.createElement("span");
      icon.className = "folder-icon";
      icon.textContent = node.icon;
      row.appendChild(icon);
    } else if (node.icon) {
      const icon = document.createElement("img");
      icon.className = "folder-icon-image";
      icon.src = node.icon;
      icon.onerror = () => { icon.src = "/static/icons/folder.svg"; };
      row.appendChild(icon);
    } else {
      const icon = document.createElement("img");
      icon.className = "folder-icon-image";
      icon.src = "/static/icons/folder.svg";
      row.appendChild(icon);
    }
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
    for (const child of descendants) children.appendChild(renderNode(child, depth + 1, query));
    wrapper.appendChild(children);
  }
  return wrapper;
}

function toggleFolder(node) {
  if ($("#search").value.trim()) return;
  const parentKey = node.parentId ?? 0;
  const currentlyExpanded = expandedByParent.get(parentKey);
  if (currentlyExpanded === node.id) {
    expandedByParent.delete(parentKey);
    collapseFolderTree(node.id);
  } else {
    if (currentlyExpanded) collapseFolderTree(currentlyExpanded);
    expandedByParent.set(parentKey, node.id);
  }
  render();
}

function collapseFolderTree(folderId) {
  expandedByParent.delete(folderId);
  for (const child of childrenOf(folderId)) {
    if (child.kind === "folder") collapseFolderTree(child.id);
  }
}

function nameOrDescendantMatches(node, query) {
  if (!query) return true;
  if (node.name.toLowerCase().includes(query)) return true;
  return childrenOf(node.id).some(child => nameOrDescendantMatches(child, query));
}

function openContext(event) {
  event.preventDefault();
  contextNodeId = Number(event.currentTarget.dataset.id);
  const menu = $("#context-menu");
  menu.hidden = false;
  menu.style.left = `${Math.min(event.clientX, innerWidth - 160)}px`;
  menu.style.top = `${Math.min(event.clientY, innerHeight - 150)}px`;
}

document.addEventListener("click", () => { $("#context-menu").hidden = true; });
$("#context-menu").addEventListener("click", async event => {
  const action = event.target.dataset.action;
  if (!action) return;
  const node = nodes.find(item => item.id === contextNodeId);
  if (!node) return;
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

function openNodeDialog(node = null, parentId = null, moveOnly = false, kind = "bookmark") {
  editingNodeId = node?.id || null;
  editingKind = node?.kind || kind;
  $("#node-dialog-title").textContent = moveOnly ? "Move" : node ? "Edit" : "Add";
  $("#node-name").value = node?.name || "";
  $("#node-url").value = node?.url || "";
  $("#node-icon").value = node?.icon || "/static/icons/folder.svg";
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
}

$("#add-bookmark-button").onclick = () => openNodeDialog(null, null, false, "bookmark");
$("#add-folder-button").onclick = () => openNodeDialog(null, null, false, "folder");
$("#node-form").onsubmit = async event => {
  event.preventDefault();
  const isBookmark = editingKind === "bookmark";
  const payload = {
    kind: editingKind,
    name: $("#node-name").value.trim(),
    url: isBookmark ? $("#node-url").value.trim() : "",
    parentId: $("#node-parent").value ? Number($("#node-parent").value) : null,
    icon: isBookmark ? "" : $("#node-icon").value,
  };
  if (!payload.name) return;
  try {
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

$("#search").addEventListener("input", render);
document.addEventListener("keydown", event => {
  if ($("#settings-dialog").open || event.isComposing || event.ctrlKey || event.metaKey || event.altKey) return;
  const search = $("#search");
  if (event.target === search) return;
  const target = event.target;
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
  render();
}, true);
document.addEventListener("keydown", event => {
  if (event.key !== "Escape" || !$("#search").value) return;
  const target = event.target;
  const inSearchResults = target instanceof Element && target.closest("#search-site-row, #bookmark-list");
  if (target !== $("#search") && !inSearchResults) return;
  event.preventDefault();
  $("#search").value = "";
  $("#search").focus();
  render();
});
$("#search").addEventListener("keydown", event => {
  if (event.key === "ArrowDown") {
    const firstSearchSite = $("#search-site-row .search-site-button");
    const firstBookmark = $("#bookmark-list .bookmark-link");
    const target = firstSearchSite || firstBookmark;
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
$("#clear-search").onclick = () => { $("#search").value = ""; $("#search").focus(); render(); };
window.addEventListener("DOMContentLoaded", () => $("#search").focus());

$("#import-export-button").onclick = () => $("#import-dialog").showModal();
$("#import-button").onclick = async () => {
  const file = $("#import-file").files[0];
  if (!file) return;
  const form = new FormData();
  form.append("file", file);
  try {
    const result = await api("/api/import", { method:"POST", body:form });
    $("#import-dialog").close();
    await load();
    alert(`Imported ${result.count} bookmarks and folders.`);
  } catch (error) {
    alert(error.message);
  }
};
$("#export-button").onclick = () => { location.href = "/api/export"; };

$("#settings-button").onclick = async () => {
  await openSettings();
  $("#settings-dialog").showModal();
};

async function openSettings() {
  settings = await api("/api/settings");
  searchSites = parseSearchSites(settings.search_sites);
  $("#home-url").value = settings.home_url || window.location.origin;
  $("#background-mode").value = settings.background_mode || "color";
  $("#background-color").value = settings.background_color || "#111827";
  $("#background-opacity").value = settings.background_opacity ?? 100;
  $("#glass-enabled").checked = settings.glass_enabled === "true";
  $("#glass-blur").value = settings.glass_blur || 16;
  $("#glass-color").value = settings.glass_color || "#1f2937";
  $("#glass-opacity").value = settings.glass_opacity || 55;
  $("#bookmark-text-color").value = settings.bookmark_text_color || "#ffffff";
  $("#folder-text-color").value = settings.folder_text_color || "#ffffff";
  $("#background-opacity-value").textContent = `${$("#background-opacity").value}%`;
  $("#glass-blur-value").textContent = `${$("#glass-blur").value}px`;
  $("#glass-opacity-value").textContent = `${$("#glass-opacity").value}%`;
  await renderBackgrounds();
  renderSearchSites();
  selectSettingsTab("general");
  $("#default-icon-preview").textContent = settings.default_icon ? "Custom bookmark fallback icon selected" : "Using project default icon";
  $("#web-icon-preview").textContent = settings.web_icon ? "Custom webpage icon selected" : "Using project default tab icon";
  updateBackgroundSettings();
}

function selectSettingsTab(tabName) {
  for (const button of document.querySelectorAll("[data-settings-tab]")) {
    const selected = button.dataset.settingsTab === tabName;
    button.setAttribute("aria-selected", String(selected));
  }
  $("#general-settings-panel").hidden = tabName !== "general";
  $("#appearance-settings-panel").hidden = tabName !== "appearance";
  $("#search-settings-panel").hidden = tabName !== "search";
}

document.querySelectorAll("[data-settings-tab]").forEach(button => {
  button.addEventListener("click", () => selectSettingsTab(button.dataset.settingsTab));
});

function renderSearchSites() {
  const list = $("#search-site-list");
  list.replaceChildren();
  searchSites = sortSearchSites(searchSites);
  for (const site of searchSites) {
    const row = document.createElement("div");
    row.className = "search-site-setting";

    const url = document.createElement("input");
    url.type = "text";
    url.value = site.url;
    url.placeholder = "https://example.com/search?q=%s";
    url.setAttribute("aria-label", "Search URL template");
    url.addEventListener("input", () => { site.url = url.value; });
    url.addEventListener("change", () => renderSearchSites());

    const enabledLabel = document.createElement("label");
    enabledLabel.className = "search-site-enabled";
    const enabled = document.createElement("input");
    enabled.type = "checkbox";
    enabled.checked = site.enabled;
    enabled.addEventListener("change", () => {
      site.enabled = enabled.checked;
      if (!site.enabled && site.default) {
        site.default = false;
        const nextDefault = sortSearchSites(searchSites).find(item => item.enabled);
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

    row.append(url, enabledLabel, defaultLabel, remove);
    list.appendChild(row);
  }
}

$("#add-search-site").addEventListener("click", () => {
  searchSites.push({ url: "", enabled: true, default: false });
  renderSearchSites();
  const inputs = $("#search-site-list").querySelectorAll("input[type='text']");
  inputs[0]?.focus();
});

["background-opacity","glass-blur","glass-opacity"].forEach(id => {
  $(`#${id}`).addEventListener("input", () => {
    if (id === "background-opacity") $("#background-opacity-value").textContent = `${$(`#${id}`).value}%`;
    if (id === "glass-blur") $("#glass-blur-value").textContent = `${$(`#${id}`).value}px`;
    if (id === "glass-opacity") $("#glass-opacity-value").textContent = `${$(`#${id}`).value}%`;
  });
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

$("#upload-background").onclick = async () => {
  const file = $("#background-upload").files[0];
  if (!file) return;
  const form = new FormData(); form.append("file", file);
  const result = await api("/api/backgrounds", { method:"POST", body:form });
  settings.background = result.name;
  $("#background-mode").value = "image";
  updateBackgroundSettings();
  await renderBackgrounds();
};

$("#upload-default-icon").onclick = async () => {
  const file = $("#default-icon-upload").files[0];
  if (!file) return;
  const form = new FormData(); form.append("file", file);
  const result = await api("/api/icons", { method:"POST", body:form });
  settings.default_icon = result.url;
  $("#default-icon-preview").textContent = "Default icon selected";
};

$("#upload-web-icon").onclick = async () => {
  const file = $("#web-icon-upload").files[0];
  if (!file) return;
  const form = new FormData(); form.append("file", file);
  const result = await api("/api/icons", { method:"POST", body:form });
  settings.web_icon = result.url;
  $("#web-icon-preview").textContent = "Custom webpage icon selected";
  $("#page-icon").href = result.url;
};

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
  const payload = {
    home_url: $("#home-url").value.trim(),
    search_sites: JSON.stringify(sortSearchSites(searchSites)),
    background: settings.background || "",
    background_mode: $("#background-mode").value,
    background_color: $("#background-color").value,
    background_opacity: $("#background-opacity").value,
    glass_enabled: $("#glass-enabled").checked ? "true" : "false",
    glass_blur: $("#glass-blur").value,
    glass_color: $("#glass-color").value,
    glass_opacity: $("#glass-opacity").value,
    bookmark_text_color: $("#bookmark-text-color").value,
    folder_text_color: $("#folder-text-color").value,
    default_icon: settings.default_icon || "",
    web_icon: settings.web_icon || "",
  };
  try {
    settings = await api("/api/settings", { method:"PUT", headers:{"Content-Type":"application/json"}, body:JSON.stringify(payload) });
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

function updateBackgroundSettings() {
  const imageMode = $("#background-mode").value === "image";
  $("#background-color-settings").hidden = imageMode;
  $("#background-image-settings").hidden = !imageMode;
}
$("#background-mode").addEventListener("change", updateBackgroundSettings);

load().catch(error => alert(error.message));
