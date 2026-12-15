const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

function popup(status = 200, body = '{"count":2,"skipped":2}', settings = {}) {
  const elements = new Map();
  for (const id of ["instance-url", "status", "sync-mode", "sync-import", "backup-browser", "backup-simplemark"]) {
    elements.set(`#${id}`, {
      value: id === "sync-mode" ? "merge" : "",
      addEventListener(_type, listener) { this.listener = listener; },
    });
  }
  const requests = [];
  const permissions = [];
  const executions = [];
  const updates = [];
  let tabURL = "";
  const context = {
    URL, Blob, FormData, setTimeout, clearTimeout,
    location: { origin: "https://simplemark.example" },
    document: {
      querySelector: selector => elements.get(selector),
      querySelectorAll: () => [],
    },
    fetch: async (url, options) => {
      requests.push({ url, options });
      if (settings.redirect) throw new TypeError("redirect blocked");
      return { status, ok: status === 200, text: async () => body };
    },
    chrome: {
      storage: { local: { get: async () => ({ simplemarkOrigin: "" }), set: async () => {} } },
      permissions: { request: async value => { permissions.push(value); return true; } },
      bookmarks: { getTree: async () => [{ children: [{ id: "1", title: "Bar", children: settings.bookmarks || [] }] }] },
      tabs: {
        create: async ({ url }) => { tabURL = url; return { id: 1 }; },
        get: async () => ({ status: "complete", url: settings.tabURL || tabURL }),
        update: async (_id, value) => { updates.push(value); },
        remove: async () => {},
        onUpdated: { addListener() {}, removeListener() {} },
      },
      scripting: { executeScript: async ({ func, args, world }) => {
        executions.push(world);
        context.location.origin = settings.scriptOrigin || new URL(tabURL).origin;
        return [{ result: await func(...args) }];
      } },
    },
  };
  vm.createContext(context);
  vm.runInContext(fs.readFileSync(path.join(__dirname, "popup.js"), "utf8"), context);
  elements.get("#instance-url").value = "https://simplemark.example";
  return { elements, requests, permissions, executions, updates, callSimplemark: vm.runInContext("callSimplemark", context) };
}

test("sync leaves missing titles blank for server domain naming", async () => {
  const { elements, requests } = popup(200, "{}", { bookmarks: [{ url: "https://sub.example.org/path" }] });
  await elements.get("#sync-import").listener();
  const html = await requests[0].options.body.get("file").text();
  assert.ok(html.includes('<A HREF="https://sub.example.org/path"></A>'));
});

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

test("sync rejects tabs redirected to another scheme, host, or port", async () => {
  for (const tabURL of ["http://simplemark.example/", "https://other.example/", "https://simplemark.example:444/"]) {
    const { elements, requests, executions } = popup(200, undefined, { tabURL });
    await elements.get("#sync-import").listener();
    assert.equal(requests.length, 0);
    assert.equal(executions.length, 0);
    assert.match(elements.get("#status").textContent, /different origin/);
  }
});

test("sync rechecks origin inside an isolated world", async () => {
  const { elements, requests, executions } = popup(200, undefined, { scriptOrigin: "https://other.example" });
  await elements.get("#sync-import").listener();
  assert.equal(requests.length, 0);
  assert.deepEqual(executions, ["ISOLATED"]);
  assert.match(elements.get("#status").textContent, /changed origin/);
});

test("sync refuses request redirects and reports failure", async () => {
  const { elements, requests, executions } = popup(200, undefined, { redirect: true });
  await elements.get("#sync-import").listener();
  assert.equal(requests.length, 1);
  assert.equal(requests[0].options.redirect, "error");
  assert.deepEqual(executions, ["ISOLATED"]);
  assert.match(elements.get("#status").textContent, /failed or was redirected/);
});

test("authentication opens the configured same-origin login page", async () => {
  const { elements, requests, updates } = popup(401, undefined, { tabURL: "https://simplemark.example/login" });
  await elements.get("#sync-import").listener();
  assert.equal(requests[0].options.credentials, "same-origin");
  assert.equal(requests[0].options.redirect, "error");
  assert.equal(updates[0].url, "https://simplemark.example/login");
  assert.match(elements.get("#status").textContent, /Sign in/);
});

test("backup uses the same redirect restrictions", async () => {
  const { callSimplemark, requests } = popup(200, "<html>bookmarks</html>");
  const result = await callSimplemark("https://simplemark.example", "backup");
  assert.equal(requests[0].url, "https://simplemark.example/api/export");
  assert.equal(requests[0].options.redirect, "error");
  assert.equal(result.html, "<html>bookmarks</html>");
});
