"use strict";

function updateDemand() {
  const quantity = byId("quantity");
  const stock = Number(byId("stock").value);
  quantity.max = stock;
  if (quantity.valueAsNumber > stock) quantity.value = stock;
  text("demand", quantity.validity.valid ?
    "Two buyers request " + 2 * quantity.valueAsNumber + " units in total." :
    "Choose a whole number from 1 to " + stock + ".");
}

async function checkPostgres(target) {
  try {
    const state = await (await fetch("/health", {signal: AbortSignal.timeout(3000)})).json();
    text(target, state.postgres ? "Run the experiment to collect PostgreSQL measurements." :
      "PostgreSQL is offline. Configure QUERYLAB_DSN for a dedicated lab database and restart QueryLab. See the README for setup.");
  } catch {
    text(target, "Unable to check the database configuration. Run to retry.");
  }
}

function inventorySettings(c) {
  return [c.stock + " in stock", c.quantity + " per buyer", c.hold_ms + " ms hold"];
}

function outcome(label, trial) {
  const card = element("div", "");
  card.className = trial.consistent ? "balanced" : "unbalanced";
  const status = trial.consistent ? "Balanced" : "Balance mismatch";
  const demand = trial.reservations === 1 ? "1 reservation" : trial.reservations + " reservations";
  card.append(element("h3", label), element("strong", status),
    element("p", demand + " · " + trial.final_stock + " left in stock"),
    element("p", "Expected stock after reservations: " + trial.expected_stock));
  return card;
}

function timeline(label, trial, span) {
  const block = element("article", "");
  block.className = "transaction-timeline";
  const events = [...trial.events].sort((a, b) => a.ms - b.ms);
  const heading = element("div", "");
  heading.className = "plot-heading";
  heading.append(element("strong", label), element("span", "B update " + ms(trial.wait_ms)));
  const scale = value => 100 * value / span + "%";
  block.append(heading);
  const tracks = element("div", "");
  tracks.className = "transaction-tracks";
  const cursors = [];
  const markers = new Map();
  for (const id of ["A", "B"]) {
    const lane = element("div", "");
    lane.className = "lane";
    const track = element("div", "");
    track.className = "track";
    track.setAttribute("aria-hidden", "true");
    const session = events.filter(event => event.session === id);
    const first = session[0].ms;
    const last = session.at(-1).ms;
    const bar = element("div", "");
    bar.className = "duration";
    bar.style.left = scale(first);
    bar.style.width = scale(last - first);
    track.append(bar);
    if (id === "B") {
      const sent = session.find(event => event.label === "UPDATE sent");
      const returned = session.find(event => event.label === "UPDATE returned");
      if (sent && returned) {
        const updating = element("div", "");
        updating.className = "updating";
        updating.style.left = scale(sent.ms);
        updating.style.width = scale(returned.ms - sent.ms);
        track.append(updating);
      }
    }
    for (const event of session) {
      const marker = element("span", "");
      marker.className = "event";
      marker.title = event.label + " · " + ms(event.ms);
      marker.style.left = scale(event.ms);
      track.append(marker);
      markers.set(event, marker);
    }
    const cursor = element("span", "");
    cursor.className = "cursor";
    track.append(cursor);
    cursors.push(cursor);
    const sessionLabel = element("b", id);
    sessionLabel.title = "Session " + id;
    lane.append(sessionLabel, track);
    tracks.append(lane);
  }
  const ticks = element("div", "");
  ticks.className = "ticks";
  for (const fraction of [0, .25, .5, .75, 1]) {
    ticks.append(element("span", Math.round(span * fraction) + " ms"));
  }
  const scrub = document.createElement("input");
  scrub.type = "range";
  scrub.setAttribute("aria-label", label + " event");
  scrub.min = 0;
  scrub.max = events.length - 1;
  scrub.value = Math.max(0, events.findIndex(event => event.label === "Blocked by A"));
  const caption = element("output", "");
  let selected;
  function selectEvent() {
    const event = events[scrub.valueAsNumber];
    for (const cursor of cursors) cursor.style.left = scale(event.ms);
    selected?.classList.remove("selected");
    selected = markers.get(event);
    selected.classList.add("selected");
    caption.textContent = "Event " + (scrub.valueAsNumber + 1) + "/" + events.length +
      " · " + ms(event.ms) + " · " + event.session + " · " + event.label;
    scrub.setAttribute("aria-valuetext", caption.textContent);
  }
  scrub.oninput = selectEvent;
  events.forEach((event, index) => {
    markers.get(event).onclick = () => {
      scrub.value = index;
      selectEvent();
    };
  });
  selectEvent();
  const details = element("details", "");
  const list = element("ol", "");
  for (const event of events) list.append(element("li", ms(event.ms) + " · " + event.session + " · " + event.label));
  details.append(element("summary", "All events"), list);
  const evidence = trial.blocked ? "pg_blocking_pids confirmed A blocked B." : "The monitor did not observe blocking.";
  const key = element("p", "Striped segment: UPDATE sent to returned. Select an event to trace it across both sessions.");
  key.className = "timeline-key";
  block.append(tracks, ticks, caption, scrub, key, element("p", evidence +
    " Starting reads A / B: " + trial.observed.join(" / ") + "."), details);
  return block;
}

function operators(label, trial) {
  const block = element("article", "");
  block.append(element("strong", label), element("pre", trial.sql),
    element("p", "Parameters " + JSON.stringify(trial.params)));
  const wrap = element("div", "");
  wrap.className = "table-wrap";
  const table = document.createElement("table");
  const header = table.createTHead().insertRow();
  for (const name of ["Operator", "Est. rows", "Actual rows", "Loops", "Time / loop", "Shared hits", "Reads"]) {
    header.append(element("th", name));
  }
  const body = table.createTBody();
  function syncTree(entry, ancestorHidden) {
    entry.row.hidden = ancestorHidden;
    for (const child of entry.children) {
      syncTree(child, ancestorHidden || entry.collapsed);
    }
  }
  function visit(node, depth) {
    const display = (key, formatter = String) => typeof node[key] === "number" ?
      formatter(node[key]) : "—";
    const tr = row("", display("Plan Rows"), display("Actual Rows"), display("Actual Loops"),
      display("Actual Total Time", ms), display("Shared Hit Blocks"), display("Shared Read Blocks"));
    const label = element("div", "");
    label.className = "plan-operator";
    label.style.setProperty("--depth", Math.min(depth, 12));
    const name = element("span", node["Node Type"]);
    const relation = node["Index Name"] || node["Relation Name"];
    const entry = {row: tr, collapsed: false, children: []};
    if (node.Plans?.length) {
      const toggle = element("button", "");
      toggle.type = "button";
      toggle.className = "operator-toggle";
      toggle.setAttribute("aria-expanded", "true");
      toggle.setAttribute("aria-label", "Child operators for " + node["Node Type"]);
      toggle.onclick = () => {
        entry.collapsed = !entry.collapsed;
        toggle.setAttribute("aria-expanded", String(!entry.collapsed));
        syncTree(entry, false);
      };
      label.append(toggle);
    } else {
      const branch = element("span", "");
      branch.className = "operator-branch";
      branch.setAttribute("aria-hidden", "true");
      label.append(branch);
    }
    label.append(name);
    if (relation) label.append(element("small", relation));
    tr.firstChild.append(label);
    body.append(tr);
    entry.children = (node.Plans || []).map(child => visit(child, depth + 1));
    return entry;
  }
  visit(trial.plan.Plan, 0);
  wrap.append(table);
  const raw = element("details", "");
  raw.append(element("summary", "Full plan JSON"), element("pre", JSON.stringify(trial.plan, null, 2)));
  block.append(wrap, element("p", "Buffer counts include descendant work. Read the root totals before inspecting individual operators."), raw);
  return block;
}

function showInventory(run) {
  const {baseline, candidate} = run;
  text("engine", "PostgreSQL " + run.postgres);
  text("race-setup", [...inventorySettings(run.config), new Date(run.created_at).toLocaleString()].join(" · "));
  const trials = [["Stale write", baseline], ["Atomic decrement", candidate]];
  const span = Math.max(1, ...trials.flatMap(([, trial]) => trial.events.map(event => event.ms)));
  byId("outcomes").replaceChildren(...trials.map(([label, trial]) => outcome(label, trial)));
  byId("timelines").replaceChildren(...trials.map(([label, trial]) => timeline(label, trial, span)));
  byId("operators").replaceChildren(...trials.map(([label, trial]) => operators(label, trial)));
  let explanation = "Check each balance against starting stock minus units reserved. Inspect the session events below.";
  if (!baseline.consistent && candidate.consistent) {
    explanation = "Both stale writes used the same starting balance. One decrement was lost. " +
      (candidate.reservations === 1 ? "The atomic condition rejected the second buyer after the first commit." :
        "The atomic update applied both decrements to successive balances.");
  }
  text("conclusion", explanation);
  byId("preview").hidden = true;
  byId("findings").hidden = false;
}
