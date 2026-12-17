'use strict';

(function (root) {
  function create(now) {
    return {
      running: true,
      accumulated: 0,
      startedAt: now,
    };
  }

  function elapsed(state, now) {
    if (!state) {
      return 0;
    }
    const base = typeof state.accumulated === 'number' ? state.accumulated : 0;
    if (!state.running) {
      return Math.max(0, base);
    }
    const delta = typeof state.startedAt === 'number' ? Math.max(0, now - state.startedAt) : 0;
    return Math.max(0, base + delta);
  }

  function pause(state, now) {
    if (!state.running) {
      return {
        running: false,
        accumulated: state.accumulated,
        startedAt: null,
      };
    }
    return {
      running: false,
      accumulated: elapsed(state, now),
      startedAt: null,
    };
  }

  function resume(state, now) {
    if (state.running) {
      return {
        running: true,
        accumulated: state.accumulated,
        startedAt: state.startedAt,
      };
    }
    return {
      running: true,
      accumulated: state.accumulated,
      startedAt: now,
    };
  }

  function reset(state, now) {
    const isRunning = Boolean(state && state.running);
    return {
      running: isRunning,
      accumulated: 0,
      startedAt: isRunning ? now : null,
    };
  }

  function formatSec(totalSec) {
    const safeSec = Math.max(0, totalSec);
    const min = Math.floor(safeSec / 60);
    const sec = safeSec % 60;
    return String(min).padStart(2, '0') + ':' + String(sec).padStart(2, '0');
  }

  function format(ms) {
    return formatSec(Math.floor(Math.max(0, ms) / 1000));
  }

  function view(elapsedMs, targetMin) {
    const el = Math.floor(Math.max(0, elapsedMs) / 1000);
    if (!targetMin || targetMin <= 0) {
      return {
        label: '経過',
        main: formatSec(el),
        side: '',
        tone: '',
      };
    }
    const rem = targetMin * 60 - el;
    const over = rem < 0;
    const tone = rem <= 30 ? 'danger' : rem <= 60 ? 'warn' : '';
    return {
      label: over ? '超過' : '残り',
      main: over ? '+' + formatSec(-rem) : formatSec(rem),
      side: '経過 ' + formatSec(el),
      tone: tone,
    };
  }

  const api = {
    create: create,
    pause: pause,
    resume: resume,
    reset: reset,
    elapsed: elapsed,
    format: format,
    view: view,
  };

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = api;
  }
  if (typeof root !== 'undefined') {
    root.SlideTimer = api;
  }
})(typeof window !== 'undefined' ? window : undefined);
