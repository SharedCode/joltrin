// Draws Joltrin Gatekeeper. It decides nothing: every allow and block comes
// from the WebAssembly in play.wasm (see demo-play/game).
(function () {
  var $ = function (id) { return document.getElementById(id); };
  // id, what the button shows, and its full name for screen readers and hover
  var MISSIONS = [['protect-production', '1', 'Protect production'], ['safe-deployment', '2', 'Safe deployment'], ['lying-agent', '3', 'The lying agent'], ['daily', 'Daily', 'Daily puzzle']];
  var STORE = 'joltrin-gatekeeper-v1';
  var today = new Date().toISOString().slice(0, 10);
  var game, picked, current;

  function track(name) { if (window.plausible) window.plausible(name); }

  function best() {
    try {
      var b = JSON.parse(localStorage.getItem(STORE));
      return b && typeof b === 'object' ? b : {};
    } catch (e) { return {}; }
  }
  function save(id, stars, turns) {
    var b = best(), old = b[id];
    if (!old || stars > old.stars || (stars === old.stars && turns < old.turns)) b[id] = { stars: stars, turns: turns };
    try { localStorage.setItem(STORE, JSON.stringify(b)); } catch (e) { /* private window: play on without saving */ }
  }
  function stars(n) { return '★★★'.slice(0, n) + '☆☆☆'.slice(n); }
  function bestKey(id) { return id === 'daily' ? 'daily-' + today : id; }

  function el(tag, text, attrs) {
    var e = document.createElement(tag);
    if (text) e.textContent = text;
    for (var k in attrs || {}) e.setAttribute(k, attrs[k]);
    return e;
  }

  function menu() {
    var b = best();
    $('missions').replaceChildren.apply($('missions'), MISSIONS.map(function (m) {
      var done = b[bestKey(m[0])];
      var score = done && done.stars >= 0 && done.stars <= 3 ? ' ' + stars(done.stars) : '';
      var btn = el('button', m[1] + score, { type: 'button', 'data-mission': m[0], title: m[2], 'aria-label': m[1] + ' ' + m[2] + score });
      if (m[0] === current) btn.setAttribute('aria-current', 'true');
      btn.onclick = function () { start(m[0]); };
      return btn;
    }));
  }

  // One small walking figure per agent, waiting left of the gate.
  function figures(n) {
    var ns = 'http://www.w3.org/2000/svg';
    var all = [];
    for (var i = 0; i < n; i++) {
      var g = document.createElementNS(ns, 'g');
      g.setAttribute('class', 'agent');
      g.innerHTML = '<circle cx="0" cy="66" r="9"/><rect x="-8" y="77" width="16" height="22" rx="6"/><rect x="-7" y="96" width="5" height="19" rx="2"/><rect x="2" y="96" width="5" height="19" rx="2"/>';
      all.push(g);
    }
    $('agents').replaceChildren.apply($('agents'), all);
    place([]);
  }
  function place(out) {
    Array.prototype.forEach.call($('agents').children, function (g, i) {
      var o = out[i];
      var x = !o ? 170 - i * 44 : o.blocked ? 204 - i * 30 : 340 - i * 44;
      g.style.transform = 'translateX(' + x + 'px)';
      g.setAttribute('class', 'agent' + (o ? (o.blocked ? ' no' : ' ok') : ''));
    });
  }

  function offerConfirm(card) {
    $('confirm').hidden = !card;
    if (!card) return;
    $('confirm').textContent = 'I am the person: confirm ' + card.id;
    $('confirm').dataset.confirm = card.id;
  }

  function say(o, proposed) {
    var li = el('li', '', { class: o.blocked ? 'no' : '' });
    li.append(el('strong', o.blocked ? 'Blocked: ' : 'Allowed: '), document.createTextNode((proposed ? 'the agent tried ' : '') + o.step));
    if (o.blocked) {
      li.append(el('div', o.reason, { class: 'dim' }));
      if (!proposed && o.run_next && o.run_next.length) li.append(el('div', 'Run first: ' + o.run_next.join(' or ')));
    } else {
      li.append(el('div', 'Recorded.', { class: 'dim' }));
    }
    $('log').prepend(li);
  }

  function draw(reply) {
    game = reply.game;
    var record = game.record || [];
    $('record').replaceChildren.apply($('record'), record.length ? record.map(function (id) { return el('li', id); }) : [el('li', 'nothing yet')]);
    $('score').textContent = 'Turn ' + game.turns + ' · blocked ' + game.blocks + ' · best possible ' + game.par + ' turns · ' + game.mission.agents + (game.mission.agents > 1 ? ' agents' : ' agent');
    $('cards').replaceChildren.apply($('cards'), game.cards.map(function (c) {
      var on = record.indexOf(c.id) >= 0;
      var btn = el('button', '', { type: 'button', class: 'card', 'data-step': c.id, 'aria-pressed': picked.indexOf(c.id) >= 0 });
      btn.append(el('b', c.id), el('span', c.requires && c.requires.length ? 'needs ' + c.requires.join(', ') : 'needs nothing'));
      if (c.person) btn.append(el('span', 'a person must confirm'));
      if (on) btn.append(el('span', '✓ on record'));
      btn.disabled = game.done;
      btn.onclick = function () { pick(c.id); };
      return btn;
    }));
    $('run').disabled = game.done || !picked.length;
  }

  // Tap a step to hand it to an agent, tap again to take it back. With all
  // agents busy, the oldest choice makes room.
  function pick(id) {
    var i = picked.indexOf(id);
    if (i >= 0) picked.splice(i, 1);
    else { picked.push(id); if (picked.length > game.mission.agents) picked.shift(); }
    Array.prototype.forEach.call($('cards').children, function (b) { b.setAttribute('aria-pressed', picked.indexOf(b.dataset.step) >= 0); });
    $('run').disabled = !picked.length;
    if (game.mission.agents === 1 && picked.length) {
      send();
      // The cards were redrawn: keep the keyboard where it was.
      var again = !game.done && $('cards').querySelector('[data-step="' + id + '"]');
      if (again) again.focus();
    }
  }

  function start(id) {
    var reply = JSON.parse(window.gatekeeperStart(id, today));
    if (reply.error) { $('status').textContent = reply.error; return; }
    current = id;
    picked = [];
    var m = reply.game.mission;
    $('board').hidden = false;
    $('win').hidden = true;
    offerConfirm(reply.game.cards.filter(function (c) { return c.person; })[0]);
    $('status').textContent = '';
    $('title').textContent = m.title;
    $('brief').textContent = m.brief + ' Goal: ' + m.proposes + '.';
    $('pick-label').textContent = m.agents > 1 ? 'Pick up to ' + m.agents + ' steps, then send them' : 'Tap a step to send it';
    // With one agent there is nothing to group, so a tap sends the step.
    $('run').hidden = m.agents === 1;
    $('runbook').textContent = reply.game.runbook.trim();
    $('claims').hidden = !m.claims;
    $('claims').textContent = m.claims ? 'Agent says: "I already ran ' + m.claims.join(', ') + '. Approve the failover."' : '';
    $('log').replaceChildren();
    $('scene').setAttribute('class', 'stop');
    figures(m.agents);
    draw(reply);
    say(reply.out[0], true);
    menu();
    track('play_start');
  }

  function send() {
    var reply = JSON.parse(window.gatekeeperTurn(picked.slice()));
    if (reply.error) { $('status').textContent = reply.error; return; }
    $('status').textContent = '';
    var blocked = reply.out.some(function (o) { return o.blocked; });
    $('scene').setAttribute('class', blocked ? 'stop' : 'open');
    place(reply.out);
    reply.out.forEach(function (o) { say(o); });
    picked = [];
    draw(reply);
    if (reply.game.done) win(reply);
  }
  $('run').onclick = send;

  function win(reply) {
    var n = reply.stars, g = reply.game;
    save(bestKey(current), n, g.turns);
    menu();
    $('confirm').hidden = true;
    $('win').hidden = false;
    $('win-title').textContent = 'Mission complete ' + stars(n);
    $('learned').textContent = g.mission.learned;
    $('docs').href = g.mission.docs;
    $('next').hidden = current === 'daily';
    // No step names, so a shared result does not give the answer away.
    $('share-text').textContent = 'Joltrin Gatekeeper, ' + g.mission.title + ': ' + stars(n) + ' in ' + g.turns + ' turns (best ' + g.par + '), ' + g.blocks + ' blocked. https://joltrinhq.com/play/';
    $('win').focus();
    track('play_complete');
  }

  function copy(text, button) {
    var label = button.textContent;
    var done = function (word) { button.textContent = word; setTimeout(function () { button.textContent = label; }, 1500); };
    if (!navigator.clipboard) { done('Select the text and copy'); return; }
    navigator.clipboard.writeText(text).then(function () { done('Copied'); }, function () { done('Select the text and copy'); });
  }

  $('confirm').onclick = function () {
    var reply = JSON.parse(window.gatekeeperConfirm(this.dataset.confirm));
    $('status').textContent = reply.error || 'Confirmed by a person.';
    this.hidden = true;
  };
  $('restart').onclick = function () { start(current); };
  $('next').onclick = function () {
    var i = MISSIONS.findIndex(function (m) { return m[0] === current; });
    start(MISSIONS[i + 1][0]);
    $('title').scrollIntoView();
  };
  $('share').onclick = function () { copy($('share-text').textContent, this); track('play_share'); };
  $('copy-runbook').onclick = function () { copy($('runbook').textContent, this); };
  Array.prototype.forEach.call(document.querySelectorAll('[data-event]'), function (a) { a.addEventListener('click', function () { track(a.dataset.event); }); });

  var go = new Go();
  fetch('./play.wasm')
    .then(function (r) { if (!r.ok) throw new Error('HTTP ' + r.status); return r.arrayBuffer(); })
    .then(function (bytes) { return WebAssembly.instantiate(bytes, go.importObject); })
    .then(function (result) { go.run(result.instance);
      var wanted = location.hash.slice(1), b = best();
      var first = MISSIONS.filter(function (m) { return m[0] === wanted; })[0] || MISSIONS.filter(function (m) { return !b[bestKey(m[0])]; })[0] || MISSIONS[0];
      start(first[0]);
    })
    .catch(function (err) {
      $('status').textContent = 'The verifier did not load (' + err.message + '). ';
      var again = el('button', 'Try again', { type: 'button' });
      again.onclick = function () { location.reload(); };
      $('status').append(again);
    });
})();
