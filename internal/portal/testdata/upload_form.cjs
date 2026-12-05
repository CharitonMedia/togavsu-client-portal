// Run with Node's standard library; the Go test supplies the served portal script.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const script = fs.readFileSync(0, "utf8");

function page(files, responses = []) {
  const events = {}, inputEvents = {}, requests = [], timers = [];
  const input = { files, addEventListener: (name, fn) => { inputEvents[name] = fn; }, focus() { this.focused = true; } };
  const list = { children: [], appendChild(li) { this.children.push(li); } };
  const form = {
    addEventListener: (name, fn) => { events[name] = fn; },
    querySelector: () => input,
    getAttribute: name => ({ "data-upload": "/client/upload", "data-matter": "matter-one" })[name]
  };
  const documentEvents = {};
  const document = {
    body: { getAttribute: name => name === "data-context" ? "context-token" : null },
    addEventListener: (name, fn) => { documentEvents[name] = fn; },
    getElementById: id => ({ "upload-form": form, "upload-results": list })[id],
    createElement: () => ({})
  };
  const window = {};
  window.parent = window;
  vm.runInNewContext(script, {
    document, window, URL,
    location: { href: "https://portal.example.test/client/documents" },
    setTimeout: fn => timers.push(fn),
    fetch: (url, options) => {
      requests.push({ url: new URL(url, "https://portal.example.test"), options });
      const response = responses.shift();
      return response instanceof Error ? Promise.reject(response) : Promise.resolve(response);
    }
  });
  documentEvents.DOMContentLoaded();
  function fire(fn) {
    assert.equal(typeof fn, "function", "missing validation/submit listener");
    let prevented = false;
    fn({ preventDefault() { prevented = true; } });
    assert.ok(prevented, "browser navigation/default validation was not prevented");
  }
  return { input, list, requests, timers, submit: () => fire(events.submit), invalid: () => fire(inputEvents.invalid) };
}

async function run() {
  // Native required validation (click/Enter) and a direct submit use the same feedback.
  for (const event of ["invalid", "submit"]) {
    const p = page([]);
    p[event]();
    assert.equal(p.list.children.length, 1);
    assert.equal(p.list.children[0].textContent, "Choose at least one file to upload.");
    assert.equal(p.list.children[0].className, "failed");
    assert.ok(p.input.focused);
    assert.equal(p.requests.length, 0);
    assert.equal(p.timers.length, 0);
  }
  const good = { name: "Good.pdf", size: 12 }, bad = { name: "Bad.pdf", size: 3 };
  const p = page([], [
    { ok: false, status: 400, json: async () => ({ message: "That file has to be a PDF, Word, Excel, text, or image file." }) },
    { ok: true, status: 201, json: async () => ({ name: good.name }) }
  ]);
  p.submit();
  p.input.files = [bad, good];
  p.submit();
  // Drain promise work without a timer or a test deadline.
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(p.requests.length, 2);
  for (const [i, file] of [bad, good].entries()) {
    const r = p.requests[i];
    assert.equal(r.url.pathname, "/client/upload");
    assert.equal(r.url.searchParams.get("matter_id"), "matter-one");
    assert.equal(r.url.searchParams.get("context"), "context-token");
    assert.equal(r.url.searchParams.get("name"), file.name);
    assert.equal(r.url.searchParams.get("size"), String(file.size));
    assert.equal(r.options.body, file);
    assert.equal(r.options.method, "POST");
  }
  assert.deepEqual(p.list.children.map(li => li.className), ["failed", "failed", "ok"]);
  assert.match(p.list.children[1].textContent, /^Bad.pdf: That file has to be/);
  assert.equal(p.list.children[2].textContent, "Good.pdf: Uploaded");
  assert.equal(p.timers.length, 1);

  const offline = page([good], [new Error("offline")]);
  offline.submit();
  await new Promise(resolve => setImmediate(resolve));
  assert.match(offline.list.children[0].textContent, /Check your connection/);
  assert.equal(offline.timers.length, 0);
  console.log("upload feedback, recovery, mixed results and network failure passed");
}
run().catch(err => { console.error(err); process.exitCode = 1; });
