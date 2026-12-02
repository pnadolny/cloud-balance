(function () {
  var dialog = document.getElementById("payee-graph");
  var dataEl = document.getElementById("payee-history");
  if (!dialog || !dataEl) return;

  var history = {};
  try {
    history = JSON.parse(dataEl.textContent) || {};
  } catch (e) {
    history = {};
  }

  var title = document.getElementById("payee-graph-title");
  var note = document.getElementById("payee-graph-note");
  var mount = document.getElementById("payee-graph-mount");

  document.querySelectorAll(".payee-graph").forEach(function (btn) {
    btn.addEventListener("click", function () {
      openGraph(btn.getAttribute("data-payee") || "");
    });
  });

  dialog.addEventListener("click", function (e) {
    if (e.target === dialog) dialog.close();
  });

  function openGraph(name) {
    title.textContent = name;
    draw(history[name] || []);
    if (!dialog.open) dialog.showModal();
  }

  function draw(points) {
    mount.replaceChildren();
    if (!points.length) {
      note.textContent = "";
      var empty = document.createElement("p");
      empty.className = "empty";
      empty.textContent = "No transactions yet.";
      mount.appendChild(empty);
      return;
    }

    var summary = rangeSummary(points);
    note.textContent = summary;

    var W = 720;
    var H = 320;
    var n = points.length;
    var padL = 78;
    var padR = 16;
    var padT = 18;
    var padB = 40;
    var plotW = W - padL - padR;
    var plotH = H - padT - padB;
    var min = 0;
    var max = 0;
    for (var i = 0; i < n; i++) {
      if (points[i].cents < min) min = points[i].cents;
      if (points[i].cents > max) max = points[i].cents;
    }
    if (min === 0 && max === 0) {
      min = -100;
      max = 100;
    }
    var span = max - min || 1;
    function yOf(cents) {
      return padT + (max - cents) / span * plotH;
    }
    var zeroY = yOf(0);
    var slot = plotW / n;
    var barW = Math.min(18, Math.max(1.5, slot * 0.72));

    var svg = svgEl("svg", {
      viewBox: "0 0 " + W + " " + H,
      role: "img",
      "aria-label": "Monthly transaction totals"
    });
    svg.appendChild(svgEl("line", {
      x1: padL, x2: W - padR, y1: zeroY, y2: zeroY,
      stroke: "#bdbdbd", "stroke-width": "1"
    }));

    var yLabels = [max, 0, min];
    var placed = [];
    for (var yi = 0; yi < yLabels.length; yi++) {
      var yy = yOf(yLabels[yi]);
      var clash = false;
      for (var pi = 0; pi < placed.length; pi++) {
        if (Math.abs(placed[pi] - yy) < 14) clash = true;
      }
      if (clash) continue;
      placed.push(yy);
      var ylab = svgEl("text", {
        x: padL - 8,
        y: yy,
        "text-anchor": "end",
        "dominant-baseline": "middle",
        fill: "#757575",
        "font-size": "11",
        "font-family": "system-ui, sans-serif"
      });
      ylab.textContent = compactUSD(yLabels[yi]);
      svg.appendChild(ylab);
    }

    var bars = [];
    for (var bi = 0; bi < n; bi++) {
      var cents = points[bi].cents;
      var y = yOf(cents);
      var bar = svgEl("rect", {
        x: (padL + bi * slot + (slot - barW) / 2).toFixed(2),
        y: Math.min(y, zeroY).toFixed(2),
        width: barW.toFixed(2),
        height: Math.max(1, Math.abs(y - zeroY)).toFixed(2),
        fill: cents > 0 ? "#1b7f2a" : (cents < 0 ? "#c62828" : "#bdbdbd")
      });
      svg.appendChild(bar);
      bars.push(bar);
    }

    var xLabels = axisLabels(points);
    var drawn = [];
    for (var li = 0; li < xLabels.length; li++) {
      var lx = padL + (xLabels[li].i + 0.5) * slot;
      var prev = drawn[drawn.length - 1];
      if (prev && lx - prev.x < 34) {
        if (xLabels[li].span > prev.span) {
          prev.el.setAttribute("x", lx.toFixed(2));
          prev.el.textContent = xLabels[li].text;
          prev.x = lx;
          prev.span = xLabels[li].span;
        }
        continue;
      }
      var xlab = svgEl("text", {
        x: lx.toFixed(2),
        y: H - 14,
        fill: "#757575",
        "font-size": "11",
        "font-family": "system-ui, sans-serif",
        "text-anchor": "middle"
      });
      xlab.textContent = xLabels[li].text;
      svg.appendChild(xlab);
      drawn.push({ x: lx, span: xLabels[li].span, el: xlab });
    }

    svg.addEventListener("pointermove", function (e) {
      var rect = svg.getBoundingClientRect();
      var x = (e.clientX - rect.left) * (W / rect.width);
      var idx = Math.floor((x - padL) / slot);
      if (idx < 0 || idx >= n) return;
      for (var k = 0; k < bars.length; k++) {
        bars[k].setAttribute("opacity", k === idx ? "1" : "0.45");
      }
      note.textContent = pointSummary(points[idx]);
    });
    svg.addEventListener("pointerleave", function () {
      for (var k = 0; k < bars.length; k++) bars[k].setAttribute("opacity", "1");
      note.textContent = summary;
    });

    mount.appendChild(svg);
  }

  function rangeSummary(points) {
    var span = points.length === 1 ? "1 month" : points.length + " months";
    if (points.length === 1) return span + " · " + points[0].label;
    return span + " · " + points[0].label + " – " + points[points.length - 1].label;
  }

  function pointSummary(p) {
    if (!p.count) return p.label + " · $0.00";
    var noun = p.count === 1 ? "transaction" : "transactions";
    return p.label + " · " + formatUSD(p.cents) + " · " + p.count + " " + noun;
  }

  function axisLabels(points) {
    var n = points.length;
    var out = [];
    if (n <= 16) {
      for (var i = 0; i < n; i++) {
        var label = points[i].label;
        var text = n <= 8 ? label.slice(0, 3) + " '" + label.slice(-2) : label.slice(0, 3);
        out.push({ i: i, text: text, span: 1 });
      }
      return out;
    }
    var seen = {};
    for (var j = 0; j < n; j++) {
      var year = points[j].label.slice(-4);
      if (seen[year]) continue;
      seen[year] = true;
      var end = j;
      while (end + 1 < n && points[end + 1].label.slice(-4) === year) end++;
      out.push({ i: (j + end) / 2, text: year, span: end - j + 1 });
    }
    return out;
  }

  function formatUSD(cents) {
    var sign = cents < 0 ? "-" : "";
    cents = Math.abs(cents);
    var dollars = Math.floor(cents / 100);
    var frac = cents % 100;
    return sign + "$" + withCommas(dollars) + "." + (frac < 10 ? "0" : "") + frac;
  }

  function compactUSD(cents) {
    var sign = cents < 0 ? "-" : "";
    var abs = Math.abs(cents) / 100;
    if (abs >= 1000) return sign + "$" + trimNum(abs / 1000) + "k";
    return sign + "$" + trimNum(abs);
  }

  function trimNum(n) {
    var s = n >= 100 ? n.toFixed(0) : n.toFixed(1);
    return s.replace(/\.0$/, "");
  }

  function withCommas(n) {
    var s = String(n);
    var out = "";
    while (s.length > 3) {
      out = "," + s.slice(-3) + out;
      s = s.slice(0, -3);
    }
    return s + out;
  }

  function svgEl(name, attrs) {
    var el = document.createElementNS("http://www.w3.org/2000/svg", name);
    for (var k in attrs) el.setAttribute(k, attrs[k]);
    return el;
  }
})();
