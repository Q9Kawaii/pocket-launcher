(function () {
  'use strict';
  var state = null;
  var buttons = [];
  var saveTimer = null;
  var $ = function (id) { return document.getElementById(id); };

  function api(path, body) {
    var opts = body === undefined ? {} : {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body)
    };
    return fetch(path, opts).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (j) {
        if (!r.ok) throw new Error(j.error || ('HTTP ' + r.status));
        return j;
      });
    });
  }

  function showError(msg) { $('error').textContent = msg || ''; }

  function setStatus(s, paused) {
    var el = $('status');
    var text = { connected: 'Connected to relay', connecting: 'Connecting...', paused: 'Paused', offline: 'Offline' }[s] || s;
    el.textContent = text;
    el.className = 'pill ' + s;
    $('pause').checked = !!paused;
  }

  function applyState(s, keepButtons) {
    state = s;
    setStatus(s.status, s.paused);
    $('version').textContent = /^v/i.test(s.version) ? s.version : 'v' + s.version;
    $('repo').href = s.repoURL;
    if (!keepButtons) { buttons = s.buttons; render(); }
  }

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  function save() {
    $('saved').textContent = 'Saving...';
    clearTimeout(saveTimer);
    saveTimer = setTimeout(function () {
      var payload = buttons.map(function (b) {
        return { id: b.id, label: b.label, icon: b.icon, enabled: b.enabled, action: b.action, double: b.double };
      });
      api('/api/buttons', { buttons: payload }).then(function (s) {
        showError('');
        $('saved').textContent = 'Saved';
        applyState(s, true);
      }).catch(function (e) {
        $('saved').textContent = '';
        showError(e.message);
      });
    }, 250);
  }

  function move(i, d) {
    var j = i + d;
    if (j < 0 || j >= buttons.length) return;
    var t = buttons[i]; buttons[i] = buttons[j]; buttons[j] = t;
    render(); save();
  }

  function browse(b) {
    return api('/api/browse', {}).then(function (r) {
      if (!r.path) return false;
      var base = r.path.split('\\').pop().toLowerCase();
      var args = (b.id === 'discord' && base === 'update.exe') ? ['--processStart', 'Discord.exe'] : [];
      b.action = { type: 'program', target: r.path, args: args };
      b.enabled = true;
      return true;
    });
  }

  function render() {
    var list = $('list');
    list.textContent = '';
    buttons.forEach(function (b, i) {
      var row = el('div', 'btn' + (b.enabled ? '' : ' off'));
      row.appendChild(el('div', 'badge', (b.label || '?').charAt(0)));
      var main = el('div', 'main');

      var top = el('div', 'row');
      var label = el('input', 'label');
      label.maxLength = 24;
      label.value = b.label;
      label.setAttribute('aria-label', 'Label');
      label.addEventListener('change', function () {
        b.label = label.value.trim() || b.label;
        label.value = b.label;
        save();
      });
      top.appendChild(label);

      var sw = el('label', 'switch');
      var cb = el('input'); cb.type = 'checkbox'; cb.checked = b.enabled;
      cb.disabled = !b.action.target;
      cb.addEventListener('change', function () { b.enabled = cb.checked; render(); save(); });
      sw.appendChild(cb); sw.appendChild(el('span')); sw.appendChild(document.createTextNode(' Enabled'));
      top.appendChild(sw);
      main.appendChild(top);

      var missing = !b.action.target;
      var t = el('div', 'target' + (missing ? ' missing' : ''),
        missing ? 'Not found \u2014 click Browse' : b.action.target);
      main.appendChild(t);

      var ctl = el('div', 'row');
      if (b.action.type === 'program') {
        var br = el('button', '', 'Browse\u2026');
        br.addEventListener('click', function () {
          showError('');
          br.disabled = true;
          browse(b).then(function (changed) { render(); if (changed) save(); })
            .catch(function (e) { showError(e.message); })
            .then(function () { br.disabled = false; });
        });
        ctl.appendChild(br);
      }
      var dl = el('label', 'hint', 'Double-tap: ');
      var sel = el('select');
      [['', 'None'], ['close_tab', 'Close current browser tab']].forEach(function (o) {
        var op = el('option', '', o[1]); op.value = o[0]; sel.appendChild(op);
      });
      sel.value = b.double ? 'close_tab' : '';
      sel.addEventListener('change', function () {
        b.double = sel.value ? { type: 'close_tab' } : null;
        save();
      });
      dl.appendChild(sel);
      ctl.appendChild(dl);

      var up = el('button', '', '\u2191'); up.title = 'Move up'; up.disabled = i === 0;
      up.addEventListener('click', function () { move(i, -1); });
      var dn = el('button', '', '\u2193'); dn.title = 'Move down'; dn.disabled = i === buttons.length - 1;
      dn.addEventListener('click', function () { move(i, 1); });
      ctl.appendChild(up); ctl.appendChild(dn);
      if (b.custom) {
        var del = el('button', 'danger', 'Delete');
        del.addEventListener('click', function () { buttons.splice(i, 1); render(); save(); });
        ctl.appendChild(del);
      }
      main.appendChild(ctl);
      row.appendChild(main);
      list.appendChild(row);
    });
    if (!buttons.length) list.appendChild(el('p', 'hint', 'No buttons yet.'));
  }

  function newId() {
    var id;
    do { id = 'c' + Math.random().toString(36).slice(2, 8); } while (buttons.some(function (b) { return b.id === id; }) || !/^[a-z0-9_-]{1,24}$/.test(id));
    return id;
  }

  function addButton(b) {
    if (buttons.length >= 24) { showError('At most 24 buttons.'); return; }
    b.id = newId(); b.enabled = true; b.double = null; b.custom = true;
    buttons.push(b); render(); save();
  }

  $('add-program').addEventListener('click', function () {
    showError('');
    var b = { label: 'Program', icon: 'app', action: { type: 'program', target: '', args: [] } };
    browse(b).then(function (ok) {
      if (!ok) return;
      var name = b.action.target.split('\\').pop().replace(/\.[^.]*$/, '');
      b.label = name.slice(0, 24) || 'Program';
      addButton(b);
    }).catch(function (e) { showError(e.message); });
  });

  $('add-site').addEventListener('click', function () {
    $('addform').classList.remove('hidden');
    $('addbar').classList.add('hidden');
    $('add-url').focus();
  });
  function closeForm() {
    $('addform').classList.add('hidden');
    $('addbar').classList.remove('hidden');
    $('add-url').value = ''; $('add-label').value = '';
  }
  $('add-cancel').addEventListener('click', closeForm);
  $('addform').addEventListener('submit', function (e) {
    e.preventDefault();
    var url = $('add-url').value.trim();
    if (!/^https?:\/\//i.test(url)) { showError('Enter a full URL starting with http:// or https://'); return; }
    var label = $('add-label').value.trim();
    if (!label) { try { label = new URL(url).hostname.replace(/^www\./, ''); } catch (x) { label = 'Website'; } }
    showError('');
    addButton({ label: label.slice(0, 24), icon: 'web', action: { type: 'url', target: url } });
    closeForm();
  });

  $('copy').addEventListener('click', function () {
    var done = function () { $('copy').textContent = 'Copied'; setTimeout(function () { $('copy').textContent = 'Copy link'; }, 1500); };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(state.link).then(done, function () { showError('Could not copy.'); });
    }
  });

  $('unpair').addEventListener('click', function () {
    if (!confirm('Unpair all phones? Every paired phone stops working until it scans the new QR code.')) return;
    api('/api/unpair', {}).then(function (s) { applyState(s, true); $('qr').src = '/api/qr?' + Date.now(); })
      .catch(function (e) { showError(e.message); });
  });

  $('pause').addEventListener('change', function () {
    api('/api/pause', { paused: $('pause').checked }).then(function (s) { applyState(s, true); })
      .catch(function (e) { showError(e.message); });
  });

  function poll() {
    api('/api/state').then(function (s) { applyState(s, true); }).catch(function () { setStatus('offline', false); });
  }

  api('/api/state').then(function (s) { applyState(s, false); $('qr').src = '/api/qr'; })
    .catch(function (e) { showError(e.message); });
  setInterval(poll, 3000);
})();
