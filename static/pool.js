"use strict";

function poolSettings(c) {
  return [c.workers + " workers", "1 vs " + c.pool_size + " connections", c.work_ms + " ms delay"];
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

function showPool(run) {
  const {baseline, candidate} = run;
  const paths = [baseline, candidate];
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
