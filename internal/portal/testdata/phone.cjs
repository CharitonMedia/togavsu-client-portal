// Browser checks against real handler responses exported by TestClientPhonePages.
// No npm packages are needed. Chrome speaks DevTools over its private stdio pipe.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const { spawn } = require("node:child_process");
const fixtures = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
let uploads = 0;
const server = http.createServer((req, res) => {
  const u = new URL(req.url, "http://127.0.0.1");
  if (u.pathname === "/frame") {
    res.setHeader("Content-Type", "text/html");
    res.end(`<meta name="viewport" content="width=device-width, initial-scale=1"><link rel="stylesheet" href="/frame.css"><iframe sandbox="allow-scripts allow-forms" src="/page/${u.searchParams.get("page")}"></iframe>`);
  } else if (u.pathname === "/frame.css") {
    res.setHeader("Content-Type", "text/css");
    res.end("body { margin: 0; } iframe { width: 100%; height: 100vh; border: 0; display: block; }");
  } else if (u.pathname.startsWith("/page/")) {
    res.setHeader("Content-Type", "text/html");
    res.setHeader("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; form-action 'self'; base-uri 'none'");
    res.end(fixtures[u.pathname.slice(6)]);
  } else if (u.pathname.includes("/static/")) {
    const name = u.pathname.split("/").pop();
    res.setHeader("Content-Type", name.endsWith(".css") ? "text/css" : "text/javascript");
    res.end(fixtures[name]);
  } else {
    if (u.pathname.endsWith("/upload")) uploads++;
    res.writeHead(404); res.end();
  }
});
let chrome;
async function run() {
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  const base = `http://127.0.0.1:${server.address().port}`;
  chrome = spawn(process.argv[3], ["--no-sandbox", "--headless", "--disable-gpu", "--remote-debugging-pipe", "--disable-site-isolation-trials", "--no-first-run", "--disable-background-networking"], { stdio: ["ignore", "ignore", "pipe", "pipe", "pipe"] });
  chrome.stderr.pipe(process.stderr);
  let seq = 0, buffer = "";
  const pending = new Map(), listeners = new Map();
  const fail = err => {
    for (const p of pending.values()) p.reject(err);
    for (const p of listeners.values()) p.reject(err);
    pending.clear(); listeners.clear();
  };
  chrome.on("error", fail);
  chrome.on("exit", code => fail(new Error(`browser exited ${code}`)));
  chrome.stdio[4].on("data", data => {
    buffer += data.toString();
    let end;
    while ((end = buffer.indexOf("\0")) !== -1) {
      const msg = JSON.parse(buffer.slice(0, end)); buffer = buffer.slice(end + 1);
      if (msg.id) {
        const p = pending.get(msg.id); pending.delete(msg.id);
        if (msg.error) p.reject(new Error(JSON.stringify(msg.error))); else p.resolve(msg.result);
      } else {
        if (msg.method.endsWith("targetCrashed")) { fail(new Error("browser target crashed")); continue; }
        const key = (msg.sessionId || "") + msg.method;
        const fn = listeners.get(key);
        if (fn) { listeners.delete(key); fn.resolve(msg.params); }
      }
    }
  });
  function send(method, params = {}, sessionId) {
    return new Promise((resolve, reject) => {
      const id = ++seq; pending.set(id, { resolve, reject });
      chrome.stdio[3].write(JSON.stringify({ id, method, params, sessionId }) + "\0");
    });
  }
  const { targetId } = await send("Target.createTarget", { url: "about:blank" });
  console.log("Browser ready");
  const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
  const call = (method, params) => send(method, params, sessionId);
  await call("Page.enable");
  await call("Inspector.enable");
  // Keep the sandboxed frame in this target so the DOM can be measured directly.
  // Same-origin access remains disabled by the iframe's sandbox attribute.
  const errors = [];
  for (const width of [360, 960]) {
    await call("Emulation.setDeviceMetricsOverride", { width, height: 800, deviceScaleFactor: 1, mobile: true });
    for (const name of Object.keys(fixtures).filter(k => !k.includes("."))) {
      console.log("Checking", width, name);
      const loaded = new Promise((resolve, reject) => listeners.set(sessionId + "Page.loadEventFired", { resolve, reject }));
      await call("Page.navigate", { url: base + "/frame?page=" + name });
      await loaded;
      const { frameTree } = await call("Page.getFrameTree");
      const frame = frameTree.childFrames[0].frame;
      const { executionContextId } = await call("Page.createIsolatedWorld", { frameId: frame.id, worldName: "phone-check" });
      async function evaluate(expression) {
        const r = await call("Runtime.evaluate", { expression, contextId: executionContextId, returnByValue: true, awaitPromise: true });
        if (r.exceptionDetails) throw new Error(JSON.stringify(r.exceptionDetails));
        return r.result.value;
      }
      const result = await evaluate(`({width:innerWidth, scroll:document.documentElement.scrollWidth, body:document.body.scrollWidth, offenders:[...document.querySelectorAll('body *')].filter(e => e.getBoundingClientRect().right > innerWidth + 1 && !e.closest('.tabs')).slice(0,8).map(e=>e.tagName+'.'+e.className)})`);
      console.log(width, name, JSON.stringify(result));
      if (result.width !== width || result.scroll > width || result.body > width) errors.push(`${width} ${name}: ${JSON.stringify(result)}`);
      if (width === 360 && name === "ordinary-documents") {
        for (const how of ["click", "Enter"]) {
          const point = await evaluate(`(() => { const r=document.querySelector('#upload-form button').getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+r.height/2}; })()`);
          if (how === "click") {
            await call("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
            await call("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
          } else {
            await call("Input.dispatchKeyEvent", { type: "keyDown", key: "Tab", code: "Tab", windowsVirtualKeyCode: 9 });
            await call("Input.dispatchKeyEvent", { type: "keyUp", key: "Tab", code: "Tab", windowsVirtualKeyCode: 9 });
            await call("Input.dispatchKeyEvent", { type: "keyDown", key: "Enter", code: "Enter", windowsVirtualKeyCode: 13, text: "\r", unmodifiedText: "\r" });
            await call("Input.dispatchKeyEvent", { type: "keyUp", key: "Enter", code: "Enter", windowsVirtualKeyCode: 13 });
          }
          const feedback = await evaluate(`({text:document.querySelector('#upload-results').lastElementChild?.textContent, focused:document.activeElement===document.querySelector('input[type=file]'), count:document.querySelector('#upload-results').children.length, active:document.activeElement.outerHTML.slice(0,200)})`);
          console.log(how, feedback);
          assert.equal(feedback.text, "Choose at least one file to upload.", how);
          assert.equal(feedback.focused, true, how);
          assert.equal(feedback.count, how === "click" ? 1 : 2, how);
        }
        assert.equal(uploads, 0, "empty selection made an upload request");
      }
    }
  }
  assert.deepEqual(errors, [], "portal overflowed its frame");
}
run().catch(err => { console.error(err); process.exitCode = 1; }).finally(() => { chrome?.kill(); server.close(); });
