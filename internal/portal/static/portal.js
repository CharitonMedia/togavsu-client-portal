// Client Portal page script. The frame is sandboxed with no same-origin access, so the
// page keeps no cookie or storage: the context token rides on every request. When the
// module answers 401 (the token expired), the page asks its parent frame for a fresh
// token (togavsu:context.refresh, CORE-09) and retries once.
(function () {
  "use strict";
  var retriedParam = "_retried";

  function askParent(cb) {
    if (window.parent === window) { cb(null); return; }
    var id = "r" + Math.random().toString(36).slice(2);
    function on(e) {
      if (e.source !== window.parent) return;
      var d = e.data || {};
      if (d.request_id !== id) return;
      window.removeEventListener("message", on);
      cb(d.type === "togavsu:context.token" ? d.token : null);
    }
    window.addEventListener("message", on);
    window.parent.postMessage({ type: "togavsu:context.refresh", request_id: id }, "*");
  }

  function setToken(t) {
    var b = document.body;
    if (!b || !t) return;
    b.setAttribute("data-context", t);
    b.setAttribute("hx-vals", JSON.stringify({ context: t }));
    // Forms that carry the token in a field (the layout forms and the inbox filters)
    // send the fresh one too.
    var fields = document.querySelectorAll("input[type=hidden][name=context]");
    for (var j = 0; j < fields.length; j++) fields[j].value = t;
    var links = document.querySelectorAll("a[href*='context='], form[action*='context=']");
    for (var i = 0; i < links.length; i++) {
      var attr = links[i].tagName === "A" ? "href" : "action";
      var u = new URL(links[i].getAttribute(attr), location.href);
      u.searchParams.set("context", t);
      links[i].setAttribute(attr, u.pathname + u.search);
    }
  }

  function token() { return document.body ? document.body.getAttribute("data-context") : ""; }

  // An expired page: get a fresh token and reload once; a second failure asks the
  // client to sign in again.
  function expiredPage() {
    if (document.body.getAttribute("data-signin")) { showSignIn(); return; }
    // A layout form that expired: send the same form again once, with a fresh token.
    var form = document.getElementById("expired-resubmit");
    if (form) {
      askParent(function (t) {
        if (!t) { showSignIn(); return; }
        var input = document.createElement("input");
        input.type = "hidden";
        input.name = "context";
        input.value = t;
        form.appendChild(input);
        form.submit();
      });
      return;
    }
    var u = new URL(location.href);
    if (u.searchParams.get(retriedParam)) { showSignIn(); return; }
    askParent(function (t) {
      if (!t) { showSignIn(); return; }
      u.searchParams.set("context", t);
      u.searchParams.set(retriedParam, "1");
      location.replace(u.pathname + u.search);
    });
  }

  function showSignIn() {
    var a = document.getElementById("expired-note"), b = document.getElementById("expired-signin");
    if (a) a.hidden = true;
    if (b) b.hidden = false;
  }

  // sendFile uploads one file as its own request, so one bad file in a batch fails alone.
  // moved(percent) follows it; done(ok, answer) ends it. An expired token is refreshed once.
  function sendFile(f, where, matter, moved, done, retried) {
    var u = new URL(where, location.href);
    u.searchParams.set("context", token());
    u.searchParams.set("matter_id", matter);
    u.searchParams.set("name", f.name);
    u.searchParams.set("size", String(f.size));
    var x = new XMLHttpRequest();
    x.open("POST", u.pathname + u.search);
    x.setRequestHeader("Content-Type", "application/octet-stream");
    x.upload.onprogress = function (e) { if (e.lengthComputable) moved(Math.round(100 * e.loaded / e.total)); };
    x.onerror = function () { done(false, { message: "Not uploaded. Check your connection and try again." }); };
    x.onload = function () {
      if (x.status === 401 && !retried) {
        askParent(function (t) {
          if (!t) { done(false, { message: "Sign in again to upload." }); return; }
          setToken(t);
          sendFile(f, where, matter, moved, done, true);
        });
        return;
      }
      var body = {};
      try { body = JSON.parse(x.responseText); } catch (e) { /* not ours: say it failed */ }
      done(x.status >= 200 && x.status < 300, body);
    };
    x.send(f);
  }

  function line(list, text, cls) {
    var li = document.createElement("li");
    li.className = cls;
    li.textContent = text;
    list.appendChild(li);
    return li;
  }

  // The Documents page: every result, failures included, stays listed. The page reloads
  // only when every file landed.
  function uploadAll(form, files) {
    var list = document.getElementById("upload-results");
    if (!files.length) { line(list, "Choose at least one file to upload.", "failed"); return; }
    if (form.getAttribute("data-busy")) return;
    form.setAttribute("data-busy", "1");
    list.textContent = "";
    var failed = 0;
    function next(i) {
      if (i >= files.length) {
        form.removeAttribute("data-busy");
        if (!failed) setTimeout(function () { location.reload(); }, 800);
        else if (failed < files.length) {
          var again = document.createElement("button");
          again.type = "button";
          again.textContent = "Show the files that did upload";
          again.addEventListener("click", function () { location.reload(); });
          list.appendChild(again);
        }
        return;
      }
      var f = files[i], li = line(list, f.name + ": Uploading...", "");
      sendFile(f, form.getAttribute("data-upload"), form.getAttribute("data-matter"),
        function (p) { li.textContent = f.name + ": Uploading " + p + "%"; },
        function (ok, body) {
          if (!ok) failed++;
          li.className = ok ? "ok" : "failed";
          li.textContent = f.name + ": " + (ok ? "Uploaded" : body.message || "Not uploaded");
          next(i + 1);
        });
    }
    next(0);
  }

  function filesOf(input) { return Array.prototype.slice.call(input.files || []); }

  // Files picked for a message wait beside it and upload when it is sent.
  function picked(input) {
    var box = input.closest(".attach"), list = box.querySelector(".chosen");
    box.files = (box.files || []).concat(filesOf(input));
    input.value = "";
    drawPicked(box, list);
  }

  function drawPicked(box, list) {
    list.textContent = "";
    box.files.forEach(function (f, i) {
      var li = line(list, f.name + " ", "");
      var b = document.createElement("button");
      b.type = "button";
      b.textContent = "Remove";
      b.setAttribute("aria-label", "Remove " + f.name);
      b.addEventListener("click", function () { box.files.splice(i, 1); drawPicked(box, list); });
      li.appendChild(b);
    });
  }

  // Before a message with picked files goes, each file uploads and its id joins the form.
  // A file that fails stops the message, which stays on screen.
  function sendWithFiles(form, box) {
    var list = box.querySelector(".chosen"), input = box.querySelector("[data-attach]");
    if (form.getAttribute("data-busy")) return;
    form.setAttribute("data-busy", "1");
    function next() {
      var f = box.files[0];
      if (!f) { form.removeAttribute("data-busy"); list.textContent = ""; form.requestSubmit(); return; }
      var li = list.firstElementChild || line(list, "", "");
      sendFile(f, input.getAttribute("data-upload"), input.getAttribute("data-matter"),
        function (p) { li.textContent = f.name + ": Uploading " + p + "%"; },
        function (ok, body) {
          if (!ok) {
            form.removeAttribute("data-busy");
            drawPicked(box, list);
            line(list, f.name + ": " + (body.message || "Not uploaded"), "failed");
            return;
          }
          var id = document.createElement("input");
          id.type = "hidden"; id.name = "file_ids"; id.value = body.id;
          form.appendChild(id);
          box.files.shift();
          li.remove();
          next();
        });
    }
    next();
  }

  // These listen on the document, so they hold after HTMX swaps the page.
  document.addEventListener("submit", function (e) {
    var form = e.target;
    if (form.id === "upload-form") {
      e.preventDefault();
      uploadAll(form, filesOf(form.querySelector("input[type=file]")));
      return;
    }
    var box = form.querySelector(".attach");
    if (box && box.files && box.files.length) {
      e.preventDefault();
      e.stopImmediatePropagation();
      sendWithFiles(form, box);
    }
  }, true);

  // Required validation runs before submit for both a click and Enter.
  document.addEventListener("invalid", function (e) {
    var form = e.target.form;
    if (!form || form.id !== "upload-form") return;
    e.preventDefault();
    uploadAll(form, []);
    e.target.focus();
  }, true);

  document.addEventListener("change", function (e) {
    var t = e.target;
    if (t.hasAttribute("data-go") && t.value) { t.form.submit(); return; }
    if (t.hasAttribute("data-attach")) { picked(t); return; }
    if (t.type === "file" && t.form && t.form.id === "upload-form") uploadAll(t.form, filesOf(t));
  });

  ["dragover", "dragleave", "drop"].forEach(function (kind) {
    document.addEventListener(kind, function (e) {
      var over = e.target.closest ? e.target.closest("#upload-form .drop, .composer, .compose-new") : null;
      if (!over || !e.dataTransfer) return;
      e.preventDefault();
      over.classList.toggle("over", kind === "dragover");
      if (kind !== "drop" || !e.dataTransfer.files.length) return;
      var files = Array.prototype.slice.call(e.dataTransfer.files), box = over.querySelector(".attach");
      if (box) { box.files = (box.files || []).concat(files); drawPicked(box, box.querySelector(".chosen")); return; }
      uploadAll(document.getElementById("upload-form"), files);
    });
  });

  document.documentElement.className = "js";
  document.addEventListener("DOMContentLoaded", function () {
    if (document.body.getAttribute("data-expired")) expiredPage();
  });

  if (window.htmx) {
    // Swap error pages too (the refusal stays on screen), except 401, which retries.
    htmx.config.responseHandling = [{ code: "204", swap: false }, { code: "401", swap: false, error: true }, { code: "...", swap: true }];
    document.addEventListener("htmx:responseError", function (e) {
      var d = e.detail;
      if (!d.xhr || d.xhr.status !== 401 || d.elt.getAttribute("data-retried")) return;
      askParent(function (t) {
        if (!t) return;
        setToken(t);
        d.elt.setAttribute("data-retried", "1");
        var params = {};
        var p = d.requestConfig.parameters || {};
        if (p instanceof FormData) { p.forEach(function (v, k) { params[k] = v; }); } else { params = p; }
        params.context = t;
        var u = new URL(d.requestConfig.path, location.href);
        u.searchParams.set("context", t);
        htmx.ajax(d.requestConfig.verb.toUpperCase(), u.pathname + u.search, { source: d.elt, values: params, target: d.target });
      });
    });
  }
})();
