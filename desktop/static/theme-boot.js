(() => {
  'use strict';
  const PREFIX = document.currentScript?.dataset.prefix || 'app';
  const storage = globalThis.localStorage;
  const read = (k) => { try { return storage?.getItem(`${PREFIX}-${k}`) ?? null; } catch { return null; } };
  const write = (k, v) => { try { storage?.setItem(`${PREFIX}-${k}`, v); } catch {} };
  const drop = (k) => { try { storage?.removeItem(`${PREFIX}-${k}`); } catch {} };
  const readJson = (k) => { try { const v = read(k); return v ? JSON.parse(v) : null; } catch { return null; } };

  const themes = new Set(['dark', 'light', 'system']);
  const palettes = new Set([
    'default', 'nord', 'dracula', 'catppuccin', 'solarized',
    'gruvbox', 'tokyonight', 'onedark', 'github', 'rosepine',
    'kanagawa', 'everforest', 'flexoki', 'ayu', 'monokai', 'paper',
    'contrast', 'colorblind',
  ]);
  const accents = new Set(['neutral', 'blue', 'emerald', 'violet', 'amber', 'rose', 'teal']);
  const fonts = new Set(['default', 'system', 'modern', 'serif', 'rounded', 'mono', 'legible']);
  const densities = new Set(['comfortable', 'compact']);
  const motions = new Set(['full', 'snappy', 'off']);
  const textScales = new Set([100, 112, 125]);

  const query = (q) => { try { return globalThis.matchMedia?.(q); } catch { return undefined; } };
  const lightQuery = query('(prefers-color-scheme: light)');
  const moreContrast = query('(prefers-contrast: more)');
  const lessTransparency = query('(prefers-reduced-transparency: reduce)');
  const reducedMotion = query('(prefers-reduced-motion: reduce)');
  const schemeOf = (theme) => (theme === 'system' ? (lightQuery?.matches ? 'light' : 'dark') : theme);

  const state = {
    theme: 'dark',
    palette: 'default',
    accent: 'neutral',
    font: 'default',
    density: 'comfortable',
    motion: 'full',
    scale: 100,
    solid: false,
    underline: false,
  };
  const listeners = new Set();

  function getState() {
    const high = state.palette === 'contrast' || (state.palette === 'default' && Boolean(moreContrast?.matches));
    return Object.freeze({
      theme: state.theme,
      palette: state.palette,
      scheme: schemeOf(state.theme),
      accent: state.accent,
      font: state.font,
      density: state.density,
      motion: state.motion,
      textScale: state.scale,
      reduceTransparency: state.solid,
      underlineLinks: state.underline,
      contrast: high ? 'high' : 'normal',
      solid: state.solid || high || Boolean(lessTransparency?.matches),
    });
  }

  function syncThemeColor() {
    if (typeof document === 'undefined' || !document.head || typeof getComputedStyle !== 'function') return;
    const bg = getComputedStyle(document.documentElement).getPropertyValue('--canvas').trim();
    if (!bg) return;
    let meta = document.head.querySelector('meta[name="theme-color"][data-ui-managed]');
    if (!meta) {
      meta = document.createElement('meta');
      meta.name = 'theme-color';
      meta.setAttribute('data-ui-managed', 'true');
      document.head.appendChild(meta);
    }
    meta.content = bg;
  }

  function emit() {
    const snapshot = getState();
    for (const fn of listeners) { try { fn(snapshot); } catch {} }
    if (typeof globalThis.dispatchEvent === 'function' && typeof CustomEvent === 'function') {
      globalThis.dispatchEvent(new CustomEvent('ui:theme-change', { detail: snapshot }));
    }
  }

  function paint() {
    const root = document.documentElement;
    const high = state.palette === 'contrast' || (state.palette === 'default' && Boolean(moreContrast?.matches));
    const put = (name, on, value = 'true') => { if (on) root.dataset[name] = value; else delete root.dataset[name]; };
    put('contrast', high, 'high');
    put('solid', state.solid || high || Boolean(lessTransparency?.matches));
    put('underline', state.underline || high);
    put('textScale', state.scale !== 100, String(state.scale));
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(syncThemeColor);
  }

  function apply(theme, palette, options = {}) {
    const selected = themes.has(theme) ? theme : 'dark';
    const chosen = palettes.has(palette) ? palette : 'default';
    const root = document.documentElement;
    const prevTheme = root.dataset.theme;
    const prevPalette = root.dataset.palette;
    const changed = Boolean((prevTheme && prevTheme !== selected) || (prevPalette && prevPalette !== chosen));

    const commit = () => {
      state.theme = selected;
      state.palette = chosen;
      root.dataset.theme = selected;
      root.dataset.palette = chosen;
      root.dataset.scheme = schemeOf(selected);
      paint();
      write('theme', selected);
      write('palette', chosen);
      emit();
    };

    if (changed && options.transition === true && typeof document.startViewTransition === 'function' && !reducedMotion?.matches) {
      document.startViewTransition(commit);
      return;
    }

    if (changed && typeof requestAnimationFrame === 'function') {
      root.classList.add('theme-switching');
      requestAnimationFrame(() => requestAnimationFrame(() => root.classList.remove('theme-switching')));
    }
    commit();
  }

  function accent(value) {
    const selected = accents.has(value) ? value : 'neutral';
    state.accent = selected;
    if (selected === 'neutral') {
      delete document.documentElement.dataset.accent;
      drop('accent');
    } else {
      document.documentElement.dataset.accent = selected;
      write('accent', selected);
    }
    emit();
  }

  function font(value) {
    const selected = fonts.has(value) ? value : 'default';
    state.font = selected;
    if (selected === 'default') {
      delete document.documentElement.dataset.font;
      drop('font');
    } else {
      document.documentElement.dataset.font = selected;
      write('font', selected);
    }
    emit();
  }

  function density(value) {
    const selected = densities.has(value) ? value : 'comfortable';
    state.density = selected;
    if (selected === 'comfortable') {
      delete document.documentElement.dataset.density;
      drop('density');
    } else {
      document.documentElement.dataset.density = selected;
      write('density', selected);
    }
    emit();
  }

  function motion(value) {
    const selected = motions.has(value) ? value : 'full';
    state.motion = selected;
    if (selected === 'full') {
      delete document.documentElement.dataset.motion;
      drop('motion');
    } else {
      document.documentElement.dataset.motion = selected;
      write('motion', selected);
    }
    emit();
  }

  function access(settings = {}) {
    state.scale = textScales.has(settings.textScale) ? settings.textScale : 100;
    state.solid = settings.reduceTransparency === true;
    state.underline = settings.underlineLinks === true;
    paint();
    if (state.scale === 100 && !state.solid && !state.underline) drop('access');
    else write('access', JSON.stringify([state.scale, state.solid, state.underline]));
    emit();
  }

  function dress(settings = {}) {
    apply(settings.theme, settings.palette, settings);
    if ('accent' in settings) accent(settings.accent);
    if ('font' in settings) font(settings.font);
    if ('density' in settings) density(settings.density);
    if ('motion' in settings) motion(settings.motion);
    access(settings);
  }

  function subscribe(fn) {
    if (typeof fn !== 'function') return () => {};
    listeners.add(fn);
    return () => { listeners.delete(fn); };
  }

  lightQuery?.addEventListener?.('change', () => {
    if (state.theme === 'system') {
      document.documentElement.dataset.scheme = schemeOf('system');
      syncThemeColor();
      emit();
    }
  });
  for (const media of [moreContrast, lessTransparency]) {
    media?.addEventListener?.('change', () => { paint(); emit(); });
  }

  const cachedAccess = readJson('access');
  globalThis.UITheme = Object.freeze({
    apply, accent, font, density, motion, access, dress, getState, subscribe,
    palettes: Object.freeze([...palettes]),
    accents: Object.freeze([...accents]),
    fonts: Object.freeze([...fonts]),
    densities: Object.freeze([...densities]),
    motions: Object.freeze([...motions]),
  });

  access(Array.isArray(cachedAccess) ? { textScale: cachedAccess[0], reduceTransparency: cachedAccess[1], underlineLinks: cachedAccess[2] } : {});
  font(read('font'));
  accent(read('accent'));
  density(read('density'));
  motion(read('motion'));
  apply(read('theme'), read('palette'));
})();
