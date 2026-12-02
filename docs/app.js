/* Dunhand: ask, quiet work, one line back. No trackers, no cookies, no storage. */
(() => {
  const d = document;
  const reduce = matchMedia('(prefers-reduced-motion: reduce)');
  const io = (el, fn, opts) => { if (!el || !('IntersectionObserver' in window)) return; new IntersectionObserver(fn, opts).observe(el); };

  /* ---------- hero loop ---------- */
  const stage = d.querySelector('[data-hero]');
  if (stage) {
    const askEl = stage.querySelector('[data-ask]');
    const mailEl = stage.querySelector('[data-mail]');
    const countEl = stage.querySelector('[data-count]');
    const btn = stage.querySelector('[data-pause]');
    const ASK = askEl.textContent, MAIL = mailEl.textContent;
    let userPaused = false, hover = false, focus = false, offscreen = false, running = false;
    const paused = () => userPaused || hover || focus || offscreen || d.hidden;
    const syncPaused = () => stage.classList.toggle('is-paused', paused());
    class Abort extends Error {}

    const wait = (ms) => new Promise((res, rej) => {
      let left = ms, last = performance.now();
      const tick = (t) => {
        if (reduce.matches) return rej(new Abort());
        const dt = t - last; last = t;
        if (!paused()) left -= dt;
        if (left <= 0) res(); else requestAnimationFrame(tick);
      };
      requestAnimationFrame(tick);
    });
    const set = (s) => { stage.dataset.state = s; };
    const type = async (el, text, ms) => { el.textContent = ''; for (const ch of text) { el.textContent += ch; await wait(ms); } };

    const final = () => { set('done'); askEl.textContent = ASK; mailEl.textContent = MAIL; countEl.textContent = '14'; stage.classList.remove('is-fading'); };

    async function loop() {
      if (running) return; running = true;
      try {
        while (true) {
          askEl.textContent = ''; mailEl.textContent = ''; countEl.textContent = '0';
          set('ask');
          await wait(1100);
          await type(askEl, ASK, 38);
          await wait(450);
          set('send'); await wait(220);
          set('work');
          await wait(520);
          await Promise.all([
            type(mailEl, MAIL, 40),
            (async () => { for (let i = 1; i <= 14; i++) { await wait(i < 3 ? 360 : 200); countEl.textContent = String(i); } })()
          ]);
          await wait(300);
          set('done');
          await wait(5600);
          stage.classList.add('is-fading');
          await wait(420);
          stage.classList.remove('is-fading');
        }
      } catch (e) { final(); }
      running = false;
    }

    btn.addEventListener('click', () => {
      userPaused = !userPaused;
      btn.setAttribute('aria-pressed', String(userPaused));
      btn.querySelector('span').textContent = userPaused ? 'Play' : 'Pause';
      btn.querySelector('use').setAttribute('href', userPaused ? '#i-play' : '#i-pause');
      syncPaused();
    });
    const live = stage.querySelector('.stage-live');
    live.addEventListener('pointerenter', (e) => { if (e.pointerType === 'mouse') { hover = true; syncPaused(); } });
    live.addEventListener('pointerleave', () => { hover = false; syncPaused(); });
    stage.addEventListener('focusin', (e) => { if (e.target !== btn) { focus = true; syncPaused(); } });
    stage.addEventListener('focusout', () => { focus = false; syncPaused(); });
    d.addEventListener('visibilitychange', syncPaused);
    io(stage, ([e]) => { offscreen = !e.isIntersecting; syncPaused(); }, { threshold: 0.15 });

    const start = () => { if (reduce.matches) { final(); btn.hidden = true; } else { btn.hidden = false; loop(); } };
    reduce.addEventListener('change', start);
    start();
  }

  /* ---------- step 2: quiet work only while visible ---------- */
  d.querySelectorAll('[data-in]').forEach((el) => io(el, ([e]) => el.classList.toggle('is-in', e.isIntersecting), { threshold: 0.3 }));

  /* ---------- versus: plays once in view, then rests ---------- */
  const vs = d.querySelector('[data-vs]');
  if (vs) {
    const shots = vs.querySelector('[data-shots]');
    let timer = 0;
    const play = () => {
      clearInterval(timer);
      vs.classList.remove('is-playing'); void vs.offsetWidth;
      if (reduce.matches) { shots.textContent = '24'; return; }
      vs.classList.add('is-playing');
      let n = 1; shots.textContent = '1';
      timer = setInterval(() => { n++; shots.textContent = String(n); if (n >= 24) clearInterval(timer); }, 230);
    };
    let played = false;
    io(vs, ([e]) => { if (e.isIntersecting && !played) { played = true; play(); } }, { threshold: 0.35 });
    const rb = d.querySelector('[data-replay]');
    if (rb) rb.addEventListener('click', play);
  }

  /* ---------- examples: tap an ask, see its line ---------- */
  const jobs = [...d.querySelectorAll('.job')];
  jobs.forEach((j) => j.addEventListener('click', () => {
    j.setAttribute('aria-pressed', String(j.getAttribute('aria-pressed') !== 'true'));
  }));
  if (jobs[0]) io(jobs[0], ([e], obs) => { if (e.isIntersecting) { obs.disconnect(); setTimeout(() => { if (jobs[0].getAttribute('aria-pressed') === 'false') jobs[0].setAttribute('aria-pressed', 'true'); }, 900); } }, { threshold: 0.8 });

  /* ---------- phone dock: shows between the hero and install ---------- */
  const dock = d.querySelector('[data-dock]');
  const hero = d.querySelector('.hero-actions');
  const inst = d.querySelector('#install');
  if (dock && hero && inst) {
    let heroGone = false, instIn = false;
    const link = dock.querySelector('a');
    const sync = () => {
      const on = heroGone && !instIn;
      dock.classList.toggle('is-shown', on);
      dock.inert = !on;
      link.tabIndex = on ? 0 : -1;
    };
    dock.inert = true;
    io(hero, ([e]) => { heroGone = !e.isIntersecting && e.boundingClientRect.top < 0; sync(); });
    io(inst, ([e]) => { instIn = e.isIntersecting; sync(); }, { threshold: 0 });
  }
})();
