/* PM-JAY Claim & TMS Document Packager — the local interface.
 *
 * Every rule lives in the Go package behind /api: the clocks, the checklist,
 * the pricing and the history. This file draws the answers and works nothing
 * out for itself. Everything is built with createElement and textContent, so
 * a patient's name or a query's text goes into the page as text, never as
 * markup. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var n = document.createElement(tag);
    if (className) n.className = className;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function add(parent) { for (var i = 1; i < arguments.length; i++) if (arguments[i]) parent.appendChild(arguments[i]); return parent; }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function option(value, label) { var o = el("option", null, label); o.value = value; return o; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) { opts.headers["Content-Type"] = "application/json"; opts.body = JSON.stringify(body); }
    return fetch(path, opts).then(function (r) {
      return r.json().catch(function () { throw new Error("the tool returned " + r.status); }).then(function (p) {
        if (!r.ok) throw new Error((p && p.error) || ("the tool returned " + r.status));
        return p;
      });
    });
  }

  var IST = { timeZone: "Asia/Kolkata" };
  function when(iso) {
    if (!iso || iso.indexOf("0001-") === 0) return "";
    var d = new Date(iso);
    return d.toLocaleString("en-IN", { timeZone: IST.timeZone, day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", hour12: false }) + " IST";
  }
  // Indian grouping, from integer paise. No floats touch the amount.
  function rupees(paise) {
    if (paise === null || paise === undefined) return "—";
    var neg = paise < 0; if (neg) paise = -paise;
    var whole = String(Math.floor(paise / 100)), p = String(paise % 100);
    if (p.length < 2) p = "0" + p;
    if (whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3), groups = [];
      while (head.length > 2) { groups.unshift(head.slice(-2)); head = head.slice(0, -2); }
      groups.unshift(head);
      whole = groups.join(",") + "," + tail;
    }
    return (neg ? "-" : "") + "₹" + whole + "." + p;
  }
  function pct(bp) { var s = String(Math.floor(bp / 100)), r = bp % 100; if (r) s += "." + (r < 10 ? "0" + r : String(r)).replace(/0$/, ""); return s + "%"; }

  var STATUS = {
    breached: ["bad", "past the limit"], open: ["warn", "open, no limit set"], not_set: ["warn", "figure not set"],
    running: ["plain", "running"], paused: ["plain", "paused"], late: ["warn", "done late"], met: ["ok", "done in time"]
  };
  function statusChip(s) { var m = STATUS[s] || ["plain", s]; return el("span", "chip " + m[0], m[1]); }
  var VERDICT = {
    problem: ["bad", "Problem"], no_packages: ["warn", "No package chosen"], missing: ["warn", "Not ready"],
    check: ["warn", "Ready, but check"], ready: ["ok", "Every item marked"]
  };
  function verdictChip(v, prefix) { var m = VERDICT[v] || ["plain", v]; return el("span", "chip " + m[0], prefix + m[1]); }
  var WAITING = { hospital: "Hospital's move", payer: "With the payer", "": "Nothing expected" };

  /* ---------- state ---------- */

  var state = null;
  var current = null; // the open case view
  var chosen = [];    // codes in the package chooser

  function loadState() {
    return api("GET", "api/state").then(function (s) { state = s; drawState(); });
  }

  function drawState() {
    byId("data-file").textContent = state.dataFile;
    var bar = byId("draftbar");
    bar.hidden = state.unconfirmed === 0;
    byId("draft-text").textContent = state.unconfirmed + " of " + state.params.length +
      " figures are not yet confirmed against your SHA's current rules. Clocks that use them say \"unconfirmed\" and amounts are stamped DRAFT.";
    var pick = byId("case-pick"), keep = pick.value;
    clear(pick);
    pick.appendChild(option("", "— choose a case —"));
    state.cases.forEach(function (c) { pick.appendChild(option(c.id, c.id + " · " + (c.ref || "unreadable") + " · " + (c.name || ""))); });
    pick.value = keep;
    drawSettings();
    drawListMeta(state.list);
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    if (name === "board") drawBoard();
    if (name === "packages") search();
    if (name === "case" && current) openCase(current.id);
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });
  byId("draft-go").addEventListener("click", function () { show("settings"); });

  /* ---------- board ---------- */

  function count(n, label, cls) {
    var c = el("div", "c" + (cls ? " " + cls : ""));
    return add(c, el("div", "n", n), el("div", "l", label));
  }

  function drawBoard() {
    api("GET", "api/board").then(function (b) {
      var counts = byId("counts"); clear(counts);
      add(counts, count(b.counts.open, "open cases"), count(b.counts.breached, "past a limit", b.counts.breached ? "bad" : ""),
        count(b.counts.openQueries, "queries to answer", b.counts.openQueries ? "warn" : ""), count(b.counts.toUpload, "claims to upload", b.counts.toUpload ? "warn" : ""),
        count(b.counts.withPayer, "with the payer"), count(b.counts.awaitingMoney, "approved, unpaid"));
      if (b.counts.unreadable) counts.appendChild(count(b.counts.unreadable, "unreadable", "bad"));
      var box = byId("board"); clear(box);
      byId("board-empty").hidden = b.rows.length > 0;
      if (!b.rows.length) return;
      var list = el("ul", "rows");
      b.rows.forEach(function (r) { list.appendChild(boardRow(r)); });
      box.appendChild(list);
      box.appendChild(el("p", "rule", "As of " + when(b.asOf) + "."));
    }).catch(fail);
  }

  function boardRow(r) {
    var li = el("li", "sev" + r.severity);
    var head = el("div", "rowhead");
    add(head, el("span", "id", r.id), el("span", "who", r.error ? "This case cannot be read" : r.ref + " · " + r.name), el("span", "sp"));
    var open = el("button", "btn ghost small", "Open");
    open.type = "button";
    open.setAttribute("aria-label", "Open case " + r.id);
    open.addEventListener("click", function () { byId("case-pick").value = r.id; show("case"); openCase(r.id); });
    head.appendChild(open);
    li.appendChild(head);
    if (r.error) { li.appendChild(el("p", "detail", r.error + " — restore the data file from a backup; the tool will not guess.")); return li; }
    var meta = el("div", "meta");
    add(meta, el("span", null, r.stageLabel), el("span", null, WAITING[r.waitingOn] || ""));
    meta.appendChild(verdictChip(r.preauth, "Pre-auth: "));
    if (["discharged", "claim_pending", "claim_query", "claim_approved", "paid", "claim_rejected"].indexOf(r.stage) >= 0) meta.appendChild(verdictChip(r.claim, "Claim: "));
    li.appendChild(meta);
    if (r.worst) {
      var w = el("div", "meta");
      add(w, statusChip(r.worst.status), el("b", null, r.worst.label), r.worst.elapsed ? el("span", null, r.worst.elapsed) : null);
      if (r.worst.unconfirmed) w.appendChild(el("span", "chip warn", "unconfirmed figure"));
      li.appendChild(w);
    }
    var m = el("div", "meta");
    var exp = el("span", null, "Expected ");
    exp.appendChild(el("b", "money", r.expectedPaise != null ? rupees(r.expectedPaise) : "cannot state"));
    if (r.draft) exp.appendChild(el("span", "chip bad plain", "DRAFT"));
    m.appendChild(exp);
    if (r.approvedPaise != null) m.appendChild(el("span", "money", "Approved " + rupees(r.approvedPaise)));
    if (r.paidPaise != null) m.appendChild(el("span", "money", "Paid " + rupees(r.paidPaise)));
    li.appendChild(m);
    return li;
  }

  /* ---------- package list ---------- */

  function drawListMeta(l) {
    var box = byId("list-meta"); clear(box);
    var v = el("div", "verdict " + (l ? "ready" : "missing"));
    if (l) {
      v.appendChild(el("p", "v", l.name + " — takes effect from " + l.version));
      v.appendChild(el("p", null, l.count + " packages, loaded " + when(l.loadedAt) + ". Each case keeps the rate it was priced at; loading a newer list never re-prices a case on its own."));
    } else {
      v.appendChild(el("p", "v", "No package list is loaded"));
      v.appendChild(el("p", null, "Cases cannot be priced or given a package checklist until you load your State's list below."));
    }
    box.appendChild(v);
    var cols = byId("columns");
    if (!cols.firstChild) state.columns.forEach(function (c) {
      var li = el("li", null);
      add(li, el("span", "code", c.name), document.createTextNode((c.required ? " (required) — " : " (optional) — ") + c.meaning));
      cols.appendChild(li);
    });
  }

  var pendingList = null;
  byId("list-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var file = byId("lf-file").files[0];
    byId("lf-load").disabled = true; pendingList = null;
    var out = byId("lf-result"); clear(out);
    if (!file) { fail(new Error("choose the CSV file first")); return; }
    file.text().then(function (text) {
      var req = { name: byId("lf-name").value, version: byId("lf-version").value, csv: text, dry: true };
      return api("POST", "api/packages", req).then(function (r) {
        pendingList = req;
        flash("");
        var v = el("div", "verdict " + (r.impacts.length ? "missing" : "ready"));
        v.appendChild(el("p", "v", "The file reads cleanly: " + r.count + " packages. Nothing is loaded yet."));
        if (r.impacts.length) {
          v.appendChild(el("p", null, "These open cases are priced from the list in use now and would differ from this one. They keep their present rate until you choose their packages again:"));
          var ul = el("ul");
          r.impacts.forEach(function (i) {
            ul.appendChild(el("li", null, i.caseId + " (" + i.ref + "): " + i.code + " — " + i.changed +
              (i.missing ? "" : ", " + rupees(i.oldPaise) + " now, " + rupees(i.newPaise) + " in the new list")));
          });
          v.appendChild(ul);
        } else {
          v.appendChild(el("p", null, "No open case is priced differently by it."));
        }
        out.appendChild(v);
        byId("lf-load").disabled = false;
      });
    }).catch(fail);
  });
  byId("lf-load").addEventListener("click", function () {
    if (!pendingList) return;
    var req = { name: pendingList.name, version: pendingList.version, csv: pendingList.csv, dry: false };
    api("POST", "api/packages", req).then(function (r) {
      pendingList = null; byId("lf-load").disabled = true; clear(byId("lf-result"));
      flash("Loaded " + r.count + " packages from " + r.name + " (" + r.version + ").", "ok");
      return loadState().then(search);
    }).catch(fail);
  });

  function packageLine(p) {
    var bits = [p.specialty, p.type || "type not given", rupees(p.ratePaise)];
    if (p.reservedPublic) bits.push("reserved for public hospitals");
    if (p.implant) bits.push("implant");
    return bits.filter(Boolean).join(" · ");
  }

  var searchTimer = null;
  function search() {
    var q = byId("pk-q").value;
    api("GET", "api/packages?q=" + encodeURIComponent(q)).then(function (r) {
      var box = byId("pk-results"); clear(box);
      if (!r.list) { box.appendChild(el("p", "empty", "No list loaded.")); return; }
      if (!r.total) { box.appendChild(el("p", "empty", "Nothing in " + r.list.name + " (" + r.list.version + ") matches \"" + q + "\". Codes are matched without case, spaces or punctuation.")); return; }
      var ul = el("ul", "hits");
      r.packages.forEach(function (p) {
        var li = el("li");
        var nm = el("span", "nm");
        add(nm, el("span", "code", p.code), document.createTextNode(" " + p.name), el("span", "rule", packageLine(p)));
        li.appendChild(nm);
        ul.appendChild(li);
      });
      box.appendChild(ul);
      box.appendChild(el("p", "rule", "Showing " + r.packages.length + " of " + r.total + " matches from " + r.list.name + " (" + r.list.version + ")."));
    }).catch(fail);
  }
  byId("pk-q").addEventListener("input", function () { clearTimeout(searchTimer); searchTimer = setTimeout(search, 200); });

  /* ---------- settings ---------- */

  function drawSettings() {
    byId("h-name").value = state.hospital.name || "";
    byId("h-type").value = state.hospital.type || "";
    byId("dl-pre").value = state.docLists.preauth.join("\n");
    byId("dl-claim").value = state.docLists.claim.join("\n");
    var box = byId("params"); clear(box);
    var ul = el("ul", "params");
    state.params.forEach(function (p) { ul.appendChild(paramRow(p)); });
    box.appendChild(ul);
  }

  var UNIT = { "working hours": "working hours", hours: "hours", days: "days", "basis points": "%", "minutes after midnight": "HH:MM (IST)" };

  function paramRow(p) {
    var li = el("li", p.confirmed ? "" : "unconf");
    var head = el("div", "rowhead");
    add(head, el("h4", null, p.label), el("span", "sp"));
    head.appendChild(p.confirmed ? el("span", "chip ok", "confirmed " + when(p.confirmedAt).replace(/,.*$/, "")) :
      el("span", "chip warn", p.set ? "not confirmed" : "no figure set"));
    li.appendChild(head);
    li.appendChild(el("p", "detail", p.set ? "Applied now: " + p.display + " " + (UNIT[p.unit] || p.unit) + (p.custom ? " (your own figure)" : " (the starting value)") : "Applied now: nothing. Anything that needs this figure says it cannot be judged."));
    li.appendChild(el("p", "rule", p.basis));
    if (p.source) {
      var src = el("p", "rule");
      var a = el("a", null, "source: CAG Report No. 11 of 2023, Chapter V");
      a.href = p.source; a.rel = "noreferrer"; a.target = "_blank";
      src.appendChild(a);
      li.appendChild(src);
    }
    var form = el("div", "pform");
    var id = "pv-" + p.key;
    var lab = el("label", "unit", "New value"); lab.htmlFor = id;
    var input = el("input"); input.type = "text"; input.id = id; input.value = p.set ? p.display : ""; input.inputMode = "decimal";
    add(form, lab, input, el("span", "unit", UNIT[p.unit] || p.unit));
    function action(label, act, cls) {
      var b = el("button", "btn small " + (cls || "ghost"), label); b.type = "button";
      b.addEventListener("click", function () {
        var body = { key: p.key, action: act, value: input.value, seen: p.display || "" };
        api("PUT", "api/param", body).then(function (s) { state = s; drawState(); flash(p.label + ": " + label.toLowerCase() + " done.", "ok"); }).catch(fail);
      });
      return b;
    }
    form.appendChild(action("Save", "set"));
    if (p.set && !p.confirmed) form.appendChild(action("Confirm " + p.display + " " + (UNIT[p.unit] || ""), "confirm", "primary"));
    if (p.custom || !p.set) form.appendChild(action("Back to starting value", "reset"));
    if (p.set) form.appendChild(action("No figure", "clear"));
    li.appendChild(form);
    return li;
  }

  byId("hospital-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "api/settings", { hospital: { name: byId("h-name").value, type: byId("h-type").value } })
      .then(function (s) { state = s; drawState(); flash("Hospital saved.", "ok"); }).catch(fail);
  });
  byId("lists-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var lines = function (id) { return byId(id).value.split("\n"); };
    api("PUT", "api/settings", { docLists: { preauth: lines("dl-pre"), claim: lines("dl-claim") } })
      .then(function (s) { state = s; drawState(); flash("Document lists saved. Every open case's checklist now uses them.", "ok"); }).catch(fail);
  });

  /* ---------- case workspace ---------- */

  byId("new-case-toggle").addEventListener("click", function () {
    var f = byId("new-case"); f.hidden = !f.hidden;
    this.setAttribute("aria-expanded", f.hidden ? "false" : "true");
    if (!f.hidden) byId("nc-ref").focus();
  });
  byId("new-case").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var p = { ref: byId("nc-ref").value, name: byId("nc-name").value, beneficiaryId: byId("nc-ben").value,
      admitted: byId("nc-adm").value, portability: byId("nc-port").checked };
    api("POST", "api/cases", p).then(function (v) {
      byId("new-case").reset(); byId("new-case").hidden = true;
      byId("new-case-toggle").setAttribute("aria-expanded", "false");
      return loadState().then(function () { byId("case-pick").value = v.id; took(v); flash("Case " + v.id + " opened.", "ok"); });
    }).catch(fail);
  });
  byId("case-pick").addEventListener("change", function () {
    if (this.value) openCase(this.value); else { current = null; drawCase(); }
  });

  function openCase(id) { return api("GET", "api/case?id=" + encodeURIComponent(id)).then(took).catch(fail); }
  function took(v) {
    current = v;
    chosen = v.state.packages.map(function (p) { return p.code; });
    drawCase();
  }
  function post(path, body, done) {
    return api("POST", path, body).then(function (v) { took(v); if (done) flash(done, "ok"); }).catch(fail);
  }

  function block(title) { var b = el("div", "block"); b.appendChild(el("h3", null, title)); return b; }

  function drawCase() {
    var body = byId("case-body"); clear(body);
    if (!current) { body.appendChild(el("p", "empty", "Choose a case above, or open a new one.")); return; }
    var v = current, st = v.state, pt = st.patient;

    var head = el("div", "casehead");
    head.appendChild(el("h3", null, v.id + " · " + pt.ref + " · " + pt.name));
    var meta = el("div", "meta");
    add(meta, el("b", null, v.stageLabel), el("span", null, WAITING[v.waitingOn]),
      pt.portability ? el("span", "chip warn", "portability") : null,
      pt.admitted ? el("span", null, "admitted " + pt.admitted) : null,
      pt.beneficiaryId ? el("span", null, "beneficiary ID " + pt.beneficiaryId) : el("span", null, "no beneficiary ID recorded"));
    head.appendChild(meta);
    if (st.closeReason) head.appendChild(el("p", "detail", "Closed: " + st.closeReason));
    head.appendChild(el("p", "rule", "Worked out " + when(v.asOf) + ". Opened " + when(st.openedAt) + "."));
    var pr = el("button", "btn ghost small noprint", "Print this case"); pr.type = "button";
    pr.addEventListener("click", function () { window.print(); });
    head.appendChild(pr);
    body.appendChild(head);
    if (v.pricing.draft) body.appendChild(el("p", "stamp", "DRAFT — figures not confirmed"));

    body.appendChild(drawFlags(v));
    body.appendChild(drawChooser(v));
    body.appendChild(drawPricing(v));
    body.appendChild(drawChecklist(v.preauth, "preauth", "Pre-auth documents"));
    body.appendChild(drawChecklist(v.claim, "claim", "Claim documents"));
    body.appendChild(drawEventForm(v));
    body.appendChild(drawHistory(v));
    body.appendChild(drawVoidForm(v));
    body.appendChild(el("p", "note", "This page is this tool's own working summary, not a TMS form. Ready here means every item on this tool's checklist is marked in hand; it does not mean TMS or the payer will accept the case."));
  }

  function drawFlags(v) {
    var b = block("Clocks");
    if (!v.flags.length) { b.appendChild(el("p", "empty", v.state.stage === "closed" ? "The case is closed: no clocks run." : "No clock has started: one starts when the pre-auth is submitted.")); return b; }
    var ul = el("ul", "rows");
    v.flags.forEach(function (f) {
      var li = el("li", "sev" + ({ breached: 3, open: 2, not_set: 2, running: 1 }[f.status] || 0));
      var h = el("div", "rowhead");
      add(h, el("span", "who", f.label), el("span", "id", f.party === "payer" ? "payer's move" : "hospital's move"), el("span", "sp"), statusChip(f.status));
      if (f.unconfirmed) h.appendChild(el("span", "chip warn", "unconfirmed figure"));
      li.appendChild(h);
      var m = el("div", "meta");
      if (f.elapsed) add(m, el("span", null, "so far: " + f.elapsed));
      if (f.limit) add(m, el("span", null, "limit: " + f.limit));
      li.appendChild(m);
      li.appendChild(el("p", "detail", f.detail));
      li.appendChild(el("p", "rule", "Rule: " + f.rule));
      ul.appendChild(li);
    });
    b.appendChild(ul);
    return b;
  }

  function drawChooser(v) {
    var b = block("Packages");
    var editable = ["new", "preauth_pending", "preauth_query", "preauth_approved", "discharged"].indexOf(v.state.stage) >= 0;
    v.drift.forEach(function (d) { b.appendChild(el("p", "note", d)); });
    if (v.state.packages.length) {
      var ul = el("ul", "chosen");
      v.state.packages.forEach(function (p) {
        var li = el("li");
        var nm = el("span", "nm");
        add(nm, el("span", "code", p.code), document.createTextNode(" " + p.name), el("span", "rule", packageLine(p) + " · from " + p.listName + " (" + p.listVersion + ")"));
        li.appendChild(nm);
        ul.appendChild(li);
      });
      b.appendChild(ul);
    } else {
      b.appendChild(el("p", "empty", "No package chosen yet."));
    }
    if (!editable) { b.appendChild(el("p", "rule", "The claim is in: the packages are what was claimed and are not changed here.")); return b; }
    if (!state.list) { b.appendChild(el("p", "note", "No package list is loaded. Load your State's list under Package list first.")); return b; }

    var box = el("div", "subcard noprint");
    box.appendChild(el("h3", null, "Choose packages from " + state.list.name + " (" + state.list.version + ")"));
    var pick = el("ul", "chosen");
    function drawPicked() {
      clear(pick);
      if (!chosen.length) pick.appendChild(el("li", "empty", "None picked."));
      chosen.forEach(function (code, i) {
        var li = el("li");
        add(li, el("span", "code", code));
        var rm = el("button", "btn ghost small", "Remove"); rm.type = "button";
        rm.setAttribute("aria-label", "Remove " + code);
        rm.addEventListener("click", function () { chosen.splice(i, 1); drawPicked(); });
        li.appendChild(rm);
        pick.appendChild(li);
      });
    }
    drawPicked();
    box.appendChild(pick);
    var f = el("div", "field");
    var lab = el("label", null, "Find a package"); lab.htmlFor = "ch-q";
    var q = el("input"); q.type = "text"; q.id = "ch-q"; q.placeholder = "code or words from the name";
    add(f, lab, q);
    box.appendChild(f);
    var hits = el("ul", "hits");
    box.appendChild(hits);
    var t = null;
    q.addEventListener("input", function () {
      clearTimeout(t);
      t = setTimeout(function () {
        clear(hits);
        if (!q.value.trim()) return;
        api("GET", "api/packages?q=" + encodeURIComponent(q.value)).then(function (r) {
          clear(hits);
          if (!r.total) { hits.appendChild(el("li", "empty", "Not in your loaded list. Check the code on your State's list.")); return; }
          r.packages.slice(0, 12).forEach(function (p) {
            var li = el("li");
            var nm = el("span", "nm");
            add(nm, el("span", "code", p.code), document.createTextNode(" " + p.name), el("span", "rule", packageLine(p)));
            var ad = el("button", "btn ghost small", "Add"); ad.type = "button";
            ad.setAttribute("aria-label", "Add " + p.code);
            ad.addEventListener("click", function () { if (chosen.indexOf(p.code) < 0) chosen.push(p.code); drawPicked(); });
            add(li, nm, ad);
            hits.appendChild(li);
          });
          if (r.total > 12) hits.appendChild(el("li", "rule", (r.total - 12) + " more: type more of the name"));
        }).catch(fail);
      }, 200);
    });
    var save = el("button", "btn primary", "Save this package choice"); save.type = "button";
    save.addEventListener("click", function () {
      post("api/case/packages", { id: v.id, codes: chosen }, "Packages saved. The checklists and the expected amount now follow them; ticks for a package's own documents start again for a new package.");
    });
    var row = el("div", "btnrow"); row.appendChild(save);
    box.appendChild(row);
    b.appendChild(box);
    return b;
  }

  function drawPricing(v) {
    var p = v.pricing, b = block("Expected amount");
    if (p.draft) b.appendChild(el("p", "stamp", "DRAFT"));
    if (p.lines.length) {
      var tbl = el("table", "price");
      var th = el("thead"), hr = el("tr");
      ["Package", "Rate", "Share", "Amount"].forEach(function (h, i) { var c = el("th", i ? "num" : null, h); c.scope = "col"; hr.appendChild(c); });
      th.appendChild(hr); tbl.appendChild(th);
      var tb = el("tbody");
      function row(cells, cls) {
        var tr = el("tr", cls);
        cells.forEach(function (c, i) {
          var td = el("td", i ? "num" : null);
          td.setAttribute("data-label", cls ? "" : ["Package", "Rate", "Share", "Amount"][i]);
          if (typeof c === "string") td.textContent = c; else if (c) td.appendChild(c);
          tr.appendChild(td);
        });
        tb.appendChild(tr);
      }
      p.lines.forEach(function (l) {
        var nm = el("span"); add(nm, el("span", "code", l.code), document.createTextNode(" " + l.name), el("br"), el("small", null, l.why));
        row([nm, rupees(l.ratePaise), pct(l.bp), rupees(l.amountPaise)]);
      });
      row(["Subtotal", "", "", rupees(p.subtotalPaise)], "sum");
      if (p.incentiveBp) row(["Incentive at " + pct(p.incentiveBp), "", "", rupees(p.incentivePaise)], "sum");
      row(["Expected", "", "", p.known ? rupees(p.totalPaise) : "cannot state"], "sum total");
      tbl.appendChild(tb);
      b.appendChild(tbl);
    }
    var ul = el("ul", "detail");
    p.notes.forEach(function (n) { ul.appendChild(el("li", null, n)); });
    b.appendChild(ul);
    b.appendChild(el("p", "rule", "Rates are the ones in force when the packages were chosen, kept with the case. Rounding: " + p.rounding + ". The payer may still deduct; the approved and paid amounts are recorded separately."));
    var st = v.state;
    if (st.claimApprovedPaise != null || st.paidPaise != null) {
      var m = el("div", "meta");
      if (st.claimApprovedPaise != null) m.appendChild(el("span", "money", "Approved " + rupees(st.claimApprovedPaise)));
      if (st.paidPaise != null) m.appendChild(el("span", "money", "Paid " + rupees(st.paidPaise) + (st.paidRef ? " (ref " + st.paidRef + ")" : "")));
      if (p.known && st.claimApprovedPaise != null && st.claimApprovedPaise !== p.totalPaise)
        m.appendChild(el("b", null, "Approved differs from expected by " + rupees(p.totalPaise - st.claimApprovedPaise)));
      b.appendChild(m);
    }
    return b;
  }

  function drawChecklist(r, stage, title) {
    var b = block(title);
    var box = el("div", "verdict " + r.verdict);
    add(box, el("p", "v", (VERDICT[r.verdict] || [0, r.verdict])[1]), el("p", null, r.summary));
    if (r.warnings.length) {
      var ul = el("ul");
      r.warnings.forEach(function (w) { ul.appendChild(el("li", null, w)); });
      box.appendChild(ul);
    }
    b.appendChild(box);
    var list = el("ul", "docs");
    r.items.forEach(function (it, i) {
      var li = el("li");
      var c = el("div", "check");
      var cb = el("input"); cb.type = "checkbox"; cb.id = "d-" + stage + "-" + i; cb.checked = it.present;
      var lab = el("label", null, it.label); lab.htmlFor = cb.id;
      lab.appendChild(el("span", "src", it.source));
      add(c, cb, lab);
      var wid = "w-" + stage + "-" + i;
      var where = el("input"); where.type = "text"; where.id = wid; where.value = it.where || ""; where.placeholder = "where it is kept";
      where.setAttribute("aria-label", "Where " + it.label + " is kept");
      function send() { post("api/case/doc", { id: current.id, stage: stage, key: it.key, present: cb.checked, where: where.value }); }
      cb.addEventListener("change", send);
      where.addEventListener("change", function () { if (cb.checked) send(); });
      add(li, c, where);
      list.appendChild(li);
    });
    b.appendChild(list);
    if (r.leftover.length) {
      var lb = el("div", "note");
      lb.appendChild(el("p", null, "Marked earlier but no longer on this checklist (not counted):"));
      r.leftover.forEach(function (m) {
        var row = el("div", "meta");
        var un = el("button", "btn ghost small noprint", "Untick"); un.type = "button";
        un.setAttribute("aria-label", "Untick " + m.label);
        un.addEventListener("click", function () { post("api/case/doc", { id: current.id, stage: stage, key: m.key, present: false, where: "" }); });
        add(row, el("span", null, m.label), un);
        lb.appendChild(row);
      });
      b.appendChild(lb);
    }
    return b;
  }

  var NOTE_LABEL = {
    preauth_query_raised: "What the query asks (required)", claim_query_raised: "What the query asks (required)",
    preauth_query_answered: "What you sent", claim_query_answered: "What you sent",
    preauth_rejected: "Reason given (required)", claim_rejected: "Reason given (required)", closed: "Why the case is closed (required)"
  };
  var AMOUNT = { preauth_approved: "Amount approved (optional)", claim_approved: "Amount approved (required)", paid: "Amount received (required)" };

  function field(labelText, input, hint) {
    var f = el("div", "field");
    var l = el("label", null, labelText); l.htmlFor = input.id;
    if (hint) l.appendChild(el("span", "hint", " " + hint));
    add(f, l, input);
    return f;
  }

  function drawEventForm(v) {
    var b = block("Record what happened on TMS");
    b.classList.add("noprint");
    if (!v.next.length) { b.appendChild(el("p", "empty", "Nothing more can happen on this case.")); return b; }
    var form = el("form", "subcard"); form.autocomplete = "off";
    var kind = el("select"); kind.id = "ev-kind";
    v.next.forEach(function (k) { kind.appendChild(option(k.kind, k.label)); });
    var at = el("input"); at.type = "datetime-local"; at.id = "ev-at";
    var note = el("textarea"); note.id = "ev-note"; note.rows = 2;
    var amount = el("input"); amount.type = "text"; amount.id = "ev-amount"; amount.inputMode = "decimal"; amount.placeholder = "e.g. 1,25,000 or 125000.50";
    var ref = el("input"); ref.type = "text"; ref.id = "ev-ref"; ref.placeholder = "UTR or payment reference";
    var fKind = field("What happened", kind), fAt = field("When it happened", at, "IST; leave empty for now — the time is taken when you press Record");
    var fNote = field("Note", note), fAmt = field("Amount (₹)", amount), fRef = field("Payment reference", ref, "optional");
    add(form, fKind, fAt, fNote, fAmt, fRef);
    function shape() {
      var k = kind.value;
      fNote.querySelector("label").firstChild.textContent = NOTE_LABEL[k] || "Note (optional)";
      fAmt.hidden = !AMOUNT[k]; if (AMOUNT[k]) fAmt.querySelector("label").firstChild.textContent = AMOUNT[k];
      fRef.hidden = k !== "paid";
    }
    kind.addEventListener("change", shape); shape();
    var sub = el("button", "btn primary", "Record"); sub.type = "submit";
    var row = el("div", "btnrow"); row.appendChild(sub); form.appendChild(row);
    form.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var body = { id: v.id, kind: kind.value, at: at.value, note: note.value, amount: fAmt.hidden ? "" : amount.value, ref: fRef.hidden ? "" : ref.value };
      post("api/case/event", body, "Recorded.");
    });
    b.appendChild(form);
    return b;
  }

  function eventDetail(e) {
    var bits = [];
    if (e.note) bits.push(e.note);
    if (e.amountPaise != null) bits.push(rupees(e.amountPaise));
    if (e.ref) bits.push("ref " + e.ref);
    if (e.kind === "created" && e.patient) bits.push(e.patient.ref + " · " + e.patient.name + (e.patient.portability ? " · portability" : ""));
    if (e.kind === "packages_set") bits.push(e.packages.map(function (p) { return p.code + " at " + rupees(p.ratePaise); }).join(", ") + " — from " + e.packages[0].listName + " (" + e.packages[0].listVersion + ")");
    if (e.kind === "doc_marked") bits.push((e.stage === "claim" ? "claim: " : "pre-auth: ") + e.docLabel + (e.present ? " — in hand" : " — not in hand") + (e.where ? ", " + e.where : ""));
    if (e.kind === "void") bits.push("voids entry " + e.target);
    if (e.submitVerdict && e.submitVerdict !== "ready") bits.push("submitted while this tool's checklist showed: " + ((VERDICT[e.submitVerdict] || [0, e.submitVerdict])[1]) + (e.missingAtSubmit && e.missingAtSubmit.length ? " — " + e.missingAtSubmit.join("; ") : ""));
    return bits.join(" · ");
  }

  function drawHistory(v) {
    var b = block("History");
    b.appendChild(el("p", "rule", "Nothing here is edited or deleted. \"Happened\" is the time you gave for the event on TMS; \"recorded\" is when it was typed in here."));
    var ul = el("ul", "rows history");
    v.events.slice().reverse().forEach(function (e) {
      var li = el("li", e.voidedBy ? "voided" : (e.kind === "void" ? "void" : ""));
      var h = el("div", "rowhead");
      add(h, el("span", "seq", "#" + e.seq), el("span", "who", e.label));
      if (e.voidedBy) h.appendChild(el("span", "chip warn", "voided by #" + e.voidedBy));
      li.appendChild(h);
      var m = el("div", "meta");
      var milestone = ["created", "packages_set", "doc_marked", "void"].indexOf(e.kind) < 0;
      if (milestone) m.appendChild(el("span", null, "happened " + when(e.at)));
      m.appendChild(el("span", null, "recorded " + when(e.recordedAt)));
      li.appendChild(m);
      var d = eventDetail(e);
      if (d) li.appendChild(el("p", "detail", d));
      ul.appendChild(li);
    });
    b.appendChild(ul);
    return b;
  }

  function drawVoidForm(v) {
    var b = block("Correct an entry");
    b.classList.add("noprint");
    var can = v.events.filter(function (e) { return e.kind !== "created" && e.kind !== "void" && !e.voidedBy; });
    if (!can.length) { b.appendChild(el("p", "empty", "Nothing to correct.")); return b; }
    var form = el("form", "subcard"); form.autocomplete = "off";
    var sel = el("select"); sel.id = "vd-target";
    sel.appendChild(option("", "— choose the entry that is wrong —"));
    can.forEach(function (e) { sel.appendChild(option(String(e.seq), "#" + e.seq + " " + e.label + (eventDetail(e) ? " · " + eventDetail(e).slice(0, 60) : ""))); });
    var why = el("input"); why.type = "text"; why.id = "vd-why";
    add(form, field("Entry", sel), field("Why it is wrong", why, "required; kept in the history"));
    form.appendChild(el("p", "rule", "Voiding keeps the entry, marked. A milestone with later ones after it cannot be voided alone: void the later ones first, then record them again in the right order."));
    var sub = el("button", "btn ghost", "Void this entry"); sub.type = "submit";
    var row = el("div", "btnrow"); row.appendChild(sub); form.appendChild(row);
    form.addEventListener("submit", function (ev) {
      ev.preventDefault();
      if (!sel.value) { fail(new Error("choose the entry to void")); return; }
      post("api/case/void", { id: v.id, target: parseInt(sel.value, 10), reason: why.value }, "Entry voided.");
    });
    b.appendChild(form);
    return b;
  }

  /* ---------- start ---------- */

  loadState().then(drawBoard).catch(fail);
})();
