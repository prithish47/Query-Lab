"use strict";

const byId = id => document.getElementById(id);
const indexes = byId("controls");
const inventory = byId("inventory");
const pool = byId("pool");
const labs = new Map([
  [indexes, {nav: "indexes", title: "Index lab", subtitle: byId("subtitle").textContent, render: showIndexes}],
  [inventory, {nav: "transactions", title: "Transaction lab", subtitle: "Investigate concurrent writes, row locks and lost updates.", render: showInventory}],
  [pool, {nav: "pools", title: "Pool lab", subtitle: "Measure how connection limits affect throughput and time spent waiting.", render: showPool}]
]);
let controls = indexes;
let busy = false;
let activeRun;
const latest = new Map();
const scenarios = {
  feed: ["Recent orders", "Fetch the 50 newest orders for tenant 1."],
  queue: ["Pending queue", "Find the 50 oldest pending orders for tenant 1."],
  revenue: ["Revenue by status", "Sum order values by status for tenant 1."]
};
const strategies = {
  tenant: ["Tenant only", "Index the tenant ID alone."],
  compound: ["Compound", "Include the keys used for filtering and ordering."],
  covering: ["Covering", "Include every column needed to answer the query."]
};
const historyKey = "querylab.runs.v1";
let current;
let runs = [];
let persistent = true;
try {
  const stored = JSON.parse(localStorage.getItem(historyKey) || "[]");
  if (Array.isArray(stored)) runs = stored.slice(0, 20).filter(validReport);
} catch {
  persistent = false;
}
const number = value => value.toLocaleString("en-US");
const ms = value => value.toFixed(3) + " ms";
const size = value => (value / 1048576).toFixed(2) + " MiB";
const text = (id, value) => { byId(id).textContent = value; };
const element = (tag, value) => {
  const node = document.createElement(tag);
  node.textContent = value;
  return node;
};

const previewSQL = {
  feed: "SELECT id, created, cents, customer FROM orders\nWHERE tenant = ? ORDER BY created DESC, id DESC LIMIT 50",
  queue: "SELECT id, created, customer FROM orders\nWHERE tenant = ? AND status = 'pending'\nORDER BY created, id LIMIT 50",
  revenue: "SELECT status, sum(cents) FROM orders\nWHERE tenant = ? GROUP BY status ORDER BY status"
};

function describe() {
  text("query-preview", previewSQL[byId("scenario").value]);
  text("description", scenarios[byId("scenario").value][1]);
  text("strategy-note", strategies[byId("strategy").value][1]);
  text("intro-strategy", strategies[byId("strategy").value][0]);
  text("intro-prompt", strategies[byId("strategy").value][1] + " Check its effect on reads, inserts and storage.");
}

function drawChart(first, second) {
  const chart = byId("chart");
  const trial = byId("trial");
  trial.replaceChildren(...first.map((_, i) => element("option", String(i + 1))));
  chart.replaceChildren();
  function draw(tag, attributes, label = "") {
    const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
    node.textContent = label;
    chart.append(node);
    return node;
  }
  const peak = Math.max(...first, ...second) || 1;
  const x = index => 54 + index * 342 / (first.length - 1);
  const y = value => 124 - 110 * value / peak;
  for (let i = 0; i <= 4; i++) {
    const value = i * peak / 4;
    draw("line", {x1: 48, x2: 404, y1: y(value), y2: y(value), stroke: "var(--line)"});
    draw("text", {x: 42, y: y(value) + 4, "text-anchor": "end"}, Number(value.toPrecision(3)));
  }
  first.forEach((_, i) => draw("text", {x: x(i), y: 144, "text-anchor": "middle"}, i + 1));
  function plot(values, color, label) {
    const points = values.map((v, i) => x(i) + "," + y(v)).join(" ");
    draw("polyline", {points, fill: "none", stroke: color, "stroke-width": 2.2, "stroke-dasharray": label === "Baseline" ? "4 3" : "none"});
    values.forEach((v, i) => {
      const dot = draw("circle", {cx: x(i), cy: y(v), r: 4, fill: color, stroke: "white"});
      const title = document.createElementNS(chart.namespaceURI, "title");
      title.textContent = label + " · Trial " + (i + 1) + " · " + ms(v);
      dot.append(title);
    });
  }
  const marker = draw("line", {y1: 13, y2: 125, stroke: "var(--muted)", "stroke-dasharray": "2 3"});
  plot(first, "var(--baseline)", "Baseline");
  plot(second, "var(--candidate)", "Candidate");
  trial.onchange = () => {
    const i = trial.selectedIndex;
    marker.setAttribute("x1", x(i));
    marker.setAttribute("x2", x(i));
    text("trial-values", "Baseline " + ms(first[i]) + " / Candidate " + ms(second[i]));
  };
  trial.onchange();
}

function row(...values) {
  const tr = document.createElement("tr");
  tr.append(...values.map(value => element("td", value)));
  return tr;
}

function metric(name, a, b, format) {
  const change = a ? (b / a - 1) * 100 : null;
  const delta = change === null ? "—" : (change > 0 ? "+" : "") + change.toFixed(1) + "%";
  const tr = row(name, format(a), format(b), delta);
  if (change) tr.lastChild.className = change > 0 ? "bad" : "good";
  return tr;
}

function estimate() {
  const input = byId("mix");
  if (!input.value || !input.checkValidity()) {
    text("estimate", "Enter a whole number from 0 to 1,000,000.");
    return;
  }
  const {baseline: a, candidate: b} = current;
  const saving = a.median_ms - b.median_ms;
  const penalty = b.write_ms - a.write_ms;
  const net = input.valueAsNumber * saving - penalty;
  const reads = Math.ceil(penalty / saving);
  const threshold = saving > 0 && penalty > 0 ?
    " Offset the insert penalty with " + number(reads) + (reads === 1 ? " read" : " reads") + " per batch." : "";
  const payoff = net > 0 ?
    " Batches to recover the build cost ≈ " + number(Math.ceil(b.build_ms / net)) + "." : "";
  const direction = net >= 0 ? " saves " : " adds ";
  text("estimate", "The index" + direction + ms(Math.abs(net)) + " per batch including reads." + threshold + payoff);
}
byId("mix").oninput = estimate;

function saveRun(run) {
  runs = [run, ...runs].slice(0, 20);
  text("total", runs.length);
  try {
    localStorage.setItem(historyKey, JSON.stringify(runs));
    persistent = true;
  } catch {
    persistent = false;
  }
}

function show(run) {
  current = run;
  latest.set(controls, run);
  labs.get(controls).render(run);
  byId("export").disabled = false;
  const badge = controls === indexes ? document.querySelector("#report .success") :
    controls === pool ? byId("pool-verified") : null;
  if (controls === inventory) text("inventory-provenance", run.imported ? "Imported report" : "");
  if (badge) {
    badge.textContent = run.imported ? "Imported report" :
      controls === pool ? "✓ Results verified" : "✓ Results match";
  }
  byId("notice").className = "";
  text("notice", run.imported ?
    "Imported evidence · File structure checked. Measurements and origin are unverified. Replay in History to collect a fresh run." : "");
}

function showIndexes(run) {
  byId("intro").hidden = true;
  const {config, baseline: a, candidate: b} = run;
  text("engine", "SQLite " + run.sqlite);
  text("name", scenarios[config.scenario][0] + " · " + strategies[config.strategy][0]);
  text("setup", [number(config.rows) + " orders", number(run.tenant_rows) + " for tenant 1",
    config.skew + "% target", "Seed " + config.seed, new Date(run.created_at).toLocaleString()].join(" · "));
  text("ratio", Number(run.speedup.toPrecision(3)) + "×");
  text("comparison", ms(a.median_ms) + " → " + ms(b.median_ms) + " median");
  drawChart(a.reads_ms, b.reads_ms);
  const counters = Number.isInteger(a.fullscan_steps) && Number.isInteger(b.fullscan_steps);
  const work = counters ? [
    metric("VM steps", a.vm_steps, b.vm_steps, number),
    metric("Full-scan steps", a.fullscan_steps, b.fullscan_steps, number),
    metric("Sort operations", a.sort_ops, b.sort_ops, number)
  ] : [metric("Est. VM steps", a.vm_steps, b.vm_steps, value => value ? number(value) : "<100")];
  text("counter-method", counters ?
    "SQLite statement counters cover one untimed execution per strategy. Full-scan steps count advances during table scans. Sorts count operations, regardless of size." :
    "This earlier report estimates VM steps from SQLite progress callbacks.");
  byId("metrics").replaceChildren(
    metric("Median read", a.median_ms, b.median_ms, ms),
    metric("200 inserts", a.write_ms, b.write_ms, ms),
    metric("Database size", a.bytes, b.bytes, size),
    ...work
  );
  text("cost", "Index build took " + ms(b.build_ms) + ". Timings show medians of eight warm in-memory trials. Inserts exclude commit and rollback.");
  text("sql", run.sql);
  text("params", "Bound parameters " + JSON.stringify(run.params));
  text("ddl", run.ddl);
  byId("base-plan").replaceChildren(...a.plan.map(line => element("li", line)));
  byId("candidate-plan").replaceChildren(...b.plan.map(line => element("li", line)));
  byId("raw").replaceChildren(...a.reads_ms.map((value, i) => row(i + 1,
    value, b.reads_ms[i], a.writes_ms[i], b.writes_ms[i])));
  text("verification", run.count + " matching rows · SHA-256 " + run.digest);
  estimate();
  byId("report").hidden = false;
}

async function execute(reference) {
  if (busy) return;
  busy = true;
  const config = Object.fromEntries(new FormData(controls));
  if (config.mode === "closed") delete config.mode;
  for (const key of Object.keys(config)) {
    if (!["scenario", "strategy", "mode"].includes(key)) config[key] = Number(config[key]);
  }
  if (!validSettings(config)) {
    busy = false;
    text("notice", "Check the experiment settings and try again.");
    return;
  }
  const controller = new AbortController();
  activeRun = controller;
  const cancel = byId("cancel-run");
  const submit = controls.querySelector('button[aria-keyshortcuts]');
  const restore = document.activeElement === submit;
  let finished = false;
  cancel.hidden = false;
  const inputs = [...controls.elements, byId("history"), byId("export"), ...document.querySelectorAll("nav button")];
  inputs.forEach(node => node.disabled = true);
  byId("notice").className = "";
  if (controls === pool) text("notice", "Warming both pools and measuring three paired trials…");
  else if (controls === inventory) text("notice", "Running both write strategies in concurrent PostgreSQL sessions…");
  else text("notice", "Generating " + number(config.rows) + " orders and running paired trials…");
  try {
    const response = await fetch("/api/run", {
      method: "POST", headers: {"Content-Type": "application/json"},
      body: JSON.stringify(config), signal: AbortSignal.any([controller.signal, AbortSignal.timeout(30000)])
    });
    const run = await response.json();
    if (!response.ok) throw new Error(run.error || "Experiment failed.");
    show(run);
    finished = true;
    saveRun(run);
    if (reference?.imported) {
      let message = "Fresh run completed with the imported settings. Inspect both reports in History.";
      if (controls === indexes) {
        const same = reference.digest === run.digest &&
          (!reference.fixture_digest || reference.fixture_digest === run.fixture_digest);
        message = same ? "Replay matched the imported result fingerprint. Timings are from this run." :
          "Replay differs from the imported result or data fingerprint. Compare the settings and engine versions.";
        if (!same) byId("notice").className = "error";
      }
      text("notice", message);
    }
  } catch (error) {
    byId("notice").className = controller.signal.aborted ? "" : "error";
    const reason = controller.signal.aborted ? "Run cancelled." :
      error.name === "TimeoutError" ? "Run timed out." : error.message;
    text("notice", reason + (current?.imported ? " Imported results still shown." :
      current ? " Previous results shown." : " Try again."));
  } finally {
    busy = false;
    activeRun = undefined;
    const cancelledFromButton = document.activeElement === cancel;
    cancel.hidden = true;
    inputs.forEach(node => node.disabled = false);
    if (controls === pool) updatePoolMode();
    byId("export").disabled = !current;
    if (restore || cancelledFromButton) {
      if (finished) focusEvidence();
      else submit.focus();
    }
  }
}

function focusEvidence() {
  const id = controls === indexes ? "report" : controls === inventory ? "findings" : "pool-results";
  byId(id).querySelector("h2").focus({preventScroll: window.matchMedia("(min-width: 641px)").matches});
}

byId("cancel-run").onclick = () => activeRun?.abort();
document.addEventListener("keydown", event => {
  if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey) ||
      event.repeat || busy || byId("drawer").open) return;
  event.preventDefault();
  controls.querySelector('button[aria-keyshortcuts]').focus();
  controls.requestSubmit();
});

function settingsForm(c) {
  return c.scenario === "inventory" ? inventory : c.scenario === "pool" ? pool : indexes;
}

function loadSettings(c) {
  if (!validSettings(c)) return;
  const form = settingsForm(c);
  selectLab(form);
  form.reset();
  if (form === pool && form.elements.namedItem("mode")) {
    form.elements.namedItem("mode").value = c.mode || "closed";
    updatePoolMode();
  }
  for (const key of new FormData(form).keys()) {
    if (Object.hasOwn(c, key)) form.elements.namedItem(key).value = String(c[key]);
  }
  if (form === inventory) updateDemand();
  if (form === indexes) describe();
}

function openHistory() {
  const drawer = byId("drawer");
  text("saved", !runs.length ? "No completed runs yet." :
    persistent ? "Last 20 runs saved in this browser." : "Browser storage unavailable. Runs last for this tab only.");
  byId("entries").replaceChildren(...runs.map(run => {
    const item = document.createElement("article");
    const c = run.config;
    const form = settingsForm(c);
    const actions = document.createElement("div");
    actions.className = "line";
    for (const label of ["View", "Replay"]) {
      const button = element("button", label);
      button.onclick = () => {
        loadSettings(c);
        drawer.close();
        if (label === "View") {
          show(run);
          focusEvidence();
        }
        else execute(run);
      };
      actions.append(button);
    }
    const share = element("button", "Copy link");
    share.title = "Copy a link to settings only";
    share.onclick = async () => {
      const url = new URL(location.pathname, location.origin);
      url.hash = "settings=" + encodeURIComponent(JSON.stringify(c));
      try {
        await navigator.clipboard.writeText(url.href);
        text("import-status", "Settings link copied. It opens this lab without running it. Share the JSON export to include results.");
      } catch {
        text("import-status", "Copy the settings link manually: " + url.href);
      }
    };
    actions.style.flexWrap = "wrap";
    actions.append(share);
    let name, settings;
    if (form === pool) {
      name = "PostgreSQL · Connection pool";
      settings = poolSettings(c);
    } else if (form === inventory) {
      name = "PostgreSQL · Inventory race";
      settings = inventorySettings(c);
    } else {
      name = scenarios[c.scenario][0] + " · " + strategies[c.strategy][0];
      settings = [number(c.rows) + " rows", c.skew + "%", "Seed " + c.seed];
    }
    item.append(element("strong", (run.imported ? "Imported · " : "") + name),
      element("p", [...settings, new Date(run.created_at).toLocaleString()].join(" · ")), actions);
    return item;
  }));
  if (!drawer.open) drawer.showModal();
}

function setupImport() {
  const action = element("button", "Import JSON");
  action.id = "import-report";
  const input = document.createElement("input");
  input.id = "report-file";
  input.type = "file";
  input.accept = ".json,application/json";
  input.hidden = true;
  const status = element("p", "Open a QueryLab JSON export up to 256 KiB in this browser.");
  status.id = "import-status";
  status.setAttribute("role", "status");
  const section = document.createElement("section");
  section.style.marginTop = "16px";
  section.append(action, input, status);
  byId("saved").after(section);
}
if (!byId("import-report")) setupImport();
byId("import-report").onclick = () => byId("report-file").click();
byId("report-file").onchange = async event => {
  const file = event.target.files[0];
  if (!file) return;
  event.target.value = "";
  try {
    const run = await readReportFile(file);
    saveRun(run);
    openHistory();
    text("import-status", "Imported into this browser. Origin and timings are unverified. View the report or replay its settings.");
  } catch (error) {
    text("import-status", error.message);
  }
};

byId("export").onclick = () => {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([JSON.stringify(current)], {type: "application/json"}));
  const suffix = current.config.seed ?? Date.parse(current.created_at);
  link.download = "querylab-" + current.config.scenario + "-" + suffix + ".json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
};
byId("history").onclick = openHistory;
byId("close").onclick = () => byId("drawer").close();
byId("drawer").onclose = () => text("import-status", "");
function selectLab(form) {
  if (busy) return;
  controls = form;
  current = latest.get(controls);
  for (const [item, lab] of labs) {
    item.hidden = item !== controls;
    byId(lab.nav).setAttribute("aria-pressed", String(item === controls));
  }
  byId("race").hidden = form !== inventory;
  byId("pool-lab").hidden = form !== pool;
  byId("report").hidden = form !== indexes || !current;
  byId("intro").hidden = form !== indexes || !!current;
  byId("export").disabled = !current;
  const {title, subtitle} = labs.get(form);
  document.title = title + " · QueryLab";
  document.querySelector("h1").textContent = title;
  text("subtitle", subtitle);
  text("notice", "");
  text("engine", form === indexes ? "SQLite" : "PostgreSQL");
  if (current) show(current);
  else if (form !== indexes) checkPostgres(form === pool ? "pool-availability" : "availability");
}
for (const [form, lab] of labs) {
  byId(lab.nav).onclick = () => {
    selectLab(form);
    history.replaceState(null, "", form === indexes ? "/lab" : "/lab#" + lab.nav);
  };
  form.onsubmit = event => {
    event.preventDefault();
    execute();
  };
}
indexes.onreset = () => queueMicrotask(describe);
indexes.onchange = describe;
inventory.onreset = () => queueMicrotask(updateDemand);
inventory.oninput = updateDemand;
if (pool.elements.namedItem("mode")) {
  pool.onreset = () => queueMicrotask(updatePoolMode);
  pool.onchange = updatePoolMode;
  updatePoolMode();
}
updateDemand();
text("total", runs.length);
describe();
if (location.hash === "#transactions") selectLab(inventory);
if (location.hash === "#pools") selectLab(pool);
if (location.hash.startsWith("#settings=")) {
  try {
    if (location.hash.length > 1024) throw new Error();
    const config = JSON.parse(decodeURIComponent(location.hash.slice("#settings=".length)));
    if (!validSettings(config)) throw new Error();
    loadSettings(config);
    text("notice", "Shared settings loaded. Run the experiment to collect measurements here.");
  } catch {
    text("notice", "This settings link is invalid. Choose a workload to begin.");
  }
}

// Only the fixed configuration vocabulary can travel from an export or link
// into the form. SQL, plans and timings are display-only evidence.
function validSettings(c) {
  if (!c || typeof c !== "object" || Array.isArray(c)) return false;
  const fields = Object.keys(c).length;
  if (c.scenario === "inventory") {
    return fields === 4 && [1, 5, 20].includes(c.stock) && Number.isInteger(c.quantity) &&
      c.quantity >= 1 && c.quantity <= c.stock && [50, 200, 500].includes(c.hold_ms);
  }
  if (c.scenario === "pool") {
    const open = c.mode === "open";
    return [4, 8].includes(c.workers) && [2, 4].includes(c.pool_size) && [10, 30].includes(c.work_ms) &&
      (open ? fields === 7 && [40, 100, 200].includes(c.rate) && [50, 100, 200].includes(c.deadline_ms) :
        fields === 4);
  }
  return fields === 5 && ["feed", "queue", "revenue"].includes(c.scenario) &&
    ["tenant", "compound", "covering"].includes(c.strategy) && [10000, 50000, 200000].includes(c.rows) &&
    [10, 50, 90].includes(c.skew) && Number.isInteger(c.seed) && c.seed >= 1 && c.seed <= 999999;
}

function validReport(run) {
  // Bound nesting before traversing plans, caching or formatting raw JSON.
  function bounded(value, depth) {
    if (depth > 20) return false;
    if (typeof value === "number") return Number.isFinite(value);
    if (typeof value === "string") return value.length <= 8192;
    if (!value || typeof value !== "object") return true;
    return Object.keys(value).every(key => !["__proto__", "constructor", "prototype"].includes(key) &&
      bounded(value[key], depth + 1));
  }
  const label = value => typeof value === "string" && value.length > 0;
  const measure = value => Number.isFinite(value) && value >= 0 && value < 1e12;
  const count = value => Number.isSafeInteger(value) && value >= 0;
  const list = (items, n, check) => Array.isArray(items) && items.length === n && items.every(check);
  const fingerprint = value => typeof value === "string" && /^[a-f0-9]{64}$/.test(value);

  function validPlan(node) {
    return node && label(node["Node Type"]) && measure(node["Actual Total Time"]) &&
      ["Plan Rows", "Actual Rows", "Actual Loops", "Shared Hit Blocks", "Shared Read Blocks"].every(key => count(node[key])) &&
      (node.Plans === undefined || (Array.isArray(node.Plans) && node.Plans.every(validPlan)));
  }

  function inventorySide(side) {
    const events = side.events;
    return label(side.sql) && Array.isArray(side.params) && side.params.every(count) &&
      measure(side.wait_ms) && side.blocked === true && list(side.observed, 2, v => v === run.config.stock) &&
      [1, 2].includes(side.reservations) && count(side.final_stock) &&
      side.expected_stock === run.config.stock - side.reservations * run.config.quantity &&
      side.consistent === (side.final_stock === side.expected_stock) &&
      Array.isArray(events) && events.length <= 32 &&
      events.every(e => ["A", "B"].includes(e.session) && label(e.label) && measure(e.ms)) &&
      ["A", "B"].every(id => events.some(e => e.session === id && e.label === "Committed")) &&
      events.some(e => e.session === "B" && e.label === "Blocked by A") && validPlan(side.plan.Plan);
  }

  function indexSide(side) {
    const timings = values => list(values, 8, measure);
    return timings(side.reads_ms) && timings(side.writes_ms) && count(side.bytes) &&
      count(side.vm_steps) && measure(side.median_ms) && side.median_ms > 0 &&
      measure(side.write_ms) && measure(side.build_ms) && Array.isArray(side.plan) &&
      side.plan.length > 0 && side.plan.length <= 32 && side.plan.every(label) &&
      (side.fullscan_steps === undefined || (count(side.fullscan_steps) && count(side.sort_ops)));
  }

  function poolSide(side) {
    const open = run.config.mode === "open";
    const perTrial = open ? 32 : run.config.workers * 4;
    const distribution = stats => stats && measure(stats.p50) && measure(stats.p95) &&
      measure(stats.max) && stats.p50 <= stats.p95 && stats.p95 <= stats.max;
    function sample(s) {
      if (![s.acquire_ms, s.service_ms, s.total_ms].every(measure) || !count(s.worker) || !count(s.operation)) return false;
      if (!open) return s.checksum === 500500;
      return ["on_time", "late", "expired", "dropped"].includes(s.outcome) &&
        [s.lag_ms, s.arrival_ms, s.scheduled_ms].every(measure) &&
        s.checksum === (["on_time", "late"].includes(s.outcome) ? 500500 : 0);
    }
    if (!list(side.trials, 3, trial => measure(trial.elapsed_ms) && measure(trial.throughput) &&
      (!open || measure(trial.goodput)) && list(trial.samples, perTrial, sample) && trial.samples.every((s, i) => {
        if (!open) return s.worker === Math.floor(i / 4) + 1 && s.operation === (i % 4) + 1;
        if (s.operation !== i + 1 || Math.abs(s.arrival_ms - i * 1000 / run.config.rate) > 0.0001) return false;
        if (s.outcome === "on_time") return s.scheduled_ms <= run.config.deadline_ms;
        if (s.outcome === "late") return s.scheduled_ms > run.config.deadline_ms;
        return s.outcome === "expired" ? s.scheduled_ms >= run.config.deadline_ms : s.worker === 0;
      }))) return false;
    if (open) {
      const samples = side.trials.flatMap(t => t.samples);
      if (!distribution(side.lag_ms) || !measure(side.goodput) || side.offered !== samples.length ||
          !["on_time", "late", "expired", "dropped"].every(key =>
            side[key] === samples.filter(s => s.outcome === key).length) ||
          side.completed !== side.on_time + side.late) return false;
    } else if (side.completed !== 3 * perTrial || side.throughput <= 0) return false;
    const metrics = [side.acquire_ms, side.service_ms, side.total_ms];
    if (open) metrics.push(side.scheduled_ms);
    return measure(side.throughput) && metrics.every(stats => side.completed ? distribution(stats) : stats === null);
  }

  try {
    if (!validSettings(run?.config) || !bounded(run, 0) || !label(run.created_at) ||
        !Number.isFinite(Date.parse(run.created_at))) return false;
    const pair = [run.baseline, run.candidate];
    if (run.config.scenario === "inventory") return label(run.postgres) && pair.every(inventorySide);
    if (run.config.scenario === "pool") {
      return label(run.postgres) && label(run.sql) && run.verified === true && run.rounds === 3 &&
        (run.config.mode === "open" ? run.arrivals_per_trial === 32 : run.operations_per_worker === 4) &&
        run.baseline.pool_size === 1 && run.candidate.pool_size === run.config.pool_size && pair.every(poolSide);
    }
    return run.protocol === 1 && label(run.sqlite) && count(run.count) && count(run.tenant_rows) &&
      label(run.sql) && label(run.ddl) && list(run.params, 1, v => v === 1) && fingerprint(run.digest) &&
      (!Object.hasOwn(run, "fixture_digest") || fingerprint(run.fixture_digest)) &&
      measure(run.speedup) && pair.every(indexSide);
  } catch {
    // A missing branch in an untrusted report invalidates just that entry.
    return false;
  }
}

async function readReportFile(file) {
  if (file.size > 256 * 1024) throw new Error("Choose a JSON report up to 256 KiB.");
  let run;
  try {
    run = JSON.parse(await file.text());
  } catch {
    throw new Error("Could not read the file as JSON.");
  }
  if (!validReport(run)) throw new Error("Choose one complete QueryLab JSON export with supported settings and measurements.");
  return {...run, imported: true};
}
