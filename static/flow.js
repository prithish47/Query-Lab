// Each filament represents one arrival. The curves and moving glints are
// illustrative. Only the strand counts and outcome groups encode measurements.
(() => {
  const instances = new WeakMap();
  const channels = {
    on_time: {exit: 0.18, color: "255,179,95"},
    late: {exit: 0.45, color: "251,120,55"},
    expired: {exit: 0.67, color: "237,87,52"},
    dropped: {exit: 0.88, color: "165,152,142"}
  };
  const tau = Math.PI * 2;
  const mix = (a, b, t) => a + (b - a) * t;
  const fraction = x => x - Math.floor(x);
  const random = x => fraction(Math.sin(123.456 * x + 10) * 9393.24);
  const smooth = t => {
    const v = Math.min(1, Math.max(0, t));
    return v * v * (3 - 2 * v);
  };

  function geometry(outcomes, w, h) {
    const groups = new Map();
    for (const name of outcomes) groups.set(name, (groups.get(name) || 0) + 1);
    const ranks = new Map();
    return outcomes.map((name, i) => {
      const group = channels[name];
      const rank = ranks.get(name) || 0;
      ranks.set(name, rank + 1);
      const spread = (rank + 0.5) / groups.get(name) - 0.5;
      const f = (i + 0.5) / outcomes.length;
      const angle = f * 4.9;
      const loose = random(i) ** 7;
      const radius = 0.87 + 0.13 * random(i + 3) + loose * 0.31;
      const exit = group.exit + spread * (0.095 + groups.get(name) * 0.0018);
      const points = [];
      const path = new Path2D();
      for (let j = 0; j <= 180; j++) {
        const t = j / 180;
        const phase = angle + 6.8 * t + 0.57 * Math.sin(6 * t);
        const taper = Math.sin(t * Math.PI);
        const tube = (0.105 + 0.145 * taper + 0.045 * Math.cos(9 * t)) * radius;
        const center = 0.48 + 0.20 * Math.sin(7.7 * t - 0.73);
        const y = center + Math.sin(phase) * tube;
        const depth = Math.cos(phase);
        const lift = 0.075 * Math.sin(t * 8 + 2) * loose;
        const x = t + depth * 0.105 * taper;
        const py = mix(y + lift, exit, smooth((t - 0.57) / 0.48));
        const point = {x: x * w, y: (0.055 + py * 0.89) * h};
        points.push(point);
        if (j === 0) path.moveTo(point.x, point.y);
        else path.lineTo(point.x, point.y);
      }
      return {path, points, tone: group.color, brightness: random(i + 67), depth: Math.cos(angle + 3)};
    }).sort((a, b) => a.depth - b.depth);
  }

  function paint(ctx, strands, w, h) {
    ctx.clearRect(0, 0, w, h);
    ctx.globalCompositeOperation = "lighter";
    // A broad low-opacity pass scatters light only along the measured paths.
    for (const strand of strands) {
      const light = ctx.createLinearGradient(0, 0, w, 0);
      light.addColorStop(0, "rgba(238,75,19,0)");
      light.addColorStop(0.22, "rgba(233,65,11,0.015)");
      light.addColorStop(0.52, "rgba(246,100,24,0.025)");
      light.addColorStop(0.87, "rgba(" + strand.tone + ",0.012)");
      light.addColorStop(1, "rgba(233,88,33,0)");
      ctx.lineWidth = w * 0.024;
      ctx.strokeStyle = light;
      ctx.stroke(strand.path);
    }
    for (const strand of strands) {
      const brightness = 0.22 + 0.58 * strand.brightness;
      const light = ctx.createLinearGradient(0, 0, w, 0);
      light.addColorStop(0, "rgba(230,90,45,0)");
      light.addColorStop(0.17, "rgba(248,105,36,0.47)");
      light.addColorStop(0.39, "rgba(255,124,49,0.88)");
      light.addColorStop(0.54, "rgba(255,183,93,1)");
      light.addColorStop(0.7, "rgba(241,90,25,0.77)");
      light.addColorStop(0.92, "rgba(" + strand.tone + ",0.8)");
      light.addColorStop(1, "rgba(" + strand.tone + ",0)");
      ctx.globalAlpha = brightness * (0.72 + strand.depth * 0.28);
      ctx.lineWidth = Math.max(0.6, w / 870) * (0.55 + brightness);
      ctx.strokeStyle = light;
      ctx.stroke(strand.path);
    }
    ctx.globalAlpha = 1;
    for (let k = 0; k < 1900; k++) {
      const point = strands[k % strands.length].points[10 + Math.floor(random(k + 19) * 158)];
      const x = point.x + (random(k) - 0.5) * w * 0.19;
      const y = point.y + (random(k + 90) - 0.5) * h * 0.52;
      const r = random(k + 72);
      ctx.fillStyle = "rgba(255,146,60," + (0.09 + r * 0.44) + ")";
      ctx.fillRect(x, y, r * 1.3, r * 1.3);
    }
  }

  window.drawFlow = function drawFlow(canvas, outcomes) {
    instances.get(canvas)?.();
    const ctx = canvas.getContext("2d");
    if (!ctx || !outcomes.length) return;
    const background = document.createElement("canvas");
    const motion = matchMedia("(prefers-reduced-motion: reduce)");
    let strands = [];
    let w, h, frame, visible = true, previous = 0, pointer = null;

    function render(time) {
      frame = 0;
      if (!visible || !strands.length) return;
      if (!motion.matches && !canvas.hasAttribute("data-paused")) frame = requestAnimationFrame(render);
      if (time && time - previous < 32) return;
      previous = time || 0;
      ctx.clearRect(0, 0, w, h);
      ctx.drawImage(background, 0, 0, w, h);
      ctx.globalCompositeOperation = "lighter";
      strands.forEach((strand, i) => {
        const phase = fraction(i * 0.618 + (motion.matches ? 0 : time || 0) * (0.00009 + 0.00005 * random(i)));
        const position = phase * 180;
        const index = Math.floor(position);
        const from = strand.points[index];
        const to = strand.points[index + 1];
        const point = {
          x: mix(from.x, to.x, position - index),
          y: mix(from.y, to.y, position - index)
        };
        const lit = pointer && Math.abs(pointer - point.x) < w * 0.12;
        const alpha = Math.sin(phase * Math.PI) * (lit ? 1 : 0.63);
        ctx.fillStyle = "rgba(" + strand.tone + "," + alpha + ")";
        ctx.beginPath();
        ctx.arc(point.x, point.y, lit ? 2.1 : 0.55 + strand.brightness, 0, tau);
        ctx.fill();
        if (lit || strand.brightness > 0.86) {
          ctx.strokeStyle = ctx.fillStyle;
          ctx.lineWidth = lit ? 1.8 : 1;
          ctx.beginPath();
          for (let j = Math.max(0, index - 3); j <= index; j++) ctx.lineTo(strand.points[j].x, strand.points[j].y);
          ctx.lineTo(point.x, point.y);
          ctx.stroke();
        }
      });
      ctx.globalCompositeOperation = "source-over";
    }

    function refresh() {
      cancelAnimationFrame(frame);
      render(0);
    }

    function measure() {
      if (w === canvas.clientWidth && h === canvas.clientHeight) return;
      w = canvas.clientWidth;
      h = canvas.clientHeight;
      if (!w || !h) return;
      const scale = Math.min(2, devicePixelRatio || 1);
      background.width = canvas.width = Math.round(w * scale);
      background.height = canvas.height = Math.round(h * scale);
      ctx.setTransform(scale, 0, 0, scale, 0, 0);
      const offline = background.getContext("2d");
      offline.scale(scale, scale);
      strands = geometry(outcomes, w, h);
      paint(offline, strands, w, h);
      refresh();
    }
    measure();
    const resize = new ResizeObserver(measure);
    const observer = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting;
      refresh();
    });
    function point(event) {
      pointer = event.type === "pointerleave" ? null : event.offsetX;
      if (motion.matches) refresh();
    }
    canvas.addEventListener("pointermove", point);
    canvas.addEventListener("pointerleave", point);
    observer.observe(canvas);
    resize.observe(canvas);
    motion.addEventListener("change", refresh);
    instances.set(canvas, () => {
      cancelAnimationFrame(frame);
      canvas.removeEventListener("pointermove", point);
      canvas.removeEventListener("pointerleave", point);
      observer.disconnect();
      resize.disconnect();
      motion.removeEventListener("change", refresh);
    });
  };
})();
