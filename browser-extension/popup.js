const instanceUrl = document.querySelector("#instance-url");
const statusMessage = document.querySelector("#status");
const actionButtons = [...document.querySelectorAll(".actions button")];

chrome.storage.local.get({ simplemarkOrigin: "" }).then(({ simplemarkOrigin }) => {
  instanceUrl.value = simplemarkOrigin;
});

instanceUrl.addEventListener("change", () => {
  const origin = parseInstanceOrigin(instanceUrl.value);
  if (origin) chrome.storage.local.set({ simplemarkOrigin: origin });
});

document.querySelector("#sync-import").addEventListener("click", () => {
  const replace = document.querySelector("#sync-mode").value === "replace";
  return run(async () => {
    const origin = await requestInstanceAccess();
    const browserTree = await chrome.bookmarks.getTree();
    if (!browserTree[0]?.children?.length) throw new Error("Could not read the browser bookmark folders. No changes were made.");
    const html = browserTreeToNetscapeHTML(browserTree);
    const result = await callSimplemark(origin, replace ? "replace" : "import", html);
    const summary = replace
      ? `Replaced Simplemark bookmarks with ${result.count} browser bookmarks and folders.`
      : `Merged ${result.count} browser bookmarks and folders into Simplemark.`;
    statusMessage.textContent = result.skipped === null
      ? `${summary} Skipped count unavailable; update the Simplemark server.`
      : `${summary} Skipped ${result.skipped} unsupported bookmark${result.skipped === 1 ? "" : "s"}.`;
  });
});

document.querySelector("#backup-browser").addEventListener("click", () => run(async () => {
  const tree = await chrome.bookmarks.getTree();
  downloadHTML(browserTreeToNetscapeHTML(tree), "simplemark-browser-bookmarks");
  statusMessage.textContent = "Browser bookmark backup downloaded.";
}));

document.querySelector("#backup-simplemark").addEventListener("click", () => run(async () => {
  const origin = await requestInstanceAccess();
  const result = await callSimplemark(origin, "backup");
  downloadHTML(result.html, "simplemark-bookmarks");
  statusMessage.textContent = "Simplemark bookmark backup downloaded.";
}));

async function run(operation) {
  actionButtons.forEach(button => { button.disabled = true; });
  statusMessage.textContent = "Working…";
  try {
    await operation();
  } catch (error) {
    statusMessage.textContent = error instanceof Error ? error.message : String(error);
  } finally {
    actionButtons.forEach(button => { button.disabled = false; });
  }
}

function parseInstanceOrigin(value) {
  try {
    const url = new URL(value.trim());
    if (!["http:", "https:"].includes(url.protocol) || url.username || url.password) return "";
    return url.origin;
  } catch {
    return "";
  }
}

async function requestInstanceAccess() {
  const origin = parseInstanceOrigin(instanceUrl.value);
  if (!origin) throw new Error("Enter a valid Simplemark webpage URL using HTTP or HTTPS.");
  const url = new URL(origin);
  const granted = await chrome.permissions.request({ origins: [`${url.protocol}//${url.hostname}/*`] });
  if (!granted) throw new Error("Permission to access this Simplemark site was not granted.");
  await chrome.storage.local.set({ simplemarkOrigin: origin });
  instanceUrl.value = origin;
  return origin;
}

async function callSimplemark(origin, operation, html = "") {
  const tab = await chrome.tabs.create({ url: `${origin}/`, active: false });
  let keepTab = false;
  try {
    const loadedTab = await waitForTabLoad(tab.id);
    if (parseInstanceOrigin(loadedTab.url || "") !== origin) {
      throw new Error("The Simplemark tab redirected to a different origin. No bookmarks were sent.");
    }
    const [execution] = await chrome.scripting.executeScript({
      target: { tabId: tab.id },
      world: "ISOLATED",
      func: async (expectedOrigin, action, browserHTML) => {
        if (location.origin !== expectedOrigin) {
          return { ok: false, error: "The Simplemark tab changed origin. No bookmarks were sent." };
        }
        const request = async (url, options) => {
          try {
            return await fetch(url, { ...options, redirect: "error" });
          } catch (error) {
            throw new Error(`Simplemark request failed or was redirected: ${error.message}`);
          }
        };
        const parseResponse = async response => {
          if (response.status === 401) return { authRequired: true };
          const text = await response.text();
          let data = {};
          try {
            data = JSON.parse(text);
          } catch {
            data = {};
          }
          if (!response.ok) {
            return { ok: false, error: data.error || `Simplemark returned HTTP ${response.status}.` };
          }
          return { ok: true, text, data };
        };

        if (action === "import" || action === "replace") {
          const form = new FormData();
          form.append("file", new Blob([browserHTML], { type: "text/html" }), "browser-bookmarks.html");
          const response = await request(`${expectedOrigin}/api/import${action === "replace" ? "/replace" : ""}`, {
            method: "POST",
            credentials: "same-origin",
            body: form,
          });
          if (action === "replace" && response.status === 404) {
            return { ok: false, error: "Replace endpoint not found. Check the Simplemark URL and update or rebuild the Simplemark server." };
          }
          const result = await parseResponse(response);
          if (!result.ok) return result;
          if (!Number.isInteger(result.data.count) || result.data.count < 0) {
            return { ok: false, error: "Simplemark returned an invalid import response. Check that the server supports this sync mode." };
          }
          const skipped = Number.isInteger(result.data.skipped) && result.data.skipped >= 0
            ? result.data.skipped
            : null;
          return { ok: true, count: result.data.count, skipped };
        }

        const response = await request(`${expectedOrigin}/api/export`, { credentials: "same-origin" });
        const result = await parseResponse(response);
        if (!result.ok) return result;
        return { ok: true, html: result.text };
      },
      args: [origin, operation, html],
    });

    const result = execution?.result;
    if (result?.authRequired) {
      keepTab = true;
      await chrome.tabs.update(tab.id, { url: `${origin}/login`, active: true });
      throw new Error("Sign in to Simplemark in the opened tab, then retry.");
    }
    if (!result?.ok) throw new Error(result?.error || "Could not sync with Simplemark.");
    return result;
  } finally {
    if (!keepTab) await chrome.tabs.remove(tab.id).catch(() => {});
  }
}

function waitForTabLoad(tabId) {
  return new Promise((resolve, reject) => {
    let settled = false;
    const timeout = setTimeout(() => finish(new Error("Timed out loading Simplemark.")), 30000);
    const onUpdated = (updatedTabId, changeInfo, tab) => {
      if (updatedTabId === tabId && changeInfo.status === "complete") finish(null, tab);
    };
    const finish = (error, tab) => {
      if (settled) return;
      settled = true;
      clearTimeout(timeout);
      chrome.tabs.onUpdated.removeListener(onUpdated);
      if (error) reject(error);
      else resolve(tab);
    };
    chrome.tabs.onUpdated.addListener(onUpdated);
    chrome.tabs.get(tabId).then(tab => {
      if (tab.status === "complete") finish(null, tab);
    }).catch(finish);
  });
}

function browserTreeToNetscapeHTML(tree) {
  const roots = tree[0]?.children || [];
  const bookmarkBar = roots.find(node => node.id === "1") ||
    roots.find(node => /bookmark|favorite/i.test(node.title) && /bar|toolbar/i.test(node.title)) ||
    roots[0];
  const otherBookmarks = roots.find(node => node.id === "2") ||
    roots.find(node => /other/i.test(node.title));
  const additionalRoots = roots.filter(node => node !== bookmarkBar && node !== otherBookmarks);
  const lines = [
    "<!DOCTYPE NETSCAPE-Bookmark-file-1>",
    '<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">',
    "<TITLE>Bookmarks</TITLE>",
    "<H1>Bookmarks</H1>",
    "<DL><p>",
  ];

  if (bookmarkBar) appendNetscapeFolder(lines, "Favorites Bar", bookmarkBar.children || [], 1);
  if (otherBookmarks || additionalRoots.length) {
    const items = [...(otherBookmarks?.children || [])];
    for (const root of additionalRoots) {
      items.push({ title: root.title, children: root.children || [] });
    }
    appendNetscapeFolder(lines, "Other Favorites", items, 1);
  }
  lines.push("</DL><p>");
  return lines.join("\n");
}

function appendNetscapeFolder(lines, title, children, depth) {
  const indent = "    ".repeat(depth);
  lines.push(`${indent}<DT><H3>${escapeHTML(title)}</H3>`, `${indent}<DL><p>`);
  appendNetscapeNodes(lines, children, depth + 1);
  lines.push(`${indent}</DL><p>`);
}

function appendNetscapeNodes(lines, nodes, depth) {
  const indent = "    ".repeat(depth);
  for (const node of nodes) {
    if (node.url) {
      lines.push(`${indent}<DT><A HREF="${escapeHTML(node.url)}">${escapeHTML(node.title || node.url)}</A>`);
    } else {
      lines.push(`${indent}<DT><H3>${escapeHTML(node.title || "Untitled folder")}</H3>`, `${indent}<DL><p>`);
      appendNetscapeNodes(lines, node.children || [], depth + 1);
      lines.push(`${indent}</DL><p>`);
    }
  }
}

function escapeHTML(value) {
  return String(value || "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function downloadHTML(content, filename) {
  const blob = new Blob([content], { type: "text/html;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `${filename}-${new Date().toISOString().slice(0, 10)}.html`;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}
