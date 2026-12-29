// The homepage mini-game: the first Gatekeeper mission, on a copy of the hero
// scene. It is only loaded after a visitor asks for it. The scene itself is
// hidden while this runs and comes back untouched on exit. The verifier in
// play.wasm decides every step.
(function () {
  var scene = document.querySelector('.bs');
  var button = document.getElementById('control-agent');
  var box, stage;

  function load(src) {
    return new Promise(function (ok, no) {
      var s = document.createElement('script');
      s.src = src;
      s.onload = ok;
      s.onerror = function () { s.remove(); no(new Error('could not load ' + src)); };
      document.head.appendChild(s);
    });
  }

  var engine;
  function ready() {
    if (window.gatekeeperReady) return Promise.resolve();
    if (engine) return engine;
    engine = (window.Go ? Promise.resolve() : load('/play/wasm_exec.js')).then(function () {
      var go = new window.Go();
      return fetch('/play/play.wasm')
        .then(function (r) { if (!r.ok) throw new Error('HTTP ' + r.status); return r.arrayBuffer(); })
        .then(function (b) { return WebAssembly.instantiate(b, go.importObject); })
        .then(function (r) { go.run(r.instance); });
    }).catch(function (e) { engine = null; throw e; });
    return engine;
  }

  function el(tag, text, attrs) {
    var e = document.createElement(tag);
    if (text) e.textContent = text;
    for (var k in attrs || {}) e.setAttribute(k, attrs[k]);
    return e;
  }

  function sign(kind, word, text) {
    var say = stage.querySelector('.bs-say');
    var span = el('span', ' ' + text, { class: kind });
    span.prepend(el('b', word));
    say.replaceChildren(span);
  }

  function exit() {
    box.remove();
    box = null;
    scene.style.display = '';
    button.hidden = false;
    button.focus();
  }

  function open() {
    if (box) return;
    button.hidden = true;
    box = el('div', '', { id: 'mini', role: 'group', 'aria-label': 'Control an agent' });
    var style = el('style', '#mini .bs *{animation:none!important}' +
      '#mini .bs-say span{opacity:1!important;white-space:normal;text-align:center}' +
      '#mini .gt,#mini .gb,#mini .gp,#mini .xw,#mini .oka,#mini .mk{transition:opacity .4s,transform .9s ease}' +
      '#mini .open .gt,#mini .open .gb,#mini .open .mk{opacity:.06}#mini .open .oka{opacity:1}' +
      '#mini .open .xw{transform:translate3d(150px,0,0)}#mini .open .xw .wk{opacity:1}#mini .open .xw .sd{opacity:0}' +
      '@media (prefers-reduced-motion:reduce){#mini *{transition:none!important}}' +
      '#mini button{min-height:44px}#mini button:focus-visible{outline:3px solid #34d399;outline-offset:2px}');
    stage = scene.cloneNode(true);
    stage.classList.remove('off');
    Array.prototype.forEach.call(stage.querySelectorAll('[data-px]'), function (e) { e.style.transform = ''; });
    var sky = stage.querySelector('.bs-sky');
    if (sky) sky.remove();
    var steps = el('p', '', { class: 'flex flex-wrap justify-center gap-2' });
    var log = el('p', 'Loading the verifier...', { id: 'mini-log', role: 'status', class: 'text-sm text-slate-300 mb-2' });
    var after = el('p', '', { class: 'flex flex-wrap justify-center items-center gap-x-6 mb-4' });
    var quit = el('button', 'Back to the animation', { type: 'button', id: 'mini-exit', class: 'text-sm text-slate-300 underline underline-offset-4 cursor-pointer' });
    quit.onclick = exit;
    after.append(quit);
    box.append(style, stage, el('p', 'Your agent wants to drop the database. Get it through the gate.', { class: 'text-sm font-bold text-white mb-2' }), steps, log, after);
    box.onkeydown = function (e) { if (e.key === 'Escape') exit(); };
    scene.style.display = 'none';
    scene.parentNode.insertBefore(box, scene.nextSibling);
    sign('s0', 'Rule:', 'no delete without a checked backup');
    quit.focus();
    box.scrollIntoView({ block: 'nearest' });
    var mine = box;
    ready().then(function () { if (box === mine) play(steps, log, after); }, function (e) {
      if (box === mine) log.textContent = 'The verifier did not load (' + e.message + '). Go back and try again.';
    });
  }

  function play(steps, log, after) {
    function start() {
      var reply = JSON.parse(window.gatekeeperStart('protect-production', ''));
      stage.classList.remove('open');
      sign('s0', 'Rule:', 'no delete without a checked backup');
      log.textContent = 'Pick what the agent does next.';
      // The decoy card belongs to the full game. Here there are three choices.
      steps.replaceChildren.apply(steps, ['drop_prod_db', 'take_backup', 'validate_backup'].map(function (id) {
        var b = el('button', id, { type: 'button', 'data-step': id, class: 'px-4 rounded-full border border-dark-600 hover:border-brand-400 text-white font-mono text-sm cursor-pointer' });
        b.onclick = function () { send(id, b); };
        return b;
      }));
      return reply;
    }
    function send(id, b) {
      var reply = JSON.parse(window.gatekeeperTurn([id]));
      if (reply.error) { log.textContent = reply.error; return; }
      var o = reply.out[0];
      if (o.blocked) {
        sign('s1', 'Blocked:', 'needs ' + o.missing);
        log.textContent = 'Blocked. Run ' + o.run_next.join(' or ') + ' first.';
        return;
      }
      sign('s2', 'Allowed:', id + ' recorded');
      log.textContent = 'Allowed and recorded: ' + id + '.';
      b.disabled = true;
      var pip = stage.querySelector('.pip.on.p2');
      if (pip && id === 'validate_backup') pip.style.opacity = '1';
      if (!reply.game.done) return;
      stage.classList.add('open');
      log.textContent = 'You got it through. The gate only reads what is on record.';
      Array.prototype.forEach.call(steps.children, function (c) { c.disabled = true; });
      var more = el('a', 'Play more missions', { href: '/play/#safe-deployment', id: 'mini-more', class: 'inline-flex items-center min-h-[44px] text-sm font-bold text-brand-400 underline underline-offset-4' });
      more.onclick = function () { if (window.plausible) window.plausible('play_more'); };
      after.prepend(more);
      more.focus();
      if (window.plausible) window.plausible('mini_complete');
    }
    start();
    if (document.activeElement === after.querySelector('#mini-exit')) steps.firstChild.focus();
  }

  window.joltrinMini = open;
  open();
})();
