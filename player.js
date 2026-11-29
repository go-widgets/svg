(function () {
  "use strict";
  var LBL = { play: %PLAY%, pause: %PAUSE%, restart: %RESTART% };
  var svg = document.querySelector("#pl-stage svg");
  var btn = document.getElementById("pl-play");
  var seek = document.getElementById("pl-seek");
  var out = document.getElementById("pl-time");
  var loop = document.getElementById("pl-loop");
  var STEP = 5000;
  var total = 0;
  var playing = true;

  function anims() {
    return document.getAnimations().filter(function (a) {
      var t = a.effect && a.effect.target;
      return t && svg && svg.contains(t);
    });
  }
  function mmss(ms) {
    var s = Math.floor(ms / 1000);
    return Math.floor(s / 60) + ":" + ("0" + (s % 60)).slice(-2);
  }
  function now(list) {
    if (!list.length) return 0;
    var t = list[0].currentTime || 0;
    if (!(total > 0)) return 0;
    return loop.checked ? t % total : Math.min(t, total);
  }
  function visible() {
    var v = [];
    var gs = svg.querySelectorAll("g.f");
    for (var i = 0; i < gs.length; i++) {
      if (getComputedStyle(gs[i]).visibility === "visible") v.push(i);
    }
    return v.join(",");
  }
  function paint() {
    var list = anims();
    if (!total) {
      list.forEach(function (a) {
        var d = a.effect.getComputedTiming().duration;
        if (typeof d === "number" && d > total) total = d;
      });
      if (total) seek.max = String(Math.round(total));
    }
    var t = now(list);
    if (document.activeElement !== seek || !seek.dataset.drag) seek.value = String(Math.round(t));
    out.textContent = mmss(t) + " / " + mmss(total);
    seek.setAttribute("aria-valuetext", out.textContent);
    document.body.dataset.t = String(Math.round(t));
    document.body.dataset.playing = playing ? "1" : "0";
    document.body.dataset.visible = visible();
    if (!loop.checked && total && t >= total - 1 && playing) setPlaying(false);
  }
  function setPlaying(p) {
    playing = p;
    var list = anims();
    list.forEach(function (a) { p ? a.play() : a.pause(); });
    btn.textContent = p ? LBL.pause : LBL.play;
    btn.setAttribute("aria-label", btn.textContent);
    btn.setAttribute("aria-pressed", p ? "false" : "true");
  }
  function seekTo(ms) {
    if (!total) return;
    var t = Math.max(0, Math.min(ms, total));
    anims().forEach(function (a) { a.currentTime = t; });
    paint();
  }
  function toggle() {
    if (!playing && !loop.checked && now(anims()) >= total - 1) seekTo(0);
    setPlaying(!playing);
    paint();
  }
  function applyLoop() {
    anims().forEach(function (a) {
      a.effect.updateTiming(loop.checked ? { iterations: Infinity, fill: "none" } : { iterations: 1, fill: "forwards" });
    });
  }

  btn.addEventListener("click", toggle);
  seek.addEventListener("pointerdown", function () { seek.dataset.drag = "1"; });
  window.addEventListener("pointerup", function () { delete seek.dataset.drag; });
  seek.addEventListener("input", function () { seekTo(Number(seek.value)); });
  loop.addEventListener("change", function () { applyLoop(); paint(); });
  document.addEventListener("keydown", function (e) {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === " " && e.target !== btn && e.target !== loop) {
      e.preventDefault();
      toggle();
    } else if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      if (e.target === loop) return;
      e.preventDefault();
      seekTo(now(anims()) + (e.key === "ArrowRight" ? STEP : -STEP));
    }
  });

  function tick() {
    paint();
    requestAnimationFrame(tick);
  }
  // #t=<ms> opens at that time, #t=<ms>&pause holds it there.
  var h = location.hash.replace(/^#/, "").split("&");
  var t0 = NaN, hold = false;
  h.forEach(function (kv) {
    if (kv.indexOf("t=") === 0) t0 = Number(kv.slice(2));
    if (kv === "pause") hold = true;
  });
  paint();
  if (isFinite(t0)) seekTo(t0);
  if (hold) setPlaying(false);
  paint();
  requestAnimationFrame(tick);
})();
