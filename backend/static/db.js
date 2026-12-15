const $ = selector => document.querySelector(selector);
const pageCursors = [""];
let pageIndex = 0;
let hasMore = false;
let nextCursor = "";

async function api(path, options = {}) {
  const response = await fetch(path, options);
  if (!response.ok) {
    let message = response.statusText;
    try {
      const body = await response.json();
      message = body.error || message;
    } catch (error) {
      console.error("Could not read database API error:", error);
    }
    throw new Error(message);
  }
  return response.status === 204 ? null : response.json();
}

function setStatus(message, isError = false) {
  const status = $("#db-status");
  status.textContent = message;
  status.classList.toggle("error", isError);
}

function decodeBase64(value) {
  const binary = atob(value);
  return Uint8Array.from(binary, char => char.charCodeAt(0));
}

function encodeBase64(bytes) {
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000));
  }
  return btoa(binary);
}

function describeValue(valueBase64) {
  const bytes = decodeBase64(valueBase64);
  try {
    return { text: new TextDecoder("utf-8", { fatal: true }).decode(bytes), binary: false };
  } catch {
    return { text: valueBase64, binary: true };
  }
}

function makeButton(label, className, action) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = `button ${className}`;
  button.textContent = label;
  button.addEventListener("click", action);
  return button;
}

function renderEntries(entries) {
  const list = $("#entry-list");
  list.replaceChildren();
  for (const entry of entries) {
    const row = document.createElement("tr");
    const keyCell = document.createElement("td");
    const key = document.createElement("code");
    key.textContent = entry.key;
    keyCell.appendChild(key);

    const valueCell = document.createElement("td");
    const value = describeValue(entry.valueBase64);
    if (value.binary) {
      const label = document.createElement("span");
      label.className = "binary-label";
      label.textContent = "Base64 bytes";
      valueCell.appendChild(label);
    }
    const preview = document.createElement("div");
    preview.className = "value-preview";
    preview.textContent = value.text;
    valueCell.appendChild(preview);

    const actionsCell = document.createElement("td");
    const actions = document.createElement("div");
    actions.className = "row-actions";
    if (entry.key.startsWith("setting:auth_") || entry.key === "setting:widget_configs") {
      actions.textContent = "Protected";
    } else {
      actions.append(
        makeButton("Edit", "secondary", () => openEditor(entry)),
        makeButton("Delete", "secondary", () => removeEntry(entry.key)),
      );
    }
    actionsCell.appendChild(actions);
    row.append(keyCell, valueCell, actionsCell);
    list.appendChild(row);
  }
}

function formatBytes(bytes) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let unit = 0;
  while (bytes >= 1024 && unit < units.length - 1) {
    bytes /= 1024;
    unit++;
  }
  return bytes.toLocaleString(undefined, { maximumFractionDigits: 2 }) + " " + units[unit];
}

async function loadEntries() {
  setStatus("Loading database entries...");
  const query = new URLSearchParams({ prefix: $("#key-prefix").value, limit: "50" });
  const cursor = pageCursors[pageIndex];
  if (cursor) query.set("cursor", cursor);
  try {
    const result = await api(`/api/db/entries?${query}`);
    const usage = result.diskUsage;
    $("#db-usage").textContent = usage
      ? `Disk usage ${formatBytes(usage.allocatedBytes)} · Apparent size ${formatBytes(usage.apparentBytes)}`
      : "Disk usage unavailable";
    renderEntries(result.entries);
    hasMore = result.hasMore;
    nextCursor = result.nextCursor;
    $("#previous-page").disabled = pageIndex === 0;
    $("#next-page").disabled = !hasMore;
    $("#page-indicator").textContent = `Page ${pageIndex + 1}`;
    setStatus(`${result.entries.length} entries loaded.`);
  } catch (error) {
    renderEntries([]);
    hasMore = false;
    $("#previous-page").disabled = pageIndex === 0;
    $("#next-page").disabled = true;
    setStatus(error.message, true);
    return false;
  }
  return true;
}

function startNewEntry() {
  $("#entry-dialog-title").textContent = "New entry";
  $("#original-key").value = "";
  $("#entry-key").value = "";
  $("#value-format").value = "text";
  $("#entry-value").value = "";
  $("#entry-dialog").showModal();
  $("#entry-key").focus();
}

function openEditor(entry) {
  const value = describeValue(entry.valueBase64);
  $("#entry-dialog-title").textContent = "Edit entry";
  $("#original-key").value = entry.key;
  $("#entry-key").value = entry.key;
  $("#value-format").value = value.binary ? "base64" : "text";
  $("#entry-value").value = value.text;
  $("#entry-dialog").showModal();
  $("#entry-key").focus();
}

async function removeEntry(key) {
  if (!window.confirm(`Delete database entry "${key}"? This cannot be undone.`)) return;
  try {
    await api("/api/db/entry", {
      method: "DELETE",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ key }),
    });
    if (await loadEntries()) setStatus(`Deleted ${key}.`);
  } catch (error) {
    setStatus(error.message, true);
  }
}

$("#entry-form").addEventListener("submit", async event => {
  event.preventDefault();
  const key = $("#entry-key").value;
  let valueBase64;
  try {
    valueBase64 = $("#value-format").value === "base64"
      ? encodeBase64(decodeBase64($("#entry-value").value))
      : encodeBase64(new TextEncoder().encode($("#entry-value").value));
  } catch {
    setStatus("Value is not valid Base64.", true);
    return;
  }
  try {
    await api("/api/db/entry", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ originalKey: $("#original-key").value, key, valueBase64 }),
    });
    $("#entry-dialog").close();
    pageCursors.splice(1);
    pageIndex = 0;
    if (await loadEntries()) setStatus(`Saved ${key}.`);
  } catch (error) {
    setStatus(error.message, true);
  }
});

$("#new-entry").addEventListener("click", startNewEntry);
$("#cancel-entry").addEventListener("click", () => $("#entry-dialog").close());
$("#search-keys").addEventListener("click", () => {
  pageCursors.splice(1);
  pageIndex = 0;
  loadEntries();
});
$("#key-prefix").addEventListener("keydown", event => {
  if (event.key === "Enter") {
    event.preventDefault();
    $("#search-keys").click();
  }
});
$("#previous-page").addEventListener("click", () => {
  if (pageIndex === 0) return;
  pageIndex -= 1;
  loadEntries();
});
$("#next-page").addEventListener("click", () => {
  if (!hasMore) return;
  pageCursors[pageIndex + 1] = nextCursor;
  pageIndex += 1;
  loadEntries();
});

loadEntries();
