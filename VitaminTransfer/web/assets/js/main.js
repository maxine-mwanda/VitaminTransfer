(function () {
  var $ = function (s, r) { return (r || document).querySelector(s); };
  var $$ = function (s, r) { return Array.prototype.slice.call((r || document).querySelectorAll(s)); };
  var reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  var api = document.body.getAttribute('data-api') || '';

  /* header + menu */
  var header = $('.site-header'), nav = $('#nav'), toggle = $('#menu-toggle');
  function onScroll() { header.classList.toggle('is-solid', window.scrollY > 40); }
  onScroll(); window.addEventListener('scroll', onScroll, { passive: true });
  toggle.addEventListener('click', function () {
    var open = nav.classList.toggle('is-open');
    toggle.setAttribute('aria-expanded', open);
    toggle.setAttribute('aria-label', open ? 'Close menu' : 'Open menu');
  });
  $$('#nav a').forEach(function (a) { a.addEventListener('click', function () { nav.classList.remove('is-open'); toggle.setAttribute('aria-expanded', 'false'); }); });

  /* carousel */
  $$('[data-carousel]').forEach(function (c) {
    var slides = $$('.slide', c), dotsBox = $('[data-carousel-dots]'), btn = $('[data-carousel-toggle]');
    var i = 0, timer = null, playing = !reduce;
    var dots = slides.map(function (_, n) {
      var b = document.createElement('button'); b.type = 'button'; b.setAttribute('aria-label', 'Show slide ' + (n + 1));
      b.addEventListener('click', function () { go(n); }); dotsBox.appendChild(b); return b;
    });
    function go(n) {
      i = (n + slides.length) % slides.length;
      slides.forEach(function (s, k) { s.classList.toggle('is-active', k === i); });
      dots.forEach(function (d, k) { d.setAttribute('aria-current', k === i); });
    }
    function start() { stop(); timer = setInterval(function () { go(i + 1); }, 5500); }
    function stop() { if (timer) clearInterval(timer); timer = null; }
    function sync() {
      btn.setAttribute('aria-label', playing ? 'Pause slideshow' : 'Play slideshow');
      btn.innerHTML = playing
        ? '<svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor" aria-hidden="true"><path d="M7 5h3.5v14H7zM13.5 5H17v14h-3.5z"/></svg>'
        : '<svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor" aria-hidden="true"><path d="M8 5v14l11-7z"/></svg>';
    }
    btn.addEventListener('click', function () { playing = !playing; playing ? start() : stop(); sync(); });
    c.addEventListener('focusin', stop); c.addEventListener('focusout', function () { if (playing) start(); });
    go(0); sync(); if (playing) start();
  });

  /* animated counters */
  function fmt(n, d) { return n.toLocaleString('en-KE', { minimumFractionDigits: d, maximumFractionDigits: d }); }
  var counters = $$('[data-count]');
  function run(el) {
    var end = parseFloat(el.dataset.count), d = parseInt(el.dataset.decimals || '0', 10);
    var pre = el.dataset.prefix || '', suf = el.dataset.suffix || '';
    if (reduce) { el.textContent = pre + fmt(end, d) + suf; return; }
    var t0 = null;
    (function step(t) {
      t0 = t0 || t; var p = Math.min((t - t0) / 1400, 1), e = 1 - Math.pow(1 - p, 3);
      el.textContent = pre + fmt(end * e, d) + suf; if (p < 1) requestAnimationFrame(step);
    })(performance.now());
  }
  if ('IntersectionObserver' in window) {
    var io = new IntersectionObserver(function (es) { es.forEach(function (e) { if (e.isIntersecting) { run(e.target); io.unobserve(e.target); } }); }, { threshold: .4 });
    counters.forEach(function (c) { io.observe(c); });
  } else { counters.forEach(run); }

  /* map */
  $$('[data-kmap]').forEach(function (m) {
    var card = $('[data-kmap-card]', m);
    function show(p) {
      var role = p.dataset.role === 'source' ? 'Supplies fruit (farmers)' : 'Receives fruit (schools)';
      card.innerHTML = '';
      var s = document.createElement('strong'); s.textContent = p.dataset.name + ': ' + role;
      var t = document.createElement('span'); t.textContent = p.dataset.note || '';
      card.appendChild(s); card.appendChild(t);
    }
    $$('.county[data-name]', m).forEach(function (p) {
      ['mouseenter', 'focus', 'click'].forEach(function (ev) { p.addEventListener(ev, function () { show(p); }); });
    });
  });

  /* search */
  var sBox = $('#search'), sIn = $('#search-input'), sOut = $('#search-results'), sData = null;
  function openS() { sBox.hidden = false; sIn.focus(); if (!sData) fetch('/index.json').then(function (r) { return r.json(); }).then(function (d) { sData = d; }); }
  function closeS() { sBox.hidden = true; }
  $('#search-open').addEventListener('click', openS); $('#search-close').addEventListener('click', closeS);
  sBox.addEventListener('click', function (e) { if (e.target === sBox) closeS(); });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeS(); });
  sIn.addEventListener('input', function () {
    var q = sIn.value.trim().toLowerCase(); sOut.innerHTML = ''; if (!q || !sData) return;
    sData.filter(function (p) { return (p.title + ' ' + p.text).toLowerCase().indexOf(q) > -1; }).slice(0, 8).forEach(function (p) {
      var li = document.createElement('li'), a = document.createElement('a'), sm = document.createElement('small');
      a.href = p.url; a.textContent = p.title; sm.textContent = p.text || ''; a.appendChild(sm); li.appendChild(a); sOut.appendChild(li);
    });
    if (!sOut.children.length) { var li = document.createElement('li'); li.textContent = 'No results for "' + sIn.value + '".'; sOut.appendChild(li); }
  });

  /* donate form helpers */
  var give = $('[data-form="donate"]');
  if (give) {
    var presets = { KES: [1000, 4000, 10000], USD: [10, 30, 75] };
    var mp = $('[data-mpesa]', give), other = $('.other-amt', give);
    var setRadio = function (name, value) { var r = give.querySelector('input[name=' + name + '][value=' + value + ']'); if (r) r.checked = true; };
    var sync = function () {
      var cur = give.elements.currency.value;
      $$('[data-amounts] input[name=amount]', give).forEach(function (inp, n) {
        if (inp.value === 'other') return;
        inp.value = presets[cur][n];
        inp.nextElementSibling.querySelector('b').textContent = cur + ' ' + presets[cur][n].toLocaleString('en-US');
      });
      mp.hidden = give.elements.method.value !== 'mpesa';
    };
    give.addEventListener('change', function (e) {
      if (e.target.name === 'method') setRadio('currency', e.target.value === 'mpesa' ? 'KES' : 'USD');
      if (e.target.name === 'currency') setRadio('method', e.target.value === 'KES' ? 'mpesa' : 'card');
      if (e.target.name === 'amount') other.hidden = e.target.value !== 'other';
      sync();
    });
    sync();
  }

  /* forms */
  $$('form[data-form]').forEach(function (f) {
    var msg = $('.form-msg', f), kind = f.dataset.form;
    function say(t, ok) { msg.textContent = t; msg.className = 'form-msg ' + (ok ? 'ok' : 'err'); }
    f.addEventListener('submit', function (e) {
      e.preventDefault();
      var bad = $$('[required]', f).filter(function (x) { return !x.value.trim() || (x.type === 'email' && !/^\S+@\S+\.\S+$/.test(x.value)); });
      if (bad.length) { bad[0].focus(); return say('Please fill in the highlighted field: ' + (bad[0].labels && bad[0].labels[0] ? bad[0].labels[0].textContent : bad[0].name) + '.', false); }
      var data = {}; new FormData(f).forEach(function (v, k) { data[k] = v; });
      if (kind === 'donate') {
        var amt = data.amount === 'other' ? parseFloat(data.other) : parseFloat(data.amount);
        if (!(amt > 0)) return say('Enter an amount greater than zero.', false);
        if (data.method === 'mpesa' && !/^(\+?254|0)?[17]\d{8}$/.test((data.phone || '').replace(/\s/g, ''))) return say('Enter a valid Kenyan phone number, for example 0712 345 678.', false);
        data.amount = amt; delete data.other;
      }
      var btn = $('button[type=submit]', f); btn.disabled = true;
      fetch(api + '/api/' + kind, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) })
        .then(function (r) { return r.json().catch(function () { return {}; }).then(function (j) { return { ok: r.ok, j: j }; }); })
        .then(function (r) {
          if (!r.ok) throw new Error(r.j.error || 'Something went wrong. Please try again.');
          if (r.j.redirectUrl) { window.location.href = r.j.redirectUrl; return; }
          if (r.j.donationId) { say(r.j.message, true); return poll(r.j.donationId, 0); }
          say(r.j.message || 'Thank you.', true); f.reset();
        })
        .catch(function (err) { say(err.message || 'We could not reach the server. Please try again.', false); })
        .then(function () { btn.disabled = false; });
      function poll(id, n) {
        if (n > 30) { return say('We have not received confirmation yet. If money left your account, it will still reach us. You can also contact us.', false); }
        return new Promise(function (res) { setTimeout(res, 3000); })
          .then(function () { return fetch(api + '/api/donations/' + id + '/status'); })
          .then(function (r) { return r.json(); })
          .then(function (j) {
            if (j.status === 'paid') { window.location.href = '/donate/thanks/'; return; }
            if (j.status === 'failed' || j.status === 'cancelled') { return say(j.message || 'The payment was not completed. You have not been charged.', false); }
            return poll(id, n + 1);
          })
          .catch(function () { return poll(id, n + 1); });
      }
    });
  });
})();
