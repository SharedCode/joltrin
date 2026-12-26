// The Get Joltrin button. A web page cannot run anything on your computer, so one
// click copies the install command for this system and shows where to paste it.
// Without JavaScript the button stays hidden and the commands are on the page.
(function () {
  var btn = document.getElementById('get-joltrin');
  var panel = document.getElementById('get-panel');
  var pre = document.getElementById('install-cmd');
  // Write into the <code> child when there is one, so the markup stays as it was.
  var cmd = pre && (pre.querySelector('code') || pre);
  var status = document.getElementById('get-status');
  if (!btn || !panel || !cmd || !status) return;

  var ua = navigator.userAgent;
  // An iPad says it is a Mac. It has a touch screen and Macs do not.
  var phone = /Android|iPhone|iPad|iPod/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1);
  var windows = /Windows/.test(ua);
  if (windows) {
    cmd.textContent = 'irm https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.ps1 | iex';
    var label = document.getElementById('install-label');
    if (label) label.textContent = 'Install in one line, no Go needed (Windows PowerShell)';
  }
  // The add-to-app buttons. Without JavaScript they stay as they are, for a Mac.
  var oneClick = document.getElementById('one-click');
  var note = document.getElementById('phone-note');
  if (oneClick && note) {
    if (phone) { oneClick.remove(); note.hidden = false; }
    else {
      var bundle = document.getElementById('add-claude');
      var system = windows ? 'win32' : /Linux|X11/.test(ua) ? 'linux' : 'darwin';
      bundle.href = bundle.href.replace('darwin', system);
      if (windows) oneClick.querySelectorAll('[data-unix]').forEach(function (el) { el.remove(); });
    }
  }
  var next = phone ? 'Joltrin runs on a computer. Paste this into a terminal there.'
    : windows ? 'Open PowerShell, paste, press Enter.'
    : 'Open Terminal, paste, press Enter.';

  function showPanel() { panel.hidden = false; btn.setAttribute('aria-expanded', 'true'); }
  function selected() {
    try {
      var r = document.createRange(); r.selectNodeContents(cmd);
      var sel = window.getSelection(); sel.removeAllRanges(); sel.addRange(r);
    } catch (e) {}
    status.textContent = 'The command is selected. Copy it, then: ' + next;
  }

  btn.hidden = false;
  if (location.hash !== '#get-joltrin') panel.hidden = true;
  else showPanel();
  addEventListener('hashchange', function () { if (location.hash === '#get-joltrin') showPanel(); });

  btn.addEventListener('click', function () {
    showPanel();
    try { window.plausible('get_joltrin'); } catch (e) {}
    if (!navigator.clipboard || !navigator.clipboard.writeText) { selected(); return; }
    navigator.clipboard.writeText(cmd.textContent.trim()).then(function () {
      status.textContent = 'Install command copied. ' + next;
    }, selected);
  });
})();
