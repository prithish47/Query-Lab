"use strict";

function poolSettings(c) {
  const settings = [c.workers + " workers", "1 vs " + c.pool_size + " connections", c.work_ms + " ms delay"];
  return c.mode === "open" ? [...settings, c.rate + " arrivals/s", c.deadline_ms + " ms deadline"] :
    [...settings, "Closed loop"];
}

function poolSamples(path) {
  return path.trials.flatMap(trial => trial.samples);
}

function latencyPlot(path, peak) {
  const panel = element("div", "");
  const bars = element("div", "");
  bars.className = "latency-bars";
  const sorted = poolSamples(path).sort((a, b) => a.total_ms - b.total_ms);
  for (const sample of sorted) {
    const bar = element("div", "");
    bar.title = "Acquire " + ms(sample.acquire_ms) + " · Service " + ms(sample.service_ms) +
      " · Total " + ms(sample.total_ms);
    for (const duration of [sample.acquire_ms, sample.service_ms]) {
      const segment = element("span", "");
      segment.style.height = 100 * duration / peak + "%";
      bar.append(segment);
    }
    bars.append(bar);
  }
  panel.append(element("strong", poolLabel(path)), bars, element("p", "0 – " + ms(peak) + " · " + sorted.length + " operations"));
  return panel;
}

function poolLabel(path) {
  return path.pool_size === 1 ? "1 connection" : path.pool_size + " connections";
}

function poolTrials(path) {
  const group = element("div", "");
  group.className = "table-wrap";
  const table = document.createElement("table");
  const header = table.createTHead().insertRow();
  for (const label of ["Trial", "Worker", "Op", "Acquire", "Service", "Total"]) {
    header.append(element("th", label));
  }
  const body = table.createTBody();
  path.trials.forEach((trial, i) => {
    const title = body.insertRow().insertCell();
    title.colSpan = 6;
    title.textContent = poolLabel(path) + " · Trial " + (i + 1) + " · " + ms(trial.elapsed_ms) +
      " · " + trial.throughput.toFixed(1) + " ops/s";
    for (const s of trial.samples) {
      body.append(row(i + 1, s.worker, s.operation, ms(s.acquire_ms), ms(s.service_ms), ms(s.total_ms)));
    }
  });
  group.append(table);
  return group;
}

function updatePoolMode() {
  const open = byId("pool").elements.mode.value === "open";
  const paced = byId("paced-settings");
  paced.hidden = !open;
  paced.disabled = !open;
}

function showPacedPool(run) {
  const paths = [run.baseline, run.candidate];
  const budget = run.config.deadline_ms;
  byId("pool-rates").replaceChildren(...paths.map(path => {
    const card = element("div", "");
    card.append(element("h3", poolLabel(path)), element("strong", path.on_time + " / " + path.offered + " on time"),
      element("p", path.goodput.toFixed(1) + " on-time ops/s · " + path.throughput.toFixed(1) + " completed ops/s"));
    return card;
  }));
  text("pool-conclusion", run.config.rate + " scheduled arrivals/s · " + budget + " ms deadline · " +
    run.config.workers + " in-flight slots per trial");
  const statuses = [["on_time","On time"],["late","Late"],["expired","Expired"],["dropped","Dropped"]];
  byId("pool-chart").replaceChildren(...paths.map(path => {
    const panel = element("div", "");
    const bar = element("div", "");
    bar.className = "outcome-bar";
    for (const [key, label] of statuses) {
      const segment = element("span", "");
      segment.className = key;
      segment.style.width = 100 * path[key] / path.offered + "%";
      segment.title = label + " " + path[key];
      bar.append(segment);
    }
    panel.append(element("strong", poolLabel(path)), bar,
      element("p", statuses.map(([key,label]) => label + " " + path[key]).join(" · ")));
    return panel;
  }));
  const body = byId("pool-metrics");
  body.replaceChildren();
  for (const [label, key] of [["Dispatch lag","lag_ms"],["Acquire","acquire_ms"],["Service","service_ms"],["Schedule to completion","scheduled_ms"]]) {
    for (const path of paths) {
      const stats = path[key];
      body.append(row(label, path.pool_size, ...["p50","p95","max"].map(k => stats ? ms(stats[k]) : "—")));
    }
  }
  text("pool-limits", "Latency percentiles are for completed work, except dispatch lag which covers all scheduled arrivals. Read the outcome counts alongside latency.");
  text("pool-method", run.arrivals_per_trial + " arrivals per trial. An arrival drops if all slots are occupied and expires if its deadline passes before service. In-service work drains and can complete late.");
  byId("pool-trials").replaceChildren(...paths.map(path => {
    const group = element("div", "");
    group.className = "table-wrap";
    const table = document.createElement("table");
    for (const label of ["Trial","Arrival","Offset","Dispatch lag","Elapsed","Outcome"]) {
      if (!table.tHead) table.createTHead().insertRow();
      table.tHead.rows[0].append(element("th",label));
    }
    const body = table.createTBody();
    path.trials.forEach((trial,i) => trial.samples.forEach(s => {
      body.append(row(i+1,s.operation,ms(s.arrival_ms),ms(s.lag_ms),ms(s.scheduled_ms),s.outcome.replace("_"," ")));
    }));
    group.append(element("strong",poolLabel(path)),table);
    return group;
  }));
}

function showPool(run) {
  const paced = run.config.mode === "open";
  text("pool-chart-title", paced ? "Outcomes by connection limit" : "Latency distribution");
  text("pool-caption", paced ? "Every scheduled arrival contributes to the stacked bar." :
    "Each column is one operation, sorted by total duration within its pool. Both plots share a vertical scale.");
  byId("pool-legend").hidden = paced;
  const {baseline, candidate} = run;
  const paths = [baseline, candidate];
  text("pool-sql", run.sql);
  if (run.config.mode === "open") {
    text("engine", "PostgreSQL " + run.postgres);
    text("pool-setup", [...poolSettings(run.config), new Date(run.created_at).toLocaleString()].join(" · "));
    text("pool-verified", run.verified ? "Results verified" : "Unverified");
    showPacedPool(run);
    byId("pool-preview").hidden = true;
    byId("pool-results").hidden = false;
    return;
  }
  text("engine", "PostgreSQL " + run.postgres);
  text("pool-setup", [...poolSettings(run.config), new Date(run.created_at).toLocaleString()].join(" · "));
  text("pool-verified", run.verified ? "✓ Results verified" : "Unverified");
  byId("pool-rates").replaceChildren(...paths.map(path => {
    const card = element("div", "");
    card.append(element("h3", poolLabel(path)), element("strong", path.throughput.toFixed(1) + " ops/s"),
      element("p", "Median of " + run.rounds + " trials · " + path.completed + " completed"));
    return card;
  }));
  const ratio = candidate.throughput / baseline.throughput;
  text("pool-conclusion", "The larger pool delivered " + ratio.toFixed(2) +
    "× the baseline throughput. The 95th percentile for acquiring a connection went from " +
    ms(baseline.acquire_ms.p95) + " to " + ms(candidate.acquire_ms.p95) + ".");
  const peak = Math.max(...paths.map(path => path.total_ms.max));
  byId("pool-chart").replaceChildren(...paths.map(path => latencyPlot(path, peak)));
  const body = byId("pool-metrics");
  body.replaceChildren();
  for (const [label, key] of [["Acquisition", "acquire_ms"], ["Service", "service_ms"], ["Total", "total_ms"]]) {
    for (const path of paths) {
      const stats = path[key];
      body.append(row(label, path.pool_size, ms(stats.p50), ms(stats.p95), ms(stats.max)));
    }
  }
  text("pool-limits", "Percentiles use nearest rank across all operations per pool. Each total pairs one acquisition with its service time. Phase percentiles can come from different requests.");
  text("pool-sql", run.sql);
  text("pool-method", "Both pools start warm. Each worker performs " + run.operations_per_worker +
    " operations per trial with a " + run.config.work_ms + " ms server delay. The first pool alternates each round. The delay makes this a waiting-heavy workload. CPU-heavy queries can scale differently.");
  byId("pool-trials").replaceChildren(...paths.map(poolTrials));
  byId("pool-preview").hidden = true;
  byId("pool-results").hidden = false;
}
