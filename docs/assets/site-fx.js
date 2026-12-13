// Pointer-driven polish for every page: a soft light and a dot grid that follow
// the cursor, cards that glow where the pointer is, a light that runs around the
// border of key panels, primary buttons that lean toward the cursor, tilt on
// marked images, and eyebrow labels that decode into place.
//
// Rules it keeps:
// - The page is complete without it. It only adds layers and never hides content.
// - Visitors who ask for reduced motion get none of it.
// - Pointer effects run only for a mouse or trackpad. Touch gets the rest.
// - One pointer listener, one animation frame per move, no layout reads in a loop
//   except for the few buttons marked as magnetic.
// - Mark an element with data-fx="beam", "spot", "magnet", "tilt" or "decrypt".
//   Cards are found on their own, the way site-motion.js finds them.
(function () {
  'use strict';
  if (window.__siteFx) return;

  var mq = window.matchMedia;
  if (!mq || mq('(prefers-reduced-motion: reduce)').matches) return;
  window.__siteFx = true;
  var pointerFine = mq('(hover:hover) and (pointer:fine)').matches;

  var css = [
    '@property --fx-a{syntax:"<angle>";inherits:false;initial-value:0deg}',
    '.fx-spot.fx-spot{background-image:radial-gradient(320px circle at var(--fx-x,-400px) var(--fx-y,-400px),rgba(52,211,153,.17),rgba(34,211,238,.06) 45%,transparent 70%)}',
    '.fx-rel{position:relative}',
    '.fx-ring{position:absolute;inset:0;border-radius:inherit;padding:2px;pointer-events:none;filter:drop-shadow(0 0 7px rgba(52,211,153,.65));' +
      'background:conic-gradient(from var(--fx-a),transparent 0 60%,#34d399 80%,#22d3ee 92%,transparent 100%);' +
      '-webkit-mask:linear-gradient(#000 0 0) content-box,linear-gradient(#000 0 0);-webkit-mask-composite:xor;' +
      'mask:linear-gradient(#000 0 0) content-box,linear-gradient(#000 0 0);mask-composite:exclude;' +
      'animation:fx-spin 5s linear infinite}',
    '.fx-off .fx-ring{animation-play-state:paused}',
    '@keyframes fx-spin{to{--fx-a:360deg}}',
    '.fx-light,.fx-grid{position:fixed;inset:0;pointer-events:none;z-index:-1;opacity:0;transition:opacity .6s ease}',
    '.fx-on .fx-light,.fx-on .fx-grid{opacity:1}',
    '.fx-light{background:radial-gradient(520px circle at var(--fx-x,50%) var(--fx-y,30%),rgba(52,211,153,.11),transparent 70%)}',
    '.fx-grid{background-image:radial-gradient(rgba(148,163,184,.55) 1px,transparent 1.5px);background-size:24px 24px;' +
      '-webkit-mask-image:radial-gradient(260px circle at var(--fx-x,50%) var(--fx-y,30%),#000,transparent 72%);' +
      'mask-image:radial-gradient(260px circle at var(--fx-x,50%) var(--fx-y,30%),#000,transparent 72%)}',
    '@media print{.fx-light,.fx-grid,.fx-ring{display:none}}'
  ].join('');
  var style = document.createElement('style');
  style.textContent = css;
  document.head.appendChild(style);

  var NESTED = '[class*="rounded-xl"][class*="border"], [class*="rounded-2xl"][class*="border"]';
  var GLYPHS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=';

  function decrypt(el) {
    var finalText = el.textContent, n = finalText.length, t0 = performance.now();
    var dur = Math.min(1100, 400 + n * 28);
    requestAnimationFrame(function tick(now) {
      var k = Math.min(1, (now - t0) / dur), fixed = Math.floor(k * n), out = '';
      for (var i = 0; i < n; i++) {
        var c = finalText.charAt(i);
        out += (i < fixed || !/[A-Za-z0-9]/.test(c)) ? c : GLYPHS.charAt((Math.random() * GLYPHS.length) | 0);
      }
      el.textContent = k < 1 ? out : finalText;
      if (k < 1) requestAnimationFrame(tick);
    });
  }

  // Put an inline transition on for a moment so an element eases back to rest.
  function easeBack(el, prop) {
    el.style.transition = prop + ' .25s ease-out';
    setTimeout(function () { el.style.transition = ''; }, 280);
  }

  function start() {
    var IO = 'IntersectionObserver' in window ? IntersectionObserver : null;

    // Light that runs around the border of marked panels. Paused when off screen.
    var beams = [].slice.call(document.querySelectorAll('[data-fx~="beam"]'));
    if (beams.length) {
      var beamIo = IO && new IO(function (entries) {
        entries.forEach(function (e) { e.target.classList.toggle('fx-off', !e.isIntersecting); });
      });
      beams.forEach(function (el) {
        if (getComputedStyle(el).position === 'static') el.classList.add('fx-rel');
        var ring = document.createElement('span');
        ring.className = 'fx-ring';
        ring.setAttribute('aria-hidden', 'true');
        el.appendChild(ring);
        if (beamIo) beamIo.observe(el);
      });
    }

    // Eyebrow labels decode into place once they are mostly on screen. Use a
    // monospace label so the width does not change while it scrambles.
    var labels = [].slice.call(document.querySelectorAll('[data-fx~="decrypt"]'));
    if (labels.length && IO) {
      var decIo = new IO(function (entries) {
        entries.forEach(function (e) {
          if (!e.isIntersecting) return;
          decIo.unobserve(e.target);
          decrypt(e.target);
        });
      }, { threshold: 0.6 });
      labels.forEach(function (el) { decIo.observe(el); });
    }

    if (!pointerFine) return;

    // Cards glow where the pointer is. The glow is a background layer, so it adds
    // no elements and cannot cover text. Cards that already have a background
    // image are left alone.
    function addCard(el) {
      if (el.classList.contains('fx-spot') || getComputedStyle(el).backgroundImage !== 'none') return;
      el.classList.add('fx-spot');
    }
    document.querySelectorAll('[data-fx~="spot"], .folio-card a, .jx-stats li').forEach(addCard);
    document.querySelectorAll('main ' + NESTED.split(', ').join(', main ')).forEach(function (el) {
      if (el.matches('a,button,input,textarea,select,pre,dl') || el.closest('[data-no-motion]')) return;
      if (el.querySelector(NESTED + ', canvas, form')) return;
      addCard(el);
    });

    var magnets = [].slice.call(document.querySelectorAll('main a[class*="bg-brand-500"], main button[class*="bg-brand-500"], [data-fx~="magnet"]'));
    var tilts = [].slice.call(document.querySelectorAll('[data-fx~="tilt"]'));

    var light = document.createElement('div'), grid = document.createElement('div');
    light.className = 'fx-light'; grid.className = 'fx-grid';
    light.setAttribute('aria-hidden', 'true'); grid.setAttribute('aria-hidden', 'true');
    document.body.appendChild(light); document.body.appendChild(grid);

    var raf = 0, px = 0, py = 0, target = null, lastCard = null;
    function frame() {
      raf = 0;
      var x = px + 'px', y = py + 'px';
      light.style.setProperty('--fx-x', x); light.style.setProperty('--fx-y', y);
      grid.style.setProperty('--fx-x', x); grid.style.setProperty('--fx-y', y);

      var card = target && target.closest ? target.closest('.fx-spot') : null;
      if (lastCard && lastCard !== card) {
        lastCard.style.removeProperty('--fx-x'); lastCard.style.removeProperty('--fx-y');
      }
      if (card) {
        var r = card.getBoundingClientRect();
        card.style.setProperty('--fx-x', (px - r.left) + 'px');
        card.style.setProperty('--fx-y', (py - r.top) + 'px');
      }
      lastCard = card;

      magnets.forEach(function (el) {
        var b = el.getBoundingClientRect();
        var dx = px - (b.left + b.width / 2), dy = py - (b.top + b.height / 2);
        var dist = Math.sqrt(dx * dx + dy * dy), reach = 110 + b.width / 2;
        if (dist < reach) {
          var pull = 1 - dist / reach;
          el.style.translate = Math.max(-8, Math.min(8, dx * 0.22 * pull * 2)) + 'px ' + Math.max(-6, Math.min(6, dy * 0.22 * pull * 2)) + 'px';
          el.__fxOn = true;
        } else if (el.__fxOn) {
          el.__fxOn = false; easeBack(el, 'translate'); el.style.translate = '';
        }
      });

      tilts.forEach(function (el) {
        var b = el.getBoundingClientRect();
        var u = (px - b.left) / b.width, v = (py - b.top) / b.height;
        if (u >= 0 && u <= 1 && v >= 0 && v <= 1) {
          el.style.transform = 'perspective(600px) rotateX(' + ((0.5 - v) * 14).toFixed(2) + 'deg) rotateY(' + ((u - 0.5) * 14).toFixed(2) + 'deg)';
          el.__fxOn = true;
        } else if (el.__fxOn) {
          el.__fxOn = false; easeBack(el, 'transform'); el.style.transform = '';
        }
      });
    }

    document.addEventListener('pointermove', function (e) {
      if (e.pointerType === 'touch') return;
      px = e.clientX; py = e.clientY; target = e.target;
      document.documentElement.classList.add('fx-on');
      if (!raf) raf = requestAnimationFrame(frame);
    }, { passive: true });
    document.documentElement.addEventListener('pointerleave', function () {
      document.documentElement.classList.remove('fx-on');
    });
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
  else start();
})();
