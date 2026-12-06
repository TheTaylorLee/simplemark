const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

function popup(status = 200, body = '{"count":2,"skipped":2}') {
  const elements = new Map();
  for (const id of ["instance-url", "status", "sync-mode", "sync-import", "backup-browser", "backup-simplemark"]) {
    elements.set(`#${id}`, {
      value: id === "sync-mode" ? "merge" : "",
      addEventListener(_type, listener) { this.listener = listener; },
    });
  }
  const requests = [];
  const permissions = [];
  const context = {
    URL, Blob, FormData, setTimeout, clearTimeout,
    location: { origin: "https://simplemark.example" },
    document: {
      querySelector: selector => elements.get(selector),
      querySelectorAll: () => [],
    },
    fetch: async (url, options) => {
      requests.push({ url, options });
      return { status, ok: status === 200, text: async () => body };
    },
    chrome: {
      storage: { local: { get: async () => ({ simplemarkOrigin: "" }), set: async () => {} } },
      permissions: { request: async value => { permissions.push(value); return true; } },
      bookmarks: { getTree: async () => [{ children: [{ id: "1", title: "Bar", children: [] }] }] },
      tabs: {
        create: async () => ({ id: 1 }),
        get: async () => ({ status: "complete" }),
        remove: async () => {},
        onUpdated: { addListener() {}, removeListener() {} },
      },
      scripting: { executeScript: async ({ func, args }) => [{ result: await func(...args) }] },
    },
  };
  vm.createContext(context);
  vm.runInContext(fs.readFileSync(path.join(__dirname, "popup.js"), "utf8"), context);
  elements.get("#instance-url").value = "https://simplemark.example";
  return { elements, requests, permissions };
}

test("sync defaults to merge and replacement uses a distinct endpoint", async () => {
  const { elements, requests } = popup();
  await elements.get("#sync-import").listener();
  assert.equal(requests[0].url, "https://simplemark.example/api/import");
  assert.match(elements.get("#status").textContent, /Skipped 2 unsupported bookmarks/);
  elements.get("#sync-mode").value = "replace";
  await elements.get("#sync-import").listener();
  assert.equal(requests[1].url, "https://simplemark.example/api/import/replace");
  assert.match(elements.get("#status").textContent, /Replaced/);
  assert.match(elements.get("#status").textContent, /Skipped 2 unsupported bookmarks/);
});

test("site permission excludes the port while retaining it for requests", async () => {
  const { elements, permissions } = popup();
  elements.get("#instance-url").value = "http://127.0.0.1:2222";
  await elements.get("#sync-import").listener();
  assert.equal(permissions[0].origins[0], "http://127.0.0.1/*");
  assert.equal(elements.get("#instance-url").value, "http://127.0.0.1:2222");
});

test("sync reports when an older server cannot provide a skipped count", async () => {
  const { elements } = popup(200, '{"count":2}');
  await elements.get("#sync-import").listener();
  assert.match(elements.get("#status").textContent, /Skipped count unavailable/);
});

test("replace explains when the server does not have the endpoint", async () => {
  const { elements } = popup(404);
  elements.get("#sync-mode").value = "replace";
  await elements.get("#sync-import").listener();
  assert.match(elements.get("#status").textContent, /update or rebuild the Simplemark server/);
});
