'use strict';

(function () {
  const TOKEN_KEY = 'slide-remote.token';
  const TIMER_KEY = 'slide-remote.timer';
  const PING_INTERVAL_MS = 2000;
  const ACTIVITY_TIMEOUT_MS = 5000;
  const RECONNECT_DELAY_MS = 1000;
  const NAV_COOLDOWN_MS = 300;
  const CLOSE_CODE_AUTH = 4001;
  const MSG_RESCAN_QR = 'PC の QR を読み直してください';

  const SlideTimer = window.SlideTimer;

  const statusDotEl = document.getElementById('status-dot');
  const statusTextEl = document.getElementById('status-text');
  const appNameEl = document.getElementById('app-name');
  const latencyEl = document.getElementById('latency');
  const timerEl = document.getElementById('timer');
  const pageCounterEl = document.getElementById('page-counter');
  const btnToggleTimer = document.getElementById('btn-toggle-timer');
  const btnResetTimer = document.getElementById('btn-reset-timer');
  const progressBarEl = document.getElementById('progress-bar');
  const slideTitleEl = document.getElementById('slide-title');
  const slideNoteEl = document.getElementById('slide-note');
  const btnPrev = document.getElementById('btn-prev');
  const btnNext = document.getElementById('btn-next');

  let token = '';
  let activeWS = null;
  let authenticated = false;
  let authFailed = false;
  let reconnectTimer = null;
  let pingTimer = null;
  let watchdogTimer = null;
  let lastActivity = 0;
  let pingSeq = 0;
  const pingSentAt = new Map();

  let currentPage = null;
  let currentTotal = 0;
  const lastNavClick = { next: 0, prev: 0 };

  let wakeLock = null;
  let timerState = loadTimerState();

  function safeStorageGet(key) {
    try {
      return window.localStorage.getItem(key);
    } catch (_) {
      return null;
    }
  }

  function safeStorageSet(key, value) {
    try {
      window.localStorage.setItem(key, value);
    } catch (_) {
      // ignore storage errors
    }
  }

  function loadTimerState() {
    const raw = safeStorageGet(TIMER_KEY);
    if (raw) {
      try {
        const parsed = JSON.parse(raw);
        if (
          parsed &&
          typeof parsed.running === 'boolean' &&
          typeof parsed.accumulated === 'number' &&
          (typeof parsed.startedAt === 'number' || parsed.startedAt === null)
        ) {
          return parsed;
        }
      } catch (_) {
        // fall through to create
      }
    }
    const created = SlideTimer.create(Date.now());
    safeStorageSet(TIMER_KEY, JSON.stringify(created));
    return created;
  }

  function saveTimerState(nextState) {
    timerState = nextState;
    safeStorageSet(TIMER_KEY, JSON.stringify(timerState));
    renderTimer();
  }

  function renderTimer() {
    const ms = SlideTimer.elapsed(timerState, Date.now());
    timerEl.textContent = SlideTimer.format(ms);
    btnToggleTimer.textContent = timerState.running ? '一時停止' : '再開';
  }

  function setStatus(text, kind) {
    statusTextEl.textContent = text;
    statusDotEl.classList.remove('is-connected', 'is-error');
    if (kind === 'connected') {
      statusDotEl.classList.add('is-connected');
    } else if (kind === 'error') {
      statusDotEl.classList.add('is-error');
    }
    const disabled = kind !== 'connected';
    btnPrev.classList.toggle('is-disabled', disabled);
    btnNext.classList.toggle('is-disabled', disabled);
  }

  function renderProgress(page, total) {
    const safeTotal = total > 0 ? total : 0;
    const safePage = Math.max(0, Math.min(page, safeTotal));
    progressBarEl.setAttribute('aria-valuemax', String(safeTotal));
    progressBarEl.setAttribute('aria-valuenow', String(safePage));

    if (currentTotal !== safeTotal) {
      currentTotal = safeTotal;
      while (progressBarEl.firstChild) {
        progressBarEl.removeChild(progressBarEl.firstChild);
      }
      for (let i = 0; i < safeTotal; i++) {
        const seg = document.createElement('div');
        seg.className = 'progress-seg';
        progressBarEl.appendChild(seg);
      }
    }

    const segs = progressBarEl.children;
    for (let i = 0; i < segs.length; i++) {
      segs[i].classList.toggle('is-done', i < safePage);
    }
  }

  function renderState(st) {
    if (!st) {
      return;
    }
    const pageChanged = currentPage !== st.page;
    currentPage = st.page;

    appNameEl.textContent = st.app || '';
    if (st.page === 0) {
      pageCounterEl.textContent = '- / -';
      slideTitleEl.textContent = '';
      slideNoteEl.textContent = 'スライドショーを開始してください';
      renderProgress(0, 0);
    } else {
      pageCounterEl.textContent = st.page + ' / ' + st.total;
      slideTitleEl.textContent = st.title || '';
      slideNoteEl.textContent = st.note || '';
      renderProgress(st.page, st.total);
    }

    if (pageChanged) {
      slideNoteEl.scrollTop = 0;
    }
  }

  function extractTokenFromHash() {
    const hash = window.location.hash || '';
    const match = /^#t=([^&]+)/.exec(hash);
    if (!match) {
      return '';
    }
    let decoded = match[1];
    try {
      decoded = decodeURIComponent(match[1]);
    } catch (_) {
      // keep raw token
    }
    try {
      window.history.replaceState(
        null,
        '',
        window.location.pathname + window.location.search
      );
    } catch (_) {
      // ignore history errors
    }
    return decoded;
  }

  function loadToken(fromHashOnly) {
    const hashToken = extractTokenFromHash();
    if (hashToken) {
      safeStorageSet(TOKEN_KEY, hashToken);
      return hashToken;
    }
    if (fromHashOnly) {
      return '';
    }
    return safeStorageGet(TOKEN_KEY) || '';
  }

  function clearReconnectTimer() {
    if (reconnectTimer !== null) {
      window.clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
  }

  function cleanupConnectionTimers() {
    if (pingTimer !== null) {
      window.clearInterval(pingTimer);
      pingTimer = null;
    }
    if (watchdogTimer !== null) {
      window.clearInterval(watchdogTimer);
      watchdogTimer = null;
    }
    pingSentAt.clear();
    authenticated = false;
  }

  function scheduleReconnect() {
    if (authFailed || !token || reconnectTimer !== null || activeWS !== null) {
      return;
    }
    reconnectTimer = window.setTimeout(function () {
      reconnectTimer = null;
      connect();
    }, RECONNECT_DELAY_MS);
  }

  function closeActiveWS() {
    const ws = activeWS;
    activeWS = null;
    cleanupConnectionTimers();
    if (ws) {
      try {
        ws.close();
      } catch (_) {
        // ignore
      }
    }
  }

  function dropAndReconnect() {
    closeActiveWS();
    latencyEl.textContent = '';
    setStatus('切断中（再接続します）', 'disconnected');
    scheduleReconnect();
  }

  function sendPing(ws) {
    if (ws !== activeWS || !authenticated || ws.readyState !== WebSocket.OPEN) {
      return;
    }
    pingSeq += 1;
    const id = pingSeq;
    pingSentAt.set(id, Date.now());
    if (pingSentAt.size > 20) {
      const oldestKey = pingSentAt.keys().next().value;
      pingSentAt.delete(oldestKey);
    }
    try {
      ws.send(JSON.stringify({ type: 'ping', id: id }));
    } catch (_) {
      dropAndReconnect();
    }
  }

  function startPingLoop(ws) {
    if (pingTimer !== null) {
      window.clearInterval(pingTimer);
    }
    sendPing(ws);
    pingTimer = window.setInterval(function () {
      sendPing(ws);
    }, PING_INTERVAL_MS);
  }

  function startWatchdog(ws) {
    if (watchdogTimer !== null) {
      window.clearInterval(watchdogTimer);
    }
    watchdogTimer = window.setInterval(function () {
      if (ws !== activeWS) {
        return;
      }
      if (Date.now() - lastActivity >= ACTIVITY_TIMEOUT_MS) {
        dropAndReconnect();
      }
    }, 500);
  }

  function connect() {
    if (authFailed || !token || activeWS !== null) {
      return;
    }
    clearReconnectTimer();

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = proto + '//' + window.location.host + '/ws';
    const ws = new WebSocket(wsUrl);
    activeWS = ws;
    authenticated = false;
    lastActivity = Date.now();
    setStatus('接続中...', 'connecting');
    startWatchdog(ws);

    ws.addEventListener('open', function () {
      if (ws !== activeWS) {
        return;
      }
      try {
        ws.send(JSON.stringify({ type: 'auth', token: token }));
      } catch (_) {
        dropAndReconnect();
      }
    });

    ws.addEventListener('message', function (ev) {
      if (ws !== activeWS) {
        return;
      }
      let msg;
      try {
        msg = JSON.parse(ev.data);
      } catch (_) {
        return;
      }
      if (!msg || typeof msg.type !== 'string') {
        return;
      }

      if (msg.type === 'state') {
        lastActivity = Date.now();
        if (!authenticated) {
          authenticated = true;
          startPingLoop(ws);
        }
        setStatus('接続中', 'connected');
        renderState(msg.state);
      } else if (msg.type === 'error') {
        setStatus('操作に失敗しました', 'connected');
      } else if (msg.type === 'pong') {
        lastActivity = Date.now();
        const sent = pingSentAt.get(msg.id);
        if (sent !== undefined) {
          const rtt = Math.max(0, Date.now() - sent);
          latencyEl.textContent = rtt + ' ms';
          pingSentAt.delete(msg.id);
        }
      }
    });

    ws.addEventListener('close', function (ev) {
      if (ws !== activeWS) {
        return;
      }
      activeWS = null;
      cleanupConnectionTimers();
      latencyEl.textContent = '';

      if (ev.code === CLOSE_CODE_AUTH) {
        authFailed = true;
        setStatus(MSG_RESCAN_QR, 'error');
        return;
      }

      setStatus('切断中（再接続します）', 'disconnected');
      scheduleReconnect();
    });

    ws.addEventListener('error', function () {
      // close イベント側で再接続を処理する
    });
  }

  function checkConnectionNow() {
    if (authFailed || !token) {
      return;
    }
    if (activeWS === null) {
      clearReconnectTimer();
      connect();
      return;
    }
    if (Date.now() - lastActivity >= ACTIVITY_TIMEOUT_MS) {
      dropAndReconnect();
      return;
    }
    if (authenticated && activeWS.readyState === WebSocket.OPEN) {
      sendPing(activeWS);
    }
  }

  function sendNav(type) {
    if (!authenticated || !activeWS || activeWS.readyState !== WebSocket.OPEN) {
      return;
    }
    const now = Date.now();
    if (now - lastNavClick[type] < NAV_COOLDOWN_MS) {
      return;
    }
    lastNavClick[type] = now;
    try {
      activeWS.send(JSON.stringify({ type: type }));
    } catch (_) {
      // 切断中は送り直さない
    }
  }

  function acquireWakeLock() {
    if (wakeLock !== null) {
      return;
    }
    if (!navigator.wakeLock || typeof navigator.wakeLock.request !== 'function') {
      return;
    }
    if (document.visibilityState !== 'visible') {
      return;
    }
    navigator.wakeLock
      .request('screen')
      .then(function (sentinel) {
        wakeLock = sentinel;
        sentinel.addEventListener('release', function () {
          if (wakeLock === sentinel) {
            wakeLock = null;
          }
        });
      })
      .catch(function () {
        // 非対応・非 HTTPS・権限拒否などは無視する
      });
  }

  btnToggleTimer.addEventListener('click', function () {
    const now = Date.now();
    if (timerState.running) {
      saveTimerState(SlideTimer.pause(timerState, now));
    } else {
      saveTimerState(SlideTimer.resume(timerState, now));
    }
  });

  btnResetTimer.addEventListener('click', function () {
    saveTimerState(SlideTimer.reset(timerState, Date.now()));
  });

  btnPrev.addEventListener('click', function () {
    sendNav('prev');
  });

  btnNext.addEventListener('click', function () {
    sendNav('next');
  });

  window.addEventListener('hashchange', function () {
    const nextToken = loadToken(true);
    if (!nextToken) {
      return;
    }
    token = nextToken;
    authFailed = false;
    clearReconnectTimer();
    closeActiveWS();
    latencyEl.textContent = '';
    connect();
  });

  document.addEventListener('visibilitychange', function () {
    if (document.visibilityState === 'visible') {
      renderTimer();
      checkConnectionNow();
      acquireWakeLock();
    }
  });

  window.addEventListener('pageshow', function () {
    renderTimer();
    checkConnectionNow();
    acquireWakeLock();
  });

  // iOS はページを開いただけでは画面ロック防止を許可しないことがあるので、操作時にも取り直す。
  document.addEventListener('click', acquireWakeLock);

  renderTimer();
  window.setInterval(renderTimer, 200);
  acquireWakeLock();

  token = loadToken(false);
  if (!token) {
    setStatus(MSG_RESCAN_QR, 'error');
  } else {
    connect();
  }
})();
