// The pictures of the guides: the wheel zooms where the pointer is, a drag
// with the left button moves a zoomed picture, a double click (or Escape)
// puts it back. The frame keeps the picture's width and proportions.
(function () {
  'use strict';
  var MAX = 8, STEP = 1.2;
  function setup(frame) {
    var img = frame.querySelector('img');
    if (!img || frame.dataset.zoom) return;
    frame.dataset.zoom = '1';
    var scale = 1, x = 0, y = 0, drag = null;
    function apply() {
      // The picture always covers the frame: no empty edges.
      var w = frame.clientWidth, h = frame.clientHeight;
      x = Math.min(0, Math.max(w - w * scale, x));
      y = Math.min(0, Math.max(h - h * scale, y));
      img.style.transform = scale === 1 ? '' : 'translate(' + x + 'px,' + y + 'px) scale(' + scale + ')';
      frame.classList.toggle('zoomed', scale > 1);
    }
    function zoomAt(next, cx, cy) {
      next = Math.min(MAX, Math.max(1, next));
      if (next === scale) return false;
      // The point under the pointer stays under it.
      x = cx - (cx - x) * (next / scale);
      y = cy - (cy - y) * (next / scale);
      scale = next;
      if (scale === 1) { x = 0; y = 0; }
      apply();
      return true;
    }
    function reset() { scale = 1; x = 0; y = 0; apply(); }
    frame.addEventListener('wheel', function (e) {
      if (e.ctrlKey || !e.deltaY) return; // the browser's own zoom
      var r = frame.getBoundingClientRect();
      var changed = zoomAt(e.deltaY < 0 ? scale * STEP : scale / STEP, e.clientX - r.left, e.clientY - r.top);
      // At its own size the wheel goes on scrolling the page down.
      if (changed || scale > 1) e.preventDefault();
    }, { passive: false });
    frame.addEventListener('pointerdown', function (e) {
      if (e.button !== 0 || e.pointerType === 'touch' || scale === 1) return;
      drag = { px: e.clientX, py: e.clientY, x: x, y: y };
      frame.setPointerCapture(e.pointerId);
      frame.classList.add('dragging');
      e.preventDefault();
    });
    frame.addEventListener('pointermove', function (e) {
      if (!drag) return;
      x = drag.x + e.clientX - drag.px;
      y = drag.y + e.clientY - drag.py;
      apply();
    });
    function drop() { drag = null; frame.classList.remove('dragging'); }
    frame.addEventListener('pointerup', drop);
    frame.addEventListener('pointercancel', drop);
    frame.addEventListener('dblclick', function (e) { e.preventDefault(); reset(); });
    frame.addEventListener('keydown', function (e) {
      var r = frame.getBoundingClientRect();
      if (e.key === 'Escape' || e.key === '0') reset();
      else if (e.key === '+' || e.key === '=') zoomAt(scale * STEP, r.width / 2, r.height / 2);
      else if (e.key === '-') zoomAt(scale / STEP, r.width / 2, r.height / 2);
      else if (scale > 1 && e.key.indexOf('Arrow') === 0) {
        x += e.key === 'ArrowLeft' ? 60 : e.key === 'ArrowRight' ? -60 : 0;
        y += e.key === 'ArrowUp' ? 60 : e.key === 'ArrowDown' ? -60 : 0;
        apply();
        e.preventDefault();
      }
    });
    img.addEventListener('dragstart', function (e) { e.preventDefault(); });
    window.addEventListener('resize', apply);
  }
  function all() { Array.prototype.forEach.call(document.querySelectorAll('figure.shot .zoom'), setup); }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', all); else all();
})();
