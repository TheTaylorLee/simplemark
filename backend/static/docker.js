const dockerExpandedProjects = new Set();
const dockerPendingActions = new Map();
let dockerRefreshRunning = false;
let dockerRefreshQueued = false;
let dockerInventory = null;
let dockerInventoryTime = 0;
let dockerInventoryError = "";
let dockerActionMessage = "";
let dockerSettingsRequest = 0;

function dockerElement(tag, text, className) {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

const dockerActionIcons = {
  start: "M8 5v14l11-7z",
  stop: "M6 6h12v12H6z",
  restart: "M20 10A8 8 0 1 0 20 15M20 4v6h-6",
  redeploy: "M4 11V6l8-4 8 4v5m-16-5 8 4 8-4M12 10v5m-5 2 5 5 5-5m-5 5v-7",
  terminal: "M3 5h18v14H3zM6 9l3 3-3 3m6 0h5",
  logs: "M6 3h8l4 4v14H6zM14 3v5h4M9 12h6m-6 4h6",
};

function dockerButton(label, action, handler, disabled = false) {
  const button = dockerElement("button", "", "docker-action-button");
  button.type = "button";
  button.disabled = disabled;
  button.title = label;
  button.setAttribute("aria-label", label);
  const icon = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  icon.setAttribute("viewBox", "0 0 24 24");
  icon.setAttribute("aria-hidden", "true");
  icon.classList.add("action-icon");
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", dockerActionIcons[action]);
  icon.appendChild(path);
  button.appendChild(icon);
  button.onclick = handler;
  return button;
}

let dockerSampleTime = 0;

function containerHealth(container) {
  if (!container) return "";
  if (container.state === "restarting") return "Restarting";
  if (["exited", "dead", "created"].includes(container.state)) return "Stopped";
  if (container.state !== "running") return "Unknown";
  const status = container.status || "";
  if (status.includes("(unhealthy)")) return "Unhealthy";
  if (status.includes("(healthy)")) return "Healthy";
  if (status.includes("(health: starting)")) return "Starting";
  return "Running";
}

function suggestedHealthContainer(name) {
  const key = name?.trim().toLowerCase();
  if (!key) return "";
  const matches = (dockerInventory || []).filter(c => c.name.toLowerCase() === key);
  return matches.length === 1 ? matches[0].name : "";
}

function updateWidgetHealth(label) {
  const widget = label.healthWidget;
  const linked = settings.docker_enabled === "true" && !widget.healthServiceOnly &&
    (widget.healthContainer || suggestedHealthContainer(widget.name));
  const container = linked && !dockerInventoryError && dockerInventory?.find(c => c.name === linked);
  const cached = widgetDataCache.get(widgetCacheKey(widget));
  const service = cached?.data.health;
  const value = containerHealth(container) || (label.failed ? "" : service) || (linked || service ? "Unknown" : "");
  const failed = value === "Stopped" || value === "Unhealthy";
  label.hidden = !value || (!failed && settings.widget_unhealthy_only === "true");
  label.classList.toggle("failed", failed);
  label.textContent = value;
  const docker = container || (!service && linked);
  const time = docker ? dockerSampleTime : cached?.time;
  label.title = (docker ? "Docker · " + linked : "Service") +
    (time ? " · Last check " + new Date(time).toLocaleTimeString() : "");
}

function refreshHealthLabels(id, failed) {
  if (settings.widget_health !== "true") return;
  for (const label of document.querySelectorAll(".widget-health")) {
    if (id && label.healthWidget.id !== id) continue;
    if (id) label.failed = failed;
    updateWidgetHealth(label);
  }
}

function dockerTotals(members) {
  const running = members.filter(c => c.state === "running");
  function sum(key, format) {
    const values = running.map(c => c[key]).filter(Number.isFinite);
    if (running.length && !values.length) return "—";
    return format(values.reduce((a, b) => a + b, 0)) + (values.length < running.length ? "*" : "");
  }
  const hostCPUs = running[0]?.hostCPUs;
  const cpu = !running.length ? "0%" : hostCPUs > 0
    ? sum("cpuPercent", n => Number(Math.min(100, n / hostCPUs).toFixed(2)) + "%")
    : "—";
  const memory = sum("memoryBytes", n => {
    const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
    let index = 0;
    while (n >= 1024 && index < units.length - 1) { n /= 1024; index++; }
    return Number(n.toFixed(2)) + " " + units[index];
  });
  return {count: running.length + "/" + members.length, cpu, memory, usage: "CPU " + cpu + " · RAM " + memory};
}

function resourceLabel(text, className) {
  const label = dockerElement("span", text, className);
  label.title = text + (text.includes("*") ? " (* incomplete samples)" : "");
  return label;
}

const dockerFlags = ["docker_stack_totals", "docker_running_count", "docker_high_usage", "docker_grand_totals",
  "docker_log_highlight", "docker_log_whole", "docker_log_ansi", "docker_log_json"];
const dockerFlag = key => $("#" + key.replaceAll("_", "-"));

function logKeywords() {
  try {
    const rules = JSON.parse(settings.docker_log_keywords || "[]");
    return rules.filter(r => typeof r.text === "string" && r.text.trim() && /^#[0-9a-f]{6}$/i.test(r.color)).slice(0, 32);
  } catch { return []; }
}

function addLogKeyword(rule = {}) {
  const list = $("#log-keywords");
  if (list.childElementCount >= 32) return;
  const row = dockerElement("div", "", "docker-log-controls");
  const word = dockerElement("input");
  word.placeholder = "Keyword";
  word.maxLength = 64;
  word.value = rule.text || "";
  word.setAttribute("aria-label", "Log keyword");
  const color = dockerElement("input");
  color.type = "color";
  color.value = rule.color || "#56cce8";
  color.setAttribute("aria-label", "Keyword color");
  const remove = dockerElement("button", "Remove");
  remove.type = "button";
  remove.onclick = () => row.remove();
  row.append(word, color, remove);
  list.append(row);
}
$("#add-log-keyword").onclick = () => addLogKeyword();

function dockerProjectKey(container) {
  return container.project ? "project:" + container.project : "container:" + container.id;
}

function dockerContainerRow(container) {
  const row = dockerElement("li", "", "docker-row");
  const summary = dockerElement("div", "", "docker-container-name");
  summary.append(dockerElement("strong", container.name), dockerElement("div", container.image, "docker-image"));
  const status = dockerElement("div", container.status || container.state, "docker-state");
  const metrics = dockerElement("small");
  for (const [label, value, percent] of [["CPU", container.cpu, container.cpuPercent], ["Memory", container.memory, container.memoryPercent]]) {
    if (!value) continue;
    if (metrics.childElementCount) metrics.append(" · ");
    const high = settings.docker_high_usage === "true" && percent > 50;
    metrics.append(dockerElement("span", label + " " + value, high ? "docker-high" : ""));
  }
  if (metrics.childElementCount) status.append(metrics);
  const actions = dockerElement("div", "", "docker-actions");
  const pending = dockerPendingActions.has(dockerProjectKey(container));
  for (const [label, action, available] of [
    ["Start", "start", ["created", "exited"].includes(container.state)],
    ["Stop", "stop", ["running", "restarting"].includes(container.state)],
    ["Restart", "restart", container.state === "running"],
    ["Redeploy", "redeploy", container.redeploy],
  ]) {
    const button = dockerButton(label, action, () => performDockerAction(container, action), pending || !available);
    if (action === "redeploy" && !available) button.title = "Redeploy requires matching Compose source files";
    const control = dockerElement("span");
    if (button.disabled) control.title = button.title;
    control.appendChild(button);
    actions.append(control);
  }
  const terminal = dockerButton("Terminal", "terminal", event => {
    event.preventDefault();
    showDockerShellPicker(container, event.currentTarget);
  }, container.state !== "running");
  terminal.setAttribute("popovertarget", "docker-shell-picker");
  terminal.setAttribute("aria-controls", "docker-shell-picker");
  terminal.setAttribute("aria-expanded", "false");
  actions.append(terminal);
  actions.append(dockerButton("Logs", "logs", () => showDockerLogs(container)));
  row.append(summary, status, actions);
  return row;
}

function dockerStack(project, members, expanded = dockerExpandedProjects) {
  const group = dockerElement("details", "", "docker-project");
  group.open = expanded.has(project);
  group.dataset.project = project;
  group.ontoggle = () => {
    if (!group.isConnected) return;
    if (group.open) expanded.add(project);
    else expanded.delete(project);
    if (expanded === dockerExpandedProjects) updateDockerStackToggle();
  };
  const rows = dockerElement("ul", "", "docker-rows");
  rows.append(...members.map(dockerContainerRow));
  const summary = dockerElement("summary", project);
  if (settings.docker_stack_totals === "true" || settings.docker_running_count === "true") {
    const totals = dockerTotals(members);
    summary.className = "stack-metrics";
    summary.textContent = "";
    summary.append(resourceLabel(project, "stack-name"));
    if (settings.docker_running_count === "true") summary.append(resourceLabel(totals.count, "stack-count"));
    if (settings.docker_stack_totals === "true") {
      const usage = resourceLabel(totals.usage, "stack-usage");
      usage.textContent = "";
      usage.append(dockerElement("span", "CPU ", "metric-prefix"), totals.cpu + " · ",
        dockerElement("span", "RAM ", "metric-prefix"), totals.memory);
      summary.append(usage);
    }
    summary.title = project + " · " + totals.count + " running · " + totals.usage;
  }
  const controls = dockerElement("span", "", "docker-stack-actions");
  const pending = dockerPendingActions.has("project:" + project);
  const deployed = members.filter(container => !container.oneOff);
  for (const [action, label, target, unavailable] of [
    ["start", "Start stack", deployed.find(container => ["created", "exited"].includes(container.state)), "No stopped containers to start"],
    ["stop", "Stop stack", deployed.find(container => ["running", "restarting"].includes(container.state)), "No running containers to stop"],
    ["redeploy", "Redeploy stack", members.find(container => container.stackRedeploy), "Stack redeploy requires matching Compose source files for every service"],
  ]) {
    const control = dockerElement("span");
    control.title = target ? label : unavailable;
    control.append(dockerButton(label, action, event => {
      event.preventDefault();
      performDockerAction(target, action + "-stack");
    }, pending || !target));
    controls.append(control);
  }
  summary.prepend(controls);
  group.append(summary, rows);
  return group;
}

function renderDockerContainers(containers) {
  const list = $("#docker-containers");
  const projects = new Map();
  const standalone = [];
  for (const container of containers) {
    if (!container.project) {
      standalone.push(container);
      continue;
    }
    if (!projects.has(container.project)) projects.set(container.project, []);
    projects.get(container.project).push(container);
  }
  const fragment = document.createDocumentFragment();
  if (settings.docker_grand_totals === "true") {
    const totals = dockerTotals(containers);
    fragment.append(resourceLabel("Running " + totals.count + " · " + totals.usage, "docker-grand"));
  }
  for (const project of [...projects.keys()].sort()) {
    fragment.append(dockerStack(project, projects.get(project)));
  }
  if (standalone.length) {
    const section = dockerElement("section", "", "docker-project");
    const rows = dockerElement("ul", "", "docker-rows");
    rows.append(...standalone.map(dockerContainerRow));
    section.append(dockerElement("h2", "Standalone containers"), rows);
    fragment.append(section);
  }
  if (!containers.length) fragment.append(dockerElement("p", "No containers found."));
  $("#docker-shell-picker").hidePopover();
  list.replaceChildren(fragment);
  updateDockerStackToggle();
}

function dockerStackGroups() {
  return [...$("#docker-containers").querySelectorAll("details[data-project]")];
}

function resetDockerStackState() {
  dockerExpandedProjects.clear();
  for (const group of dockerStackGroups()) group.open = false;
}

function updateDockerStackToggle() {
  if ($("#docker-page").hidden) return;
  const groups = dockerStackGroups();
  const label = groups.some(group => group.open) ?
    "Collapse all stacks" : "Expand all stacks";
  const toggle = $("#sections-toggle-button");
  const menuToggle = $("#sections-menu-button");
  toggle.disabled = groups.length === 0;
  toggle.setAttribute("aria-label", label);
  toggle.title = label;
  menuToggle.disabled = toggle.disabled;
  menuToggle.textContent = label;
}

function toggleDockerStacks() {
  const groups = dockerStackGroups();
  const expand = groups.every(group => !group.open);
  for (const group of groups) {
    if (expand) dockerExpandedProjects.add(group.dataset.project);
    else dockerExpandedProjects.delete(group.dataset.project);
    group.open = expand;
  }
  updateDockerStackToggle();
}

function dockerControlsActive() {
  return $("#docker-containers").contains(document.activeElement) ||
    $(".search-docker")?.contains(document.activeElement) ||
    $("#docker-shell-picker").matches(":popover-open");
}

async function refreshDockerPage(force = false) {
  const page = $("#docker-page");
  if (settings.docker_enabled !== "true") {
    dockerInventory = null;
    dockerInventoryTime = 0;
    dockerInventoryError = dockerActionMessage = "";
    return;
  }
  if (!force && (!widgetTabFocused() || dockerControlsActive() ||
      (page.hidden && searchPanel.hidden && dockerInventoryTime &&
        !(settings.widget_health === "true" && [...document.querySelectorAll(".widget-health")].some(label =>
          !label.healthWidget.healthServiceOnly && label.parentElement.getClientRects().length))))) return;
  if (dockerRefreshRunning) {
    if (force) dockerRefreshQueued = true;
    return;
  }
  dockerRefreshRunning = true;
  const status = $("#docker-status");
  if (!page.hidden && !$("#docker-containers").hasChildNodes()) status.textContent = "Loading containers…";
  if (force) renderDockerSearch();
  try {
    const containers = await api("/api/docker/containers");
    if (settings.docker_enabled !== "true") return;
    dockerInventory = containers;
    dockerSampleTime = Date.now();
    dockerInventoryError = "";
    if (!force && dockerControlsActive()) return;
    renderDockerContainers(containers);
    status.textContent = dockerActionMessage;
  } catch (error) {
    dockerInventoryError = error.message.trim();
    status.textContent = dockerInventoryError;
  } finally {
    dockerRefreshRunning = false;
    refreshHealthLabels();
    if (settings.docker_enabled === "true") dockerInventoryTime = Date.now();
    if (force || !dockerControlsActive()) renderDockerSearch();
    if (dockerRefreshQueued) {
      dockerRefreshQueued = false;
      refreshDockerPage(true);
    }
  }
}

function showDockerRedeployProgress(name) {
  const dialog = $("#docker-redeploy-dialog");
  const log = $("#docker-redeploy-log");
  const status = $("#docker-redeploy-status");
  const request = Symbol();
  dialog.redeployRequest = request;
  $("#docker-redeploy-title").textContent = "Redeploy " + name;
  log.textContent = "Requesting redeploy…";
  status.textContent = "Closing this window leaves the redeploy running.";
  dialog.showModal();

  return (job, message) => {
    if (!dialog.open || dialog.redeployRequest !== request) return;
    const atBottom = log.scrollHeight - log.scrollTop - log.clientHeight <= 4;
    const lines = job?.progress || [];
    const text = lines.length ? lines.join("\n") : "Requesting redeploy…";
    if (log.textContent !== text) {
      log.textContent = text;
      if (atBottom) log.scrollTop = log.scrollHeight;
    }
    if (message) status.textContent = message;
  };
}

async function performDockerAction(container, action) {
  const key = dockerProjectKey(container);
  if (dockerPendingActions.has(key)) return;
  if (action === "redeploy" && !confirm("Redeploy " + container.project + "/" + container.service + "? All replicas of this service will be recreated.")) return;
  const stack = action.endsWith("-stack");
  if (action === "redeploy-stack" && !confirm("Redeploy the " + container.project + " stack? All deployed services will be recreated.")) return;
  const name = stack ? container.project : container.name;
  const updateProgress = action === "redeploy-stack" || action === "redeploy" ?
    showDockerRedeployProgress(stack ? name : container.project + "/" + container.service) : null;
  dockerPendingActions.set(key, true);
  const actionLabel = stack ? "Stack " + action.slice(0, -6) : action;
  dockerActionMessage = actionLabel + " requested for " + name + "…";
  $("#docker-status").textContent = dockerActionMessage;
  refreshDockerPage(true);
  let job;
  try {
    job = await api("/api/docker/containers/" + container.id + "/" + action, { method: "POST" });
    while (job.state === "running") {
      updateProgress?.(job);
      await new Promise(resolve => setTimeout(resolve, 1200));
      job = await api("/api/docker/jobs/" + job.id);
    }
    dockerActionMessage = job.error || "Operation completed for " + name + ".";
    updateProgress?.(job, job.error ? "Redeploy failed. " + job.error : "Redeploy completed.");
  } catch (error) {
    dockerActionMessage = error.message.trim();
    updateProgress?.(job, (job ? "Could not read redeploy progress. " : "Could not start redeploy. ") + dockerActionMessage);
  } finally {
    dockerPendingActions.delete(key);
    $("#docker-status").textContent = dockerActionMessage;
    refreshDockerPage(true);
  }
}

const dockerShellPicker = $("#docker-shell-picker");
const dockerCustomShell = $("#docker-custom-shell");
const dockerCustomShellButton = $("#docker-custom-shell-button");
const dockerTerminalDialog = $("#docker-terminal-dialog");
const dockerTerminalForm = $("#docker-terminal-input");
let dockerTerminalSocket;

function showDockerShellPicker(container, button) {
  if (dockerShellPicker.matches(":popover-open")) {
    const sameButton = dockerShellPicker.trigger === button;
    dockerShellPicker.trigger.setAttribute("aria-expanded", "false");
    dockerShellPicker.hidePopover();
    if (sameButton) return;
  }
  dockerShellPicker.container = container;
  dockerShellPicker.trigger = button;
  dockerCustomShell.hidden = true;
  dockerCustomShell.reset();
  dockerCustomShell.elements.shell.setCustomValidity("");
  dockerCustomShellButton.setAttribute("aria-expanded", "false");
  dockerShellPicker.showPopover({ source: button });
  button.setAttribute("aria-expanded", "true");
  const rect = button.getBoundingClientRect();
  const left = Math.max(8, Math.min(rect.left, innerWidth - dockerShellPicker.offsetWidth - 8));
  const top = Math.max(8, Math.min(rect.bottom + 4, innerHeight - dockerShellPicker.offsetHeight - 8));
  dockerShellPicker.style.left = left + "px";
  dockerShellPicker.style.top = top + "px";
}

dockerShellPicker.addEventListener("toggle", event => {
  if (event.newState === "closed") {
    dockerShellPicker.trigger?.setAttribute("aria-expanded", "false");
  }
});
dockerShellPicker.addEventListener("click", event => {
  if (event.target.dataset.shell) openDockerTerminal(event.target.dataset.shell);
});
dockerCustomShellButton.onclick = () => {
  dockerCustomShell.hidden = false;
  dockerCustomShellButton.setAttribute("aria-expanded", "true");
  const top = Math.max(8, Math.min(dockerShellPicker.offsetTop, innerHeight - dockerShellPicker.offsetHeight - 8));
  dockerShellPicker.style.top = top + "px";
  dockerCustomShell.elements.shell.focus();
};
dockerCustomShell.onsubmit = event => {
  event.preventDefault();
  const field = dockerCustomShell.elements.shell;
  const shell = field.value.trim();
  if (!/^\/?([a-zA-Z0-9_.][a-zA-Z0-9_.-]*\/)*[a-zA-Z0-9_][a-zA-Z0-9_.-]*$/.test(shell)) {
    field.setCustomValidity("Enter a shell executable name or path.");
    field.reportValidity();
    return;
  }
  openDockerTerminal(shell);
};
dockerCustomShell.elements.shell.oninput = event => event.target.setCustomValidity("");

function openDockerTerminal(shell) {
  const container = dockerShellPicker.container;
  dockerShellPicker.hidePopover();
  dockerTerminalSocket?.close();
  $("#docker-terminal-title").textContent = container.name + " · " + shell;
  const output = $("#docker-terminal-output");
  const status = $("#docker-terminal-status");
  const input = dockerTerminalForm.elements.command;
  const send = dockerTerminalForm.querySelector("button");
  const history = document.createTextNode("");
  output.replaceChildren(history);
  input.value = "";
  input.disabled = send.disabled = true;
  status.textContent = "Connecting…";
  dockerTerminalDialog.showModal();

  const url = new URL("/api/docker/containers/" + container.id + "/terminal", location.href);
  url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
  url.searchParams.set("shell", shell);
  const socket = new WebSocket(url);
  dockerTerminalSocket = socket;
  socket.binaryType = "arraybuffer";
  const decoder = new TextDecoder();
  let failed = false;
  const append = text => {
    history.appendData(text);
    if (history.length > 200000) history.deleteData(0, history.length - 200000);
    output.scrollTop = output.scrollHeight;
  };
  socket.onopen = () => {
    if (dockerTerminalSocket !== socket) return;
    status.textContent = "Connected";
    input.disabled = send.disabled = false;
    input.focus();
  };
  socket.onmessage = event => {
    if (dockerTerminalSocket === socket) append(decoder.decode(event.data, { stream: true }));
  };
  socket.onerror = () => { failed = true; };
  socket.onclose = () => {
    if (dockerTerminalSocket !== socket) return;
    append(decoder.decode());
    input.disabled = send.disabled = true;
    status.textContent = failed ? "Terminal connection failed." : "Shell disconnected.";
  };
  dockerTerminalForm.onsubmit = event => {
    event.preventDefault();
    if (socket.readyState !== WebSocket.OPEN || socket.bufferedAmount > 65536) return;
    append("> " + input.value + "\n");
    socket.send(input.value + "\n");
    input.value = "";
  };
}

dockerTerminalDialog.addEventListener("close", () => {
  if (!dockerTerminalDialog.open) {
    dockerTerminalSocket?.close();
    dockerTerminalSocket = undefined;
  }
});

const logDialog = $("#docker-log-dialog");
const logCount = $("#docker-log-count");
const logApply = $("#docker-log-apply");

$("#docker-log-close").onclick = () => logDialog.close();

const logLevels = {
  Fatal: ["#ff6464", "fatal", "panic", "critical"],
  Error: ["#fca5a5", "error", "err"],
  Warning: ["#fbbf24", "warning", "warn"],
  Info: ["#7dd3fc", "info"],
  Debug: ["#c4b5fd", "debug"],
  Trace: ["#94a3b8", "trace"],
  Success: ["#86efac", "success"],
  Other: [""],
};
const logAliases = new Map(Object.entries(logLevels).flatMap(([level, [, ...words]]) => words.map(word => [word, level])));
const severityPattern = new RegExp("\\b(" + [...logAliases.keys()].join("|") + ")\\b", "i");
const ansiPattern = /\x1b\[[0-?]*[ -/]*[@-~]/g;
const logContent = $("#docker-log-content");
const logFind = $("#log-find");
const logFollow = $("#log-follow");
const logFilters = new Set();
let logEntries = [], visibleLogs = [], logMatches = [], matchIndex = -1;
let lastLogs, logPaused = false, logTimer, pendingLogs;
const ansiPalette = ["#000000","#cd3131","#0dbc79","#e5e510","#2472c8","#bc3fbc","#11a8cd","#e5e5e5",
  "#666666","#f14c4c","#23d18b","#f5f543","#3b8eea","#d670d6","#29b8db","#ffffff"];

function ansiColor(n) {
  if (!Number.isInteger(n) || n < 0) return "";
  if (n < 16) return ansiPalette[n];
  if (n > 255) return "";
  if (n >= 232) return "rgb(" + Array(3).fill(8 + (n - 232) * 10).join(",") + ")";
  return "rgb(" + [36, 6, 1].map(div => [0,95,135,175,215,255][Math.floor((n - 16) / div) % 6]).join(",") + ")";
}

function applyAnsi(style, escape) {
  if (!escape.endsWith("m")) return;
  const codes = escape.slice(2, -1).split(";").map(Number);
  for (let i = 0; i < codes.length; i++) {
    const code = codes[i];
    if (code === 0) style.color = style.backgroundColor = "";
    if (code === 39) style.color = "";
    if (code === 49) style.backgroundColor = "";
    const key = [4,10].includes(Math.floor(code / 10)) ? "backgroundColor" : "color";
    if ([3,4,9,10].includes(Math.floor(code / 10)) && code % 10 < 8) {
      style[key] = ansiColor(code % 10 + (code >= 90 ? 8 : 0));
    } else if (code === 38 || code === 48) {
      const mode = codes[++i];
      if (mode === 5) style[key] = ansiColor(codes[++i]);
      if (mode === 2 && i + 3 < codes.length) {
        style[key] = "rgb(" + codes.slice(i + 1, i + 4).join(",") + ")";
        i += 3;
      }
    }
  }
}

function parseLog(raw, index) {
  const clean = raw.replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\|$)/g, "").replace(/[\x00-\x08\x0b-\x1a\x1c-\x1f\x7f]/g, "");
  const plain = clean.replace(ansiPattern, "").replaceAll("\x1b", "");
  const stamp = plain.match(/^\d{4}-\d\d-\d\dT[\d:.+-]+Z?\s+/)?.[0] || "";
  const body = plain.slice(stamp.length).trimStart();
  let json;
  if (body.startsWith("{") || body.startsWith("[")) {
    try { json = JSON.parse(body); } catch { /* Keep malformed entries as text. */ }
  }
  const token = json ? json.level ?? json.severity ?? json.log_level ?? json.lvl : body.match(severityPattern)?.[0];
  const level = logAliases.get(String(token).toLowerCase()) || "Other";
  return {raw, clean, plain, stamp, json, token, level, number: index + 1, expanded: settings.docker_log_json === "true"};
}

function logButton(text, handler, title) {
  const button = dockerElement("button", text);
  button.type = "button";
  button.onclick = handler;
  if (title) button.title = title;
  return button;
}

function logText(entry) {
  if (entry.json && entry.expanded) {
    try { return entry.stamp + JSON.stringify(entry.json, null, 2); } catch { /* Deep JSON. */ }
  }
  return entry.clean;
}

function appendRun(target, text, style) {
  if (!style.color && !style.backgroundColor) return target.append(text);
  const span = dockerElement("span", text);
  Object.assign(span.style, style);
  target.append(span);
}

function decorateLog(entry, target, pattern, rules, query, color) {
  const text = logText(entry);
  const style = {};
  let offset = 0, levelSeen = false;
  for (const match of text.matchAll(pattern)) {
    const token = match[0];
    if (match.index > offset) appendRun(target, text.slice(offset, match.index), style);
    offset = match.index + token.length;
    if (token.startsWith("\x1b")) {
      if (settings.docker_log_ansi !== "false") applyAnsi(style, token);
      continue;
    }
    const lower = token.toLowerCase();
    const hit = lower === query;
    const part = dockerElement(hit ? "mark" : "span", token);
    if (hit) logMatches.push(part);
    else {
      const severity = !levelSeen && color && lower === String(entry.token).toLowerCase();
      if (severity) levelSeen = true;
      part.style.color = rules.get(lower) || (severity ? color : match.index < entry.stamp.length ? "#94a3b8" : style.color || "");
      part.style.backgroundColor = style.backgroundColor || "";
    }
    target.append(part);
  }
  if (offset < text.length) appendRun(target, text.slice(offset), style);
}

function moveLogMatch(step, scroll = true) {
  logMatches[matchIndex]?.classList.toggle("current", false);
  const count = logMatches.length;
  matchIndex = count ? (matchIndex + step + count) % count : -1;
  $("#log-matches").textContent = logFind.value ? (matchIndex + 1) + "/" + count : "";
  const active = logMatches[matchIndex];
  active?.classList.toggle("current", true);
  if (active && scroll) {
    logFollow.checked = false;
    active.scrollIntoView({block: "center", inline: "nearest"});
  }
}

function renderLogFilters() {
  const counts = {All: logEntries.length};
  for (const entry of logEntries) counts[entry.level] = (counts[entry.level] || 0) + 1;
  const bar = $("#log-filters");
  bar.replaceChildren();
  for (const level of ["All", ...Object.keys(logLevels)]) {
    if (!counts[level] && !logFilters.has(level) && level !== "All") continue;
    const button = logButton(level + " " + (counts[level] || 0), () => {
      if (level === "All") logFilters.clear();
      else if (!logFilters.delete(level)) logFilters.add(level);
      renderLogs();
    });
    button.setAttribute("aria-pressed", String(level === "All" ? !logFilters.size : logFilters.has(level)));
    bar.append(button);
  }
}

function renderLogs(find = false, appended = null) {
  logContent.classList.toggle("filtered", logFilters.size > 0);
  const top = logContent.scrollTop;
  const anchor = !appended && !logFollow.checked && [...logContent.children].find(row => row.offsetTop + row.offsetHeight > top);
  const delta = anchor ? top - anchor.offsetTop : 0;
  const query = (logFind.value || "").toLowerCase();
  const highlight = $("#log-highlight").checked;
  const rules = new Map(highlight ? logKeywords().map(r => [r.text.toLowerCase(), r.color]) : []);
  const escape = word => word.replace(/[.*+?^$()|[\]\\{}]/g, "\\$&");
  const words = (query ? [query] : [...rules.keys()]).map(escape);
  const pattern = new RegExp([ansiPattern.source, "\\x1b", ...words, query ? "" : severityPattern.source,
    query ? "" : "^\\d{4}-\\d\\d-\\d\\dT[\\d:.+-]+Z?\\s+"].filter(Boolean).join("|"), "gi");
  const fragment = document.createDocumentFragment();
  const current = matchIndex;
  logMatches = [];
  visibleLogs = logEntries.filter(e => !logFilters.size || logFilters.has(e.level));
  let replacement;
  for (const entry of appended || visibleLogs) {
    const row = dockerElement("span");
    row.dataset.number = entry.number;
    row.entry = entry;
    if (anchor && anchor.entry.raw === entry.raw) replacement = row;
    const color = highlight && logLevels[entry.level][0];
    if (color && settings.docker_log_whole === "true") row.style.backgroundColor = color + "20";
    const body = dockerElement("span");
    if (entry.json) body.append(logButton(entry.expanded ? "−" : "+", () => {
      entry.expanded = !entry.expanded;
      logFollow.checked = false;
      renderLogs();
    }, "Toggle formatted JSON"));
    decorateLog(entry, body, pattern, rules, query, color);
    row.append(body);
    row.append(logButton("Copy", async event => {
      try {
        await navigator.clipboard.writeText(entry.raw);
        event.target.textContent = "Copied";
      } catch { $("#log-message").textContent = "Clipboard unavailable. Select the line to copy it."; }
    }, "Copy log entry"));
    fragment.append(row);
  }
  if (appended) logContent.append(fragment);
  else logContent.replaceChildren(fragment);
  renderLogFilters();
  $("#log-message").textContent = visibleLogs.length ? "" : logEntries.length ? "No matching entries." : "No recent log entries.";
  logContent.scrollTop = logFollow.checked ? logContent.scrollHeight : replacement ? replacement.offsetTop + delta : top;
  matchIndex = find ? -1 : Math.max(0, Math.min(current, logMatches.length - 1));
  moveLogMatch(find ? 1 : 0, find);
}

// Docker returns a rolling tail. Keep the overlapping rows in place to avoid
// rebuilding thousands of DOM nodes every time a single line is appended.
function updateLogWindow(raw) {
  const lines = raw ? raw.replace(/\r?\n$/, "").split(/\r?\n/) : [];
  let start = logEntries.findIndex(entry => entry.raw === lines[0]);
  if (start >= 0 && (logEntries.length - start > lines.length ||
      !logEntries.slice(start).every((entry, i) => entry.raw === lines[i]))) start = -1;
  if (start < 0) {
    logEntries = lines.map(parseLog);
    renderLogs();
    return;
  }
  const retained = logEntries.slice(start);
  const appended = lines.slice(retained.length).map((line, index) => parseLog(line, retained.length + index));
  retained.forEach((entry, index) => { entry.number = index + 1; });
  logEntries = retained.concat(appended);
  if (logFind.value || logFilters.size || !logContent.firstElementChild) {
    renderLogs();
    return;
  }
  const anchor = logContent.children[start];
  const offset = anchor ? logContent.scrollTop - anchor.offsetTop : 0;
  for (let i = 0; i < start; i++) logContent.firstElementChild.remove();
  renderLogs(false, appended);
  if (!logFollow.checked && anchor) logContent.scrollTop = anchor.offsetTop + offset;
}

function scheduleLogs() {
  window.clearTimeout?.(logTimer);
  if (logDialog.open && !logPaused && document.visibilityState === "visible") {
    logTimer = window.setTimeout(refreshDockerLogs, 3000);
  }
}

async function showDockerLogs(container) {
  logDialog.container = container;
  $("#docker-log-title").textContent = container.name + " logs";
  logCount.value = settings.docker_log_lines || "1000";
  $("#log-highlight").checked = settings.docker_log_highlight !== "false";
  logFollow.checked = true;
  logPaused = false;
  $("#log-pause").textContent = "Pause";
  lastLogs = undefined;
  logEntries = [];
  renderLogs();
  $("#log-message").textContent = "Loading logs…";
  logDialog.showModal();
  await refreshDockerLogs(true);
}

async function refreshDockerLogs(force = false) {
  if (!force && (!logDialog.open || logPaused || document.visibilityState !== "visible")) return;
  if (pendingLogs && !force) return;
  const request = Symbol();
  logDialog.logRequest = request;
  if (pendingLogs) {
    try { await pendingLogs; } catch { /* The previous request reports its own error. */ }
    if (!logDialog.open || logDialog.logRequest !== request) return;
  }
  try {
    pendingLogs = api("/api/docker/containers/" + logDialog.container.id + "/logs");
    const response = await pendingLogs;
    if (!logDialog.open || logDialog.logRequest !== request || (!force && logPaused)) return;
    const selection = window.getSelection?.();
    if (!force && selection && !selection.isCollapsed && logContent.contains(selection.anchorNode)) return;
    const raw = response.logs || "";
    if (raw === lastLogs) {
      if (visibleLogs.length) $("#log-message").textContent = "";
      return;
    }
    updateLogWindow(raw);
    lastLogs = raw;
  } catch (error) {
    if (logDialog.logRequest === request) $("#log-message").textContent = error.message.trim();
  } finally {
    pendingLogs = undefined;
    scheduleLogs();
  }
}

logDialog.onclose = () => {
  logDialog.logRequest = null;
  scheduleLogs();
  logEntries = visibleLogs = logMatches = [];
  lastLogs = undefined;
  logContent.replaceChildren();
};
document.addEventListener("visibilitychange", scheduleLogs);
$("#log-pause").onclick = event => {
  logPaused = !logPaused;
  event.target.textContent = logPaused ? "Resume" : "Pause";
  if (logPaused) scheduleLogs();
  else refreshDockerLogs();
};
logFollow.onchange = () => {
  if (logFollow.checked) logContent.scrollTop = logContent.scrollHeight;
};
logContent.onscroll = () => {
  logFollow.checked = logContent.scrollHeight - logContent.clientHeight - logContent.scrollTop <= 2;
};
$("#log-highlight").onchange = () => renderLogs();
logFind.oninput = () => renderLogs(true);
logFind.onkeydown = event => {
  if (event.key === "Enter") {
    event.preventDefault();
    moveLogMatch(event.shiftKey ? -1 : 1);
  }
};
$("#log-prev").onclick = () => moveLogMatch(-1);
$("#log-next").onclick = () => moveLogMatch(1);
$("#log-download").onclick = () => {
  const link = document.createElement("a");
  link.download = logDialog.container.name + ".log";
  link.href = URL.createObjectURL(new Blob(visibleLogs.map(entry => entry.raw + "\n"), {type: "text/plain"}));
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(link.href), 1000);
};

$("#docker-log-form").onsubmit = async event => {
  event.preventDefault();
  if (logApply.disabled) return;
  logApply.disabled = logCount.disabled = true;
  try {
    const saved = await api("/api/settings", {
      method: "PUT",
      headers: {"Content-Type": "application/json"},
      body: JSON.stringify({docker_log_lines: String(logCount.valueAsNumber)}),
    });
    settings.docker_log_lines = saved.docker_log_lines;
    $("#docker-log-lines").value = logCount.value = saved.docker_log_lines;
    if (logDialog.open) await refreshDockerLogs(true);
  } catch (error) {
    logCount.value = settings.docker_log_lines || "1000";
    alert(error.message);
  } finally {
    logApply.disabled = logCount.disabled = false;
  }
};

async function loadDockerSettings() {
  const request = ++dockerSettingsRequest;
  for (const key of dockerFlags) {
    dockerFlag(key).checked = settings[key] === "true" || (settings[key] == null && ["docker_log_highlight", "docker_log_ansi"].includes(key));
  }
  $("#log-keywords").replaceChildren();
  logKeywords().forEach(addLogKeyword);
  $("#docker-enabled").checked = settings.docker_enabled === "true";
  $("#docker-log-lines").value = settings.docker_log_lines || "1000";
  const status = $("#docker-configuration-status");
  status.hidden = false;
  status.textContent = "Checking Docker socket…";
  try {
    const config = await api("/api/docker/configuration");
    if (request !== dockerSettingsRequest) return;
    status.textContent = [config.socketConfigured ? "" : "Docker socket is not mounted.", config.error].filter(Boolean).join(" ");
  } catch (error) {
    if (request !== dockerSettingsRequest) return;
    status.textContent = error.message.trim();
  }
  status.hidden = !status.textContent;
}

function dockerSettingsPayload() {
  return {
    ...Object.fromEntries(dockerFlags.map(key => [key, String(dockerFlag(key).checked)])),
    docker_log_keywords: JSON.stringify([...$("#log-keywords").children].map(row => ({
      text: row.children[0].value.trim(), color: row.children[1].value,
    })).filter(rule => rule.text)),
    docker_enabled: String($("#docker-enabled").checked),
    docker_log_lines: $("#docker-log-lines").value,
  };
}

$("#docker-refresh").onclick = () => refreshDockerPage(true);
window.addEventListener("hashchange", render);
document.addEventListener("visibilitychange", () => refreshDockerPage());
window.addEventListener("focus", () => refreshDockerPage());
setInterval(refreshDockerPage, 10000);
