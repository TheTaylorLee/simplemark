const dockerExpandedProjects = new Set();
const dockerPendingActions = new Map();
let dockerRefreshRunning = false;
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
  restart: "M20 7v5h-5m5 0a8 8 0 1 1-2.3-5.7L20 9",
  redeploy: "M4 11V6l8-4 8 4v5m-16-5 8 4 8-4M12 10v5m-5 2 5 5 5-5m-5 5v-7",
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
  actions.append(dockerButton("Logs", "logs", () => showDockerLogs(container)));
  row.append(summary, status, actions);
  return row;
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
    const group = dockerElement("details", "", "docker-project");
    group.open = dockerExpandedProjects.has(project);
    group.dataset.project = project;
    group.ontoggle = () => {
      if (!group.isConnected) return;
      if (group.open) dockerExpandedProjects.add(project);
      else dockerExpandedProjects.delete(project);
      updateDockerStackToggle();
    };
    const rows = dockerElement("ul", "", "docker-rows");
    rows.append(...projects.get(project).map(dockerContainerRow));
    group.append(dockerElement("summary", project), rows);
    fragment.append(group);
  }
  if (standalone.length) {
    const section = dockerElement("section", "", "docker-project");
    const rows = dockerElement("ul", "", "docker-rows");
    rows.append(...standalone.map(dockerContainerRow));
    section.append(dockerElement("h2", "Standalone containers"), rows);
    fragment.append(section);
  }
  if (!containers.length) fragment.append(dockerElement("p", "No containers found."));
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

async function refreshDockerPage(force = false) {
  const page = $("#docker-page");
  if (page.hidden || document.hidden) return;
  if (dockerRefreshRunning || (!force && $("#docker-containers").contains(document.activeElement))) return;
  dockerRefreshRunning = true;
  const status = $("#docker-status");
  if (!$("#docker-containers").hasChildNodes()) status.textContent = "Loading containers…";
  const inventory = api("/api/docker/containers").then(containers => {
    if (page.hidden || (!force && $("#docker-containers").contains(document.activeElement))) return;
    renderDockerContainers(containers);
    status.textContent = dockerActionMessage;
  }).catch(error => { status.textContent = error.message.trim(); });
  try {
    await inventory;
  } finally {
    dockerRefreshRunning = false;
  }
}

async function performDockerAction(container, action) {
  const key = dockerProjectKey(container);
  if (dockerPendingActions.has(key)) return;
  if (action === "redeploy" && !confirm("Redeploy " + container.project + "/" + container.service + "? All replicas of this service will be recreated.")) return;
  dockerPendingActions.set(key, true);
  dockerActionMessage = action + " requested for " + container.name + "…";
  $("#docker-status").textContent = dockerActionMessage;
  refreshDockerPage(true);
  try {
    let job = await api("/api/docker/containers/" + container.id + "/" + action, { method: "POST" });
    while (job.state === "running") {
      await new Promise(resolve => setTimeout(resolve, 1200));
      job = await api("/api/docker/jobs/" + job.id);
    }
    dockerActionMessage = job.error || "Operation completed for " + container.name + ".";
  } catch (error) {
    dockerActionMessage = error.message.trim();
  } finally {
    dockerPendingActions.delete(key);
    $("#docker-status").textContent = dockerActionMessage;
    refreshDockerPage(true);
  }
}

async function showDockerLogs(container) {
  const dialog = $("#docker-log-dialog");
  const content = $("#docker-log-content");
  $("#docker-log-title").textContent = container.name + " logs";
  content.textContent = "Loading logs…";
  const request = Symbol();
  dialog.logRequest = request;
  dialog.showModal();
  try {
    const response = await api("/api/docker/containers/" + container.id + "/logs");
    if (dialog.open && dialog.logRequest === request) {
      content.textContent = response.logs || "No recent log entries.";
      content.scrollTop = content.scrollHeight;
    }
  } catch (error) {
    if (dialog.logRequest === request) content.textContent = error.message.trim();
  }
}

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
setInterval(refreshDockerPage, 10000);
