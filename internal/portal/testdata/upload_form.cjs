// Run with Node's standard library; the Go test supplies the served portal script.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const script = fs.readFileSync(0, "utf8");

function element(attrs = {}) {
  return {
    attrs, children: [],
    getAttribute(n) { return n in this.attrs ? this.attrs[n] : null; },
    setAttribute(n, v) { this.attrs[n] = v; },
    hasAttribute(n) { return n in this.attrs; },
    removeAttribute(n) { delete this.attrs[n]; },
    addEventListener() {},
    appendChild(c) { this.children.push(c); c.remove = () => { this.children = this.children.filter(x => x !== c); }; },
    get firstElementChild() { return this.children[0]; },
    set textContent(v) { this.text = v; this.children = []; },
    get textContent() { return this.text; }
  };
}

// page is a document with one form: the upload form, or a message with files picked.
function page(answers, message) {
  const on = {}, requests = [], timers = [];
  const list = element();
  const input = Object.assign(element({ ...(message ? { "data-attach": "" } : {}), "data-upload": "/client/upload", "data-matter": "matter-one" }),
    { type: "file", files: [], focus() { this.focused = true; } });
  const box = { querySelector: q => q === ".chosen" ? list : input };
  input.closest = () => box;
  const form = Object.assign(element({ "data-upload": "/client/upload", "data-matter": "matter-one" }), {
    id: message ? "" : "upload-form", sent: 0,
    requestSubmit() { this.sent++; },
    querySelector: q => q === ".attach" ? (message ? box : null) : input
  });
  input.form = form;
  const document = {
    body: element({ "data-context": "context-token" }), documentElement: {},
    addEventListener: (name, fn) => { (on[name] = on[name] || []).push(fn); },
    getElementById: id => ({ "upload-form": form, "upload-results": list })[id],
    createElement: () => element()
  };
  class XMLHttpRequest {
    constructor() { this.upload = {}; this.headers = {}; }
    open(method, url) { this.method = method; this.url = new URL(url, "https://portal.example.test"); }
    setRequestHeader(n, v) { this.headers[n] = v; }
    send(file) {
      this.file = file;
      requests.push(this);
      const a = answers.shift();
      setImmediate(() => {
        if (!a) { this.onerror(); return; }
        this.upload.onprogress({ lengthComputable: true, loaded: 1, total: 2 });
        this.status = a.status; this.responseText = JSON.stringify(a.body); this.onload();
      });
    }
  }
  const window = {};
  window.parent = window;
  vm.runInNewContext(script, { document, window, URL, XMLHttpRequest,
    location: { href: "https://portal.example.test/client/documents" }, setTimeout: fn => timers.push(fn) });
  const fire = (name, target) => {
    const e = { target, prevented: false, stopped: false, preventDefault() { this.prevented = true; }, stopImmediatePropagation() { this.stopped = true; } };
    on[name].forEach(fn => fn(e));
    return e;
  };
  return { input, list, form, requests, timers, fire };
}
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(r => setImmediate(r)); };
const good = { name: "Good.pdf", size: 12 }, bad = { name: "Bad.pdf", size: 3 };
const refusal = { status: 400, body: { message: "That file has to be a PDF, Word, Excel, text, or image file." } };

async function run() {
  // Native required validation (click/Enter) and a direct submit use the same feedback.
  for (const event of ["invalid", "submit"]) {
    const p = page([]);
    assert.ok(p.fire(event, event === "invalid" ? p.input : p.form).prevented, event + " wasn't prevented");
    assert.equal(p.list.children.length, 1);
    assert.equal(p.list.children[0].textContent, "Choose at least one file to upload.");
    assert.equal(p.list.children[0].className, "failed");
    assert.equal(p.requests.length, 0);
  }

  // Choosing files uploads them, each on its own; one that fails stays on screen.
  const p = page([refusal, { status: 201, body: { id: "f1", name: good.name } }]);
  p.input.files = [bad, good];
  p.fire("change", p.input);
  await settle();
  assert.equal(p.requests.length, 2);
  for (const [i, file] of [bad, good].entries()) {
    const r = p.requests[i];
    assert.equal(r.method, "POST");
    assert.equal(r.url.pathname, "/client/upload");
    assert.equal(r.url.searchParams.get("matter_id"), "matter-one");
    assert.equal(r.url.searchParams.get("context"), "context-token");
    assert.equal(r.url.searchParams.get("name"), file.name);
    assert.equal(r.url.searchParams.get("size"), String(file.size));
    assert.equal(r.file, file);
  }
  assert.match(p.list.children[0].textContent, /^Bad.pdf: That file has to be/);
  assert.equal(p.list.children[1].textContent, "Good.pdf: Uploaded");
  assert.equal(p.list.children[2].textContent, "Show the files that did upload");
  assert.equal(p.timers.length, 0);

  // A clean batch reloads the page; a dropped connection says so.
  const clean = page([{ status: 201, body: { id: "f1" } }]);
  clean.input.files = [good];
  clean.fire("change", clean.input);
  await settle();
  assert.equal(clean.timers.length, 1);
  const offline = page([null]);
  offline.input.files = [good];
  offline.fire("change", offline.input);
  await settle();
  assert.match(offline.list.children[0].textContent, /Check your connection/);
  assert.equal(offline.timers.length, 0);

  // A message with files picked uploads them first, then goes with their ids.
  const m = page([{ status: 201, body: { id: "f1" } }, { status: 201, body: { id: "f2" } }], true);
  m.input.files = [good, bad];
  m.fire("change", m.input);
  assert.equal(m.requests.length, 0);
  const held = m.fire("submit", m.form);
  assert.ok(held.prevented && held.stopped, "the message went before its files");
  await settle();
  assert.deepEqual(m.form.children.map(c => [c.name, c.value]), [["file_ids", "f1"], ["file_ids", "f2"]]);
  assert.equal(m.form.sent, 1);
  assert.ok(!m.fire("submit", m.form).prevented, "the message with its files didn't go");

  // A file that fails holds the message back.
  const stuck = page([refusal], true);
  stuck.input.files = [bad];
  stuck.fire("change", stuck.input);
  stuck.fire("submit", stuck.form);
  await settle();
  assert.equal(stuck.form.sent, 0);
  assert.match(stuck.list.children.at(-1).textContent, /^Bad.pdf: That file has to be/);
  console.log("upload feedback, recovery, mixed results, network failure and message files passed");
}
run().catch(err => { console.error(err); process.exitCode = 1; });
