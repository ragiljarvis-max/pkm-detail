(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const state = {
    id: null,
    items: [],
    selected: new Set(),
    expanded: new Set(),
    collapsed: new Set(), // key item yg blok detailnya disembunyikan (collapse)
    filter: "",
  };

  // ---------- util ----------
  function fmtNum(n) {
    if (!isFinite(n)) return "0";
    return n.toLocaleString("id-ID", { maximumFractionDigits: 3 });
  }
  function toast(msg, isErr = false) {
    const t = $("toast");
    t.textContent = msg;
    t.className = "toast" + (isErr ? " err" : "");
    clearTimeout(toast._t);
    toast._t = setTimeout(() => t.classList.add("hidden"), 3800);
  }
  function busy(on, text = "Memproses…") {
    $("busy-text").textContent = text;
    $("busy").classList.toggle("hidden", !on);
  }
  async function api(url, opts) {
    const r = await fetch(url, opts);
    if (!r.ok) {
      let msg = r.statusText;
      try { msg = (await r.text()) || msg; } catch (_) {}
      throw new Error(msg);
    }
    return r;
  }

  // ---------- import ----------
  async function doImport(file) {
    busy(true, "Membaca " + file.name + "…");
    try {
      const fd = new FormData();
      fd.append("file", file, file.name);
      const r = await api("/api/v1/import", { method: "POST", body: fd });
      const data = await r.json();
      state.id = data.id;
      state.items = data.items || [];
      state.selected = new Set();
      state.expanded = new Set();
      state.collapsed = new Set();
      state.filter = "";
      $("search").value = "";
      $("sum-src").textContent = data.source || "—";
      $("sum-src").title = (data.source || "") + (data.sheet ? " · sheet: " + data.sheet : "");
      $("sum-groups").textContent = data.num_groups ?? state.items.length;
      $("sum-uniq").textContent = data.num_items ?? "—";
      $("dropzone").classList.add("hidden");
      $("summary").classList.remove("hidden");
      $("picker").classList.remove("hidden");
      $("btn-export").disabled = false;
      // Default: centang semua item (mudah di-clear bila ingin sebagian).
      state.items.forEach((it) => state.selected.add(it.key));
      renderList();
      updateSummary();
      toast(`Terdeteksi ${data.num_items ?? state.items.length} item unik · ${data.num_groups ?? state.items.length} grup`);
    } catch (e) {
      toast("Import gagal: " + e.message, true);
    } finally {
      busy(false);
    }
  }

  // ---------- render ----------
  function visibleItems() {
    const f = state.filter.trim().toLowerCase();
    if (!f) return state.items;
    return state.items.filter((it) =>
      (it.code + " " + it.name + " " + it.sub_io).toLowerCase().includes(f)
    );
  }

  function renderList() {
    const list = $("item-list");
    list.innerHTML = "";
    const vis = visibleItems();
    const frag = document.createDocumentFragment();
    for (const it of vis) {
      const row = document.createElement("div");
      row.className = "item-row" + (state.selected.has(it.key) ? " checked" : "") +
        (state.expanded.has(it.key) ? " expanded" : "");
      row.dataset.key = it.key;

      const chk = document.createElement("input");
      chk.type = "checkbox";
      chk.checked = state.selected.has(it.key);
      chk.addEventListener("click", (e) => {
        e.stopPropagation();
        toggleSelect(it.key, chk.checked);
      });

      const exp = document.createElement("span");
      exp.className = "col-exp";
      exp.textContent = "▶";

      const cell = (cls, txt, title) => {
        const s = document.createElement("span");
        s.className = cls;
        s.textContent = txt;
        if (title) s.title = title;
        return s;
      };
      const qty = document.createElement("span");
      qty.className = "col-qty";
      qty.innerHTML = `<span class="in">${fmtNum(it.qty_in)}</span> / <span class="out">${fmtNum(it.qty_out)}</span>`;

      row.append(
        wrap(chk, "col-check"), cell("col-code", it.code), cell("col-name", it.name, it.name),
        cell("col-sub", it.sub_io), cell("col-loc", it.location), cell("col-rows", String(it.rows)),
        qty, exp
      );
      row.addEventListener("click", () => toggleExpand(it));

      frag.appendChild(row);

      if (state.expanded.has(it.key)) {
        // Bar collapse: elemen TERPISAH dr trans-wrap agar tak ikut terhapus
        // saat renderTrans me-render table detail (container.innerHTML="").
        const isCol = state.collapsed.has(it.key);
        const bar = document.createElement("div");
        bar.className = "trans-collapse";
        bar.dataset.colKey = it.key;
        bar.setAttribute("role", "button");
        bar.setAttribute("tabindex", "0");
        bar.innerHTML = `<button class="btn xs col-toggle" data-col-toggle="${cssEsc(it.key)}" `
          + `aria-expanded="${!isCol}" title="${isCol ? "Tampilkan" : "Sembunyikan"} detail">${isCol ? "▸" : "▾"}</button>`
          + `<span class="col-label">${isCol ? "Tampilkan detail" : "Sembunyikan detail"}</span>`;
        bar.addEventListener("click", (e) => {
          e.stopPropagation();
          toggleCollapse(it.key);
        });
        bar.addEventListener("keydown", (e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            e.stopPropagation();
            toggleCollapse(it.key);
          }
        });
        frag.appendChild(bar);

        const tw = document.createElement("div");
        tw.className = "trans-wrap" + (isCol ? " collapsed" : "");
        tw.dataset.wrap = it.key;
        frag.appendChild(tw);
        // Render transaksi async agar list header tetap cepat.
        setTimeout(() => renderTrans(tw, it), 0);
      }
    }
    list.appendChild(frag);
    const none = vis.length === 0;
    $("empty-note").classList.toggle("hidden", !none);
  }

  function wrap(el, cls) {
    const s = document.createElement("span");
    s.className = cls;
    s.appendChild(el);
    return s;
  }

  function renderTrans(container, it) {
    container.innerHTML = "";
    const tbl = document.createElement("table");
    tbl.className = "trans";
    const cols = ["Transaction Date", "Transaction Number", "Ref IO", "Location",
      "Lot Number", "Uom", "Qty Received", "Qty Issuing", "Beg. Balance", "End Balance"];
    // Indeks kolom di array 16 sel:
    const idx = [10, 11, 15, 3, 4, 5, 8, 9, 6, 12];
    const numeric = new Set([6, 7, 8, 9, 12]);
    const thead = tbl.createTHead().insertRow();
    cols.forEach((c) => {
      const th = document.createElement("th");
      th.textContent = c;
      thead.appendChild(th);
    });
    const tb = tbl.createTBody();
    // Urutan tampil = urutan asli file (export yang mengurutkan Ref IO).
    for (const t of it.trans || []) {
      const tr = tb.insertRow();
      idx.forEach((ci) => {
        const td = tr.insertCell();
        td.textContent = t.cells[ci] ?? "";
        if (numeric.has(ci)) td.className = "num";
        if (ci === 15) td.className = "dim";
      });
    }
    if (!(it.trans || []).length) {
      const tr = tb.insertRow();
      const td = tr.insertCell();
      td.colSpan = cols.length;
      td.textContent = "Tidak ada baris transaksi.";
    }
    container.appendChild(tbl);
  }

  async function ensureTrans(it) {
    if (it.trans) return;
    busy(true, "Memuat transaksi…");
    try {
      const r = await api(`/api/v1/item?id=${encodeURIComponent(state.id)}&key=${encodeURIComponent(it.key)}`);
      const data = await r.json();
      it.trans = data.trans || [];
    } catch (e) {
      toast("Gagal memuat transaksi: " + e.message, true);
      it.trans = [];
    } finally {
      busy(false);
    }
  }

  async function toggleExpand(it) {
    if (state.expanded.has(it.key)) {
      state.expanded.delete(it.key);
      renderList();
      return;
    }
    await ensureTrans(it);
    state.expanded.add(it.key);
    renderList();
  }

  // toggleCollapse sembunyikan/tampilkan blok table detail satu item.
  // HANYA menyentuh state.collapsed — state.selected (sumber export) tak berubah.
  function toggleCollapse(key) {
    if (state.collapsed.has(key)) state.collapsed.delete(key);
    else state.collapsed.add(key);
    const col = state.collapsed.has(key);
    const bar = document.querySelector(`.trans-collapse[data-col-key="${cssEsc(key)}"]`);
    const wrap = document.querySelector(`.trans-wrap[data-wrap="${cssEsc(key)}"]`);
    if (bar) {
      bar.classList.toggle("collapsed", col);
      const btn = bar.querySelector(".col-toggle");
      if (btn) {
        btn.textContent = col ? "▸" : "▾";
        btn.setAttribute("aria-expanded", String(!col));
        btn.title = (col ? "Tampilkan" : "Sembunyikan") + " detail";
      }
      const label = bar.querySelector(".col-label");
      if (label) label.textContent = col ? "Tampilkan detail" : "Sembunyikan detail";
    }
    if (wrap) wrap.classList.toggle("collapsed", col);
  }

  // ---------- select ----------
  function toggleSelect(key, on) {
    if (on) state.selected.add(key); else state.selected.delete(key);
    const row = document.querySelector(`.item-row[data-key="${cssEsc(key)}"]`);
    if (row) row.classList.toggle("checked", on);
    updateSummary();
  }
  function cssEsc(s) {
    return (window.CSS && CSS.escape) ? CSS.escape(s) : s.replace(/["\\]/g, "\\$&");
  }
  function updateSummary() {
    let rows = 0;
    for (const it of state.items) {
      if (state.selected.has(it.key)) rows += it.rows;
    }
    $("sum-sel").textContent = state.selected.size;
    $("sum-rows").textContent = rows;
  }

  // ---------- export ----------
  async function doExport() {
    if (!state.id) return;
    if (!state.selected.size) { toast("Belum ada item tercentang", true); return; }
    busy(true, "Membuat file export…");
    try {
      const r = await api("/api/v1/export", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          id: state.id,
          keys: [...state.selected],
          excludeADZPH: !$("opt-return").checked,
          excludeBPBPH: !$("opt-receiving").checked,
          skipNoTx: $("opt-skip-no-tx").checked,
          onlyRMB: $("opt-only-rmb").checked,
          collapseGroups: $("opt-collapse-groups").checked,
          splitRM: $("opt-split-rm").checked,
          rm1: [...document.querySelectorAll(".rm1:checked")].map((c) => c.value),
          rm2: [...document.querySelectorAll(".rm2:checked")].map((c) => c.value),
          excludeCodes: [...document.querySelectorAll(".excl:checked")].map((c) => c.value),
          showFormula: $("opt-show-formula").checked,
        }),
      });
      const blob = await r.blob();
      const cd = r.headers.get("Content-Disposition") || "";
      const m = /filename="([^"]+)"/.exec(cd);
      const name = m ? m[1] : "pkm-detail-export.xlsx";
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url; a.download = name;
      document.body.appendChild(a); a.click(); a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 4000);
      toast("Export siap: " + name);
    } catch (e) {
      toast("Export gagal: " + e.message, true);
    } finally {
      busy(false);
    }
  }

  // ---------- events ----------
  $("file-input").addEventListener("change", (e) => {
    const f = e.target.files && e.target.files[0];
    if (f) doImport(f);
    e.target.value = "";
  });
  const dz = $("dropzone");
  ["dragenter", "dragover"].forEach((ev) =>
    dz.addEventListener(ev, (e) => { e.preventDefault(); dz.classList.add("drag"); }));
  ["dragleave", "drop"].forEach((ev) =>
    dz.addEventListener(ev, (e) => { e.preventDefault(); dz.classList.remove("drag"); }));
  dz.addEventListener("drop", (e) => {
    const f = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
    if (f) doImport(f);
  });
  $("btn-export").addEventListener("click", doExport);
  $("search").addEventListener("input", (e) => {
    state.filter = e.target.value;
    const vis = visibleItems();
    const filtered = !!state.filter.trim();
    const note = $("filter-note");
    note.classList.toggle("hidden", !filtered);
    note.textContent = filtered ? `${vis.length} dari ${state.items.length} item` : "";
    renderList();
  });
  $("btn-select-all").addEventListener("click", () => {
    visibleItems().forEach((it) => state.selected.add(it.key));
    renderList(); updateSummary();
  });
  $("btn-clear-all").addEventListener("click", () => {
    visibleItems().forEach((it) => state.selected.delete(it.key));
    renderList(); updateSummary();
  });
  $("btn-expand-all").addEventListener("click", async () => {
    busy(true, "Memuat transaksi…");
    try {
      for (const it of visibleItems()) {
        await ensureTrans(it);
        state.expanded.add(it.key);
      }
    } finally { busy(false); }
    renderList();
  });
  $("btn-collapse-all").addEventListener("click", () => {
    state.expanded.clear();
    renderList();
  });

  // ---------- dropdown opsi export (icon gear) ----------
  const optsBtn = $("btn-opts");
  const optsMenu = $("opts-menu");
  function setOptsOpen(open) {
    optsMenu.classList.toggle("hidden", !open);
    optsBtn.setAttribute("aria-expanded", String(open));
    optsBtn.classList.toggle("active", open);
  }
  optsBtn.addEventListener("click", (e) => {
    e.stopPropagation();
    setOptsOpen(optsMenu.classList.contains("hidden"));
  });
  optsMenu.addEventListener("click", (e) => e.stopPropagation());
  // Split RM: panel checkbox prefix Ref IO muncul saat opsi dicentang.
  const splitRm = $("opt-split-rm");
  const rmOpts = $("rm-opts");
  function syncRmOpts() {
    rmOpts.classList.toggle("hidden", !splitRm.checked);
  }
  splitRm.addEventListener("change", syncRmOpts);
  syncRmOpts();
  document.addEventListener("click", () => setOptsOpen(false));
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") setOptsOpen(false);
  });
})();
