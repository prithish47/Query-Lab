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
  if (Array.isArray(stored)) runs = stored.filter(run =>
    run?.config?.scenario === "pool" ? run.verified && run.baseline?.trials && run.candidate?.trials :
    run?.config?.scenario === "inventory" ? run.baseline?.events && run.candidate?.events :
    run?.protocol === 1 && Object.hasOwn(scenarios, run.config?.scenario) &&
    Object.hasOwn(strategies, run.config?.strategy)).slice(0, 20);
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

function describe() {
  text("description", scenarios[byId("scenario").value][1]);
  text("strategy-note", strategies[byId("strategy").value][1]);
  text("intro-strategy", strategies[byId("strategy").value][0]);
  text("intro-prompt", strategies[byId("strategy").value][1] + " Check its effect on reads, inserts and storage.");
}

function drawChart(first, second) {
  const chart = byId("chart");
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
    draw("line", {x1: 48, x2: 404, y1: y(value), y2: y(value), stroke: "#dde2ea"});
    draw("text", {x: 42, y: y(value) + 4, "text-anchor": "end"}, Number(value.toPrecision(3)));
  }
  first.forEach((_, i) => draw("text", {x: x(i), y: 144, "text-anchor": "middle"}, i + 1));
  function plot(values, color, label) {
    const points = values.map((v, i) => x(i) + "," + y(v)).join(" ");
    draw("polyline", {points, fill: "none", stroke: color, "stroke-width": 2.4});
    values.forEach((v, i) => {
      const dot = draw("circle", {cx: x(i), cy: y(v), r: 4, fill: color, stroke: "white"});
      const title = document.createElementNS(chart.namespaceURI, "title");
      title.textContent = label + " · Trial " + (i + 1) + " · " + ms(v);
      dot.append(title);
    });
  }
  plot(first, "#00796c", "Baseline");
  plot(second, "#2949df", "Candidate");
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

function show(run) {
  current = run;
  latest.set(controls, run);
  labs.get(controls).render(run);
  byId("export").disabled = false;
  text("notice", "");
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

async function execute() {
  if (busy) return;
  busy = true;
  const config = Object.fromEntries(new FormData(controls));
  for (const key of Object.keys(config)) {
    if (key !== "scenario" && key !== "strategy") config[key] = Number(config[key]);
  }
  const inputs = [...controls.elements, byId("history"), byId("export"), ...document.querySelectorAll("nav button")];
  inputs.forEach(node => node.disabled = true);
  byId("notice").className = "";
  if (controls === pool) text("notice", "Warming both pools and measuring three paired trials…");
  else if (controls === inventory) text("notice", "Running both write strategies in concurrent PostgreSQL sessions…");
  else text("notice", "Generating " + number(config.rows) + " orders and running paired trials…");
  try {
    const response = await fetch("/api/run", {
      method: "POST", headers: {"Content-Type": "application/json"},
      body: JSON.stringify(config), signal: AbortSignal.timeout(30000)
    });
    const run = await response.json();
    if (!response.ok) throw new Error(run.error || "Experiment failed.");
    show(run);
    runs.unshift(run);
    runs = runs.slice(0, 20);
    text("total", runs.length);
    try {
      localStorage.setItem(historyKey, JSON.stringify(runs));
    } catch {
      persistent = false;
    }
  } catch (error) {
    byId("notice").className = "error";
    text("notice", error.message + (current ? " Previous results shown." : " Try again."));
  } finally {
    busy = false;
    inputs.forEach(node => node.disabled = false);
    byId("export").disabled = !current;
  }
}

function openHistory() {
  const drawer = byId("drawer");
  text("saved", !runs.length ? "No completed runs yet." :
    persistent ? "Last 20 runs saved in this browser." : "Browser storage unavailable. Runs last for this tab only.");
  byId("entries").replaceChildren(...runs.map(run => {
    const item = document.createElement("article");
    const c = run.config;
    const form = c.scenario === "inventory" ? inventory : c.scenario === "pool" ? pool : indexes;
    const actions = document.createElement("div");
    actions.className = "line";
    for (const label of ["View", "Replay"]) {
      const button = element("button", label);
      button.onclick = () => {
        selectLab(form);
        for (const key of new FormData(form).keys()) {
          controls.elements.namedItem(key).value = String(c[key]);
        }
        if (form === inventory) updateDemand();
        if (form === indexes) describe();
        drawer.close();
        if (label === "View") show(run);
        else controls.requestSubmit();
      };
      actions.append(button);
    }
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
    item.append(element("strong", name),
      element("p", [...settings, new Date(run.created_at).toLocaleString()].join(" · ")), actions);
    return item;
  }));
  drawer.showModal();
}

byId("export").onclick = () => {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([JSON.stringify(current, null, 2)], {type: "application/json"}));
  const suffix = current.config.seed ?? Date.parse(current.created_at);
  link.download = "querylab-" + current.config.scenario + "-" + suffix + ".json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
};
byId("history").onclick = openHistory;
byId("close").onclick = () => byId("drawer").close();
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
  byId(lab.nav).onclick = () => selectLab(form);
  form.onsubmit = event => {
    event.preventDefault();
    execute();
  };
}
indexes.onreset = () => queueMicrotask(describe);
indexes.onchange = describe;
inventory.onreset = () => queueMicrotask(updateDemand);
inventory.oninput = updateDemand;
updateDemand();
text("total", runs.length);
describe();
