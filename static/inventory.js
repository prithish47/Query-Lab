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

async function checkPostgres() {
  try {
    const state = await (await fetch("/health", {signal: AbortSignal.timeout(3000)})).json();
    text("availability", state.postgres ? "Run the experiment to inspect both sessions." :
      "PostgreSQL is offline. Configure QUERYLAB_DSN for a dedicated lab database and restart QueryLab. See the README for setup.");
  } catch {
    text("availability", "Unable to check the database configuration. Run to retry.");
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
  const events = [...trial.events].sort((a, b) => a.ms - b.ms);
  const heading = element("div", "");
  heading.className = "line";
  heading.append(element("strong", label), element("span", "B update · " + ms(trial.wait_ms)));
  const scale = value => 100 * value / span + "%";
  block.append(heading);
  const tracks = element("div", "");
  const cursors = [];
  for (const id of ["A", "B"]) {
    const lane = element("div", "");
    lane.className = "lane";
    const track = element("div", "");
    track.className = "track";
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
    }
    const cursor = element("span", "");
    cursor.className = "cursor";
    track.append(cursor);
    cursors.push(cursor);
    lane.append(element("b", id), track);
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
  function selectEvent() {
    const event = events[scrub.valueAsNumber];
    for (const cursor of cursors) cursor.style.left = scale(event.ms);
    caption.textContent = "Event " + (scrub.valueAsNumber + 1) + "/" + events.length +
      " · " + ms(event.ms) + " · " + event.session + " · " + event.label;
    scrub.setAttribute("aria-valuetext", caption.textContent);
  }
  scrub.oninput = selectEvent;
  selectEvent();
  const details = element("details", "");
  const list = element("ol", "");
  for (const event of events) list.append(element("li", ms(event.ms) + " · " + event.session + " · " + event.label));
  details.append(element("summary", "All events"), list);
  const evidence = trial.blocked ? "pg_blocking_pids confirmed A blocked B." : "The monitor did not observe blocking.";
  block.append(tracks, ticks, caption, scrub, element("p", evidence +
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
  for (const name of ["Operator", "Est. rows", "Actual rows", "Loops", "Total / loop", "Shared hits", "Reads"]) {
    header.append(element("th", name));
  }
  const body = table.createTBody();
  function visit(node, depth) {
    const item = row(node["Node Type"], node["Plan Rows"], node["Actual Rows"],
      node["Actual Loops"], ms(node["Actual Total Time"]), node["Shared Hit Blocks"], node["Shared Read Blocks"]);
    item.firstChild.style.paddingLeft = (12 + depth * 18) + "px";
    body.append(item);
    for (const child of node.Plans || []) visit(child, depth + 1);
  }
  visit(trial.plan.Plan, 0);
  wrap.append(table);
  const raw = element("details", "");
  raw.append(element("summary", "Full plan JSON"), element("pre", JSON.stringify(trial.plan, null, 2)));
  block.append(wrap, raw);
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
