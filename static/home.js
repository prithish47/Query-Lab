"use strict";

if (location.hash.startsWith("#settings=")) {
  location.replace("/lab" + location.hash);
} else {
  loadRecording();
}

async function loadRecording() {
  const result = document.getElementById("result");
  const fields = [...document.querySelectorAll("fieldset")];
  try {
    const response = await fetch("/static/arrivals.json");
    if (!response.ok) throw new Error();
    const recorded = await response.json();
    function update() {
      const [connections, rate] = fields.map(field => Number(field.querySelector('[aria-pressed="true"]').textContent));
      const outcomes = recorded[rate][connections];
      const count = key => outcomes.filter(item => item === key).length;
      result.textContent = count("on_time") + " / " + outcomes.length + " within 100 ms";
      document.getElementById("detail").textContent =
        count("late") + " late · " + count("expired") + " expired · " + count("dropped") + " dropped";
      const config = {scenario: "pool", mode: "open", workers: 8, pool_size: 4, rate, work_ms: 30, deadline_ms: 100};
      document.querySelector(".rerun").href = "/lab#settings=" + encodeURIComponent(JSON.stringify(config));
      window.drawFlow(document.querySelector("canvas"), outcomes);
    }
    for (const field of fields) {
      for (const button of field.querySelectorAll("button")) {
        button.onclick = () => {
          field.querySelector('[aria-pressed="true"]').setAttribute("aria-pressed", "false");
          button.setAttribute("aria-pressed", "true");
          update();
        };
      }
    }
    const motion = document.getElementById("motion");
    const canvas = document.querySelector("canvas");
    motion.onclick = () => {
      const paused = canvas.toggleAttribute("data-paused");
      motion.textContent = paused ? "Resume motion" : "Pause motion";
      update();
    };
    update();
  } catch {
    result.textContent = "Recording unavailable";
    fields.forEach(field => field.disabled = true);
  }
}
