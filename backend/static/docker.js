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

function dockerProjectKey(container) {
  return container.project ? "project:" + container.project : "container:" + container.id;
}

function dockerContainerRow(container) {
  const row = dockerElement("li", "", "docker-row");
  const summary = dockerElement("div", "", "docker-container-name");
  summary.append(dockerElement("strong", container.name), dockerElement("div", container.image, "docker-image"));
  const status = dockerElement("div", container.status || container.state, "docker-state");
  const metrics = [container.cpu && "CPU " + container.cpu, container.memory && "Memory " + container.memory].filter(Boolean);
  if (metrics.length) status.append(dockerElement("small", metrics.join(" · ")));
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
      (page.hidden && searchPanel.hidden && dockerInventoryTime))) return;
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
    dockerInventoryError = "";
    if (!force && dockerControlsActive()) return;
    renderDockerContainers(containers);
    status.textContent = dockerActionMessage;
  } catch (error) {
    dockerInventoryError = error.message.trim();
    status.textContent = dockerInventoryError;
  } finally {
    dockerRefreshRunning = false;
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

async function showDockerLogs(container) {
  logDialog.container = container;
  $("#docker-log-title").textContent = container.name + " logs";
  logCount.value = settings.docker_log_lines || "1000";
  logDialog.showModal();
  await refreshDockerLogs();
}

async function refreshDockerLogs() {
  const content = $("#docker-log-content");
  content.textContent = "Loading logs…";
  const request = Symbol();
  logDialog.logRequest = request;
  try {
    const response = await api("/api/docker/containers/" + logDialog.container.id + "/logs");
    if (!logDialog.open || logDialog.logRequest !== request) return;
    if (!response.logs) {
      content.textContent = "No recent log entries.";
      return;
    }
    const fragment = document.createDocumentFragment();
    for (const line of response.logs.replace(/\r?\n$/, "").split(/\r?\n/)) {
      const row = document.createElement("span");
      row.textContent = line;
      fragment.append(row);
    }
    content.replaceChildren(fragment);
    content.scrollTop = content.scrollHeight;
  } catch (error) {
    if (logDialog.logRequest === request) content.textContent = error.message.trim();
  }
}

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
    if (logDialog.open) await refreshDockerLogs();
  } catch (error) {
    logCount.value = settings.docker_log_lines || "1000";
    alert(error.message);
  } finally {
    logApply.disabled = logCount.disabled = false;
  }
};

async function loadDockerSettings() {
  const request = ++dockerSettingsRequest;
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
    docker_enabled: String($("#docker-enabled").checked),
    docker_log_lines: $("#docker-log-lines").value,
  };
}

$("#docker-refresh").onclick = () => refreshDockerPage(true);
window.addEventListener("hashchange", render);
document.addEventListener("visibilitychange", () => refreshDockerPage());
window.addEventListener("focus", () => refreshDockerPage());
setInterval(refreshDockerPage, 10000);
