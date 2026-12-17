'use strict';

(function (root) {
  function normalizeSettings(raw) {
    const defaults = { target: 0, font: 21, dark: false };
    if (!raw || typeof raw !== 'object') {
      return defaults;
    }

    let target = 0;
    if (Number.isInteger(raw.target)) {
      target = Math.max(0, Math.min(180, raw.target));
    }

    let font = 21;
    if (Number.isInteger(raw.font)) {
      const clamped = Math.max(17, Math.min(33, raw.font));
      if ((clamped - 17) % 2 === 0) {
        font = clamped;
      }
    }

    const dark = raw.dark === true;

    return { target: target, font: font, dark: dark };
  }

  function detectSwipe(start, end, left, right) {
    if (!start || !end) {
      return null;
    }
    if (
      !Number.isFinite(start.x) ||
      !Number.isFinite(start.y) ||
      !Number.isFinite(start.t) ||
      !Number.isFinite(end.x) ||
      !Number.isFinite(end.y) ||
      !Number.isFinite(end.t) ||
      !Number.isFinite(left) ||
      !Number.isFinite(right)
    ) {
      return null;
    }
    if (start.x < left + 24 || start.x > right - 24) {
      return null;
    }
    const dt = end.t - start.t;
    if (dt < 0 || dt >= 800) {
      return null;
    }
    const dx = end.x - start.x;
    const dy = end.y - start.y;
    if (Math.abs(dx) < 60) {
      return null;
    }
    if (Math.abs(dy) > Math.abs(dx) * Math.tan(Math.PI / 6)) {
      return null;
    }
    return dx < 0 ? 'next' : 'prev';
  }

  function edgeMessage(dir, page, total) {
    if (dir === 'prev' && page === 1) {
      return '最初のスライドです';
    }
    if (dir === 'next' && total > 0 && page === total) {
      return '最後のスライドです';
    }
    return '';
  }

  function animationDirection(oldPage, newPage, navAt, now) {
    if (
      !Number.isFinite(oldPage) ||
      !Number.isFinite(newPage) ||
      !Number.isFinite(navAt) ||
      !Number.isFinite(now)
    ) {
      return null;
    }
    if (oldPage < 1 || newPage < 1 || oldPage === newPage) {
      return null;
    }
    if (navAt <= 0 || now < navAt || now - navAt > 1000) {
      return null;
    }
    return newPage > oldPage ? 'next' : 'prev';
  }

  function parseToken(text) {
    if (typeof text !== 'string') {
      return '';
    }
    let s = text.trim();
    const idx = s.indexOf('#t=');
    if (idx !== -1) {
      s = s.slice(idx + 3);
    }
    return /^[A-Za-z0-9_-]{32,200}$/.test(s) ? s : '';
  }

  function isLongTime(main) {
    return typeof main === 'string' && main.length >= 6;
  }

  // QR を読み取った直後に、ブラウザで開いているときだけホーム画面への案内を出す。
  function shouldShowOnboarding(s) {
    return Boolean(s.fromQR && !s.standalone && s.token && !s.authFailed && !s.dismissed);
  }

  const api = {
    shouldShowOnboarding: shouldShowOnboarding,
    normalizeSettings: normalizeSettings,
    detectSwipe: detectSwipe,
    edgeMessage: edgeMessage,
    animationDirection: animationDirection,
    parseToken: parseToken,
    isLongTime: isLongTime,
  };

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = api;
  }
  if (typeof root !== 'undefined') {
    root.SlideUI = api;
  }
})(typeof window !== 'undefined' ? window : undefined);
