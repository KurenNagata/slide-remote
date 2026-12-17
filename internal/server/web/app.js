'use strict';

(function () {
  const TOKEN_KEY = 'slide-remote.token';
  const TIMER_KEY = 'slide-remote.timer';
  const SETTINGS_KEY = 'slide-remote.settings';
  const PING_INTERVAL_MS = 2000;
  const ACTIVITY_TIMEOUT_MS = 5000;
  const RECONNECT_DELAY_MS = 1000;
  const NAV_COOLDOWN_MS = 300;
  const CLOSE_CODE_AUTH = 4001;
  const MSG_RESCAN_QR = 'PC の QR を読み直してください';
  const MSG_PASTE_TOKEN = '合言葉を貼り付けてください';
  const MSG_NOT_CONNECTED = '接続していません';

  const SlideTimer = window.SlideTimer;
  const SlideUI = window.SlideUI;

  const appEl = document.getElementById('app');
  const appMainEl = document.getElementById('app-main');
  const metaThemeColorEl = document.getElementById('meta-theme-color');
  const statusDotEl = document.getElementById('status-dot');
  const statusTextEl = document.getElementById('status-text');
  const appNameEl = document.getElementById('app-name');
  const latencyEl = document.getElementById('latency');
  const btnSettings = document.getElementById('btn-settings');
  const timerLabelEl = document.getElementById('timer-label');
  const timerEl = document.getElementById('timer');
  const timerSideEl = document.getElementById('timer-side');
  const pageCounterEl = document.getElementById('page-counter');
  const btnToggleTimer = document.getElementById('btn-toggle-timer');
  const btnResetTimer = document.getElementById('btn-reset-timer');
  const progressBarEl = document.getElementById('progress-bar');
  const swipeAreaEl = document.getElementById('swipe-area');
  const slideTitleEl = document.getElementById('slide-title');
  const slideNoteEl = document.getElementById('slide-note');
  const toastEl = document.getElementById('toast');
  const changedEl = document.getElementById('changed');
  let pendingNav = null;
  let changedTimer = null;
  const btnPrev = document.getElementById('btn-prev');
  const btnNext = document.getElementById('btn-next');

  const authOverlayEl = document.getElementById('auth-overlay');
  const authSafariEl = document.getElementById('auth-safari');
  const authStandaloneEl = document.getElementById('auth-standalone');
  const tokenInputEl = document.getElementById('token-input');
  const authErrorEl = document.getElementById('auth-error');
  const btnConnectToken = document.getElementById('btn-connect-token');

  const sheetBackdropEl = document.getElementById('sheet-backdrop');
  const settingsSheetEl = document.getElementById('settings-sheet');
  const btnCloseSettings = document.getElementById('btn-close-settings');
  const targetPresetsEl = document.getElementById('target-presets');
  const btnTargetDown = document.getElementById('btn-target-down');
  const btnTargetUp = document.getElementById('btn-target-up');
  const targetOutputEl = document.getElementById('target-output');
  const btnFontDown = document.getElementById('btn-font-down');
  const btnFontUp = document.getElementById('btn-font-up');
  const fontOutputEl = document.getElementById('font-output');
  const fontSampleEl = document.getElementById('font-sample');
  const themeButtonsEl = document.getElementById('theme-buttons');
  const copyTokenGroupEl = document.getElementById('copy-token-group');
  const btnCopyToken = document.getElementById('btn-copy-token');
  const copyTokenStatusEl = document.getElementById('copy-token-status');
  const onboardingEl = document.getElementById('onboarding');
  const btnOnboardCopy = document.getElementById('btn-onboard-copy');
  const onboardStatusEl = document.getElementById('onboard-status');
  const btnOnboardSkip = document.getElementById('btn-onboard-skip');
  let fromQR = false;
  let onboardingDismissed = false;

  let token = '';
  let activeWS = null;
  let authenticated = false;
  let authFailed = false;
  let authFromPaste = false;
  let connectionKind = 'connecting';
  let reconnectTimer = null;
  let pingTimer = null;
  let watchdogTimer = null;
  let lastActivity = 0;
  let pingSeq = 0;
  const pingSentAt = new Map();

  let currentPage = null;
  let currentTotal = 0;
  let lastNavSentAt = 0;
  const lastNavClick = { next: -Infinity, prev: -Infinity };
  let toastTimer = null;
  let swipeStart = null;

  let wakeLock = null;
  let timerState = loadTimerState();
  let settings = loadSettings();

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

  function safeStorageRemove(key) {
    try {
      window.localStorage.removeItem(key);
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

  function isStandalone() {
    return (
      window.navigator.standalone === true ||
      (typeof window.matchMedia === 'function' &&
        window.matchMedia('(display-mode: standalone)').matches)
    );
  }

  function loadSettings() {
    const raw = safeStorageGet(SETTINGS_KEY);
    if (!raw) {
      return SlideUI.normalizeSettings(null);
    }
    try {
      return SlideUI.normalizeSettings(JSON.parse(raw));
    } catch (_) {
      return SlideUI.normalizeSettings(null);
    }
  }

  function saveSettings(next) {
    settings = SlideUI.normalizeSettings(next);
    safeStorageSet(SETTINGS_KEY, JSON.stringify(settings));
    applySettings();
  }

  function applySettings() {
    document.documentElement.classList.toggle('dark', settings.dark);
    if (metaThemeColorEl) {
      metaThemeColorEl.setAttribute('content', settings.dark ? '#000000' : '#ffffff');
    }
    slideNoteEl.style.fontSize = settings.font + 'px';
    fontSampleEl.style.fontSize = settings.font + 'px';
    fontOutputEl.textContent = settings.font + ' px';
    targetOutputEl.textContent = settings.target ? settings.target + ' 分' : '設定なし';

    const presetBtns = targetPresetsEl.children;
    for (let i = 0; i < presetBtns.length; i++) {
      presetBtns[i].classList.toggle('on', Number(presetBtns[i].dataset.m) === settings.target);
    }
    const themeBtns = themeButtonsEl.children;
    for (let i = 0; i < themeBtns.length; i++) {
      themeBtns[i].classList.toggle('on', (themeBtns[i].dataset.d === '1') === settings.dark);
    }
    renderTimer();
  }

  function updateCopyTokenVisibility() {
    copyTokenGroupEl.hidden = isStandalone() || !token || authFailed;
  }

  function syncInert() {
    appMainEl.inert = isOverlayOpen();
  }

  function setSheetOpen(open) {
    if (open && (!authOverlayEl.hidden || !onboardingEl.hidden)) {
      return;
    }
    if (open) {
      updateCopyTokenVisibility();
      copyTokenStatusEl.textContent = '';
    }
    settingsSheetEl.hidden = !open;
    sheetBackdropEl.hidden = !open;
    syncInert();
  }

  function updateAuthOverlay() {
    const show = !token || authFailed;
    if (show) {
      setSheetOpen(false);
      const standalone = isStandalone();
      authSafariEl.hidden = standalone;
      authStandaloneEl.hidden = !standalone;
      authOverlayEl.classList.toggle('is-standalone', standalone);
    } else {
      tokenInputEl.value = '';
    }
    authOverlayEl.hidden = !show;
    const showOnboarding = SlideUI.shouldShowOnboarding({
      fromQR: fromQR,
      standalone: isStandalone(),
      token: token,
      authFailed: authFailed,
      dismissed: onboardingDismissed,
    });
    if (showOnboarding) {
      setSheetOpen(false);
    }
    onboardingEl.hidden = !showOnboarding;
    syncInert();
    updateCopyTokenVisibility();
  }

  function isOverlayOpen() {
    return !settingsSheetEl.hidden || !authOverlayEl.hidden || !onboardingEl.hidden;
  }

  function showToast(text) {
    toastEl.textContent = text;
    toastEl.classList.add('show');
    if (toastTimer !== null) {
      window.clearTimeout(toastTimer);
    }
    toastTimer = window.setTimeout(function () {
      toastEl.classList.remove('show');
      toastTimer = null;
    }, 700);
  }

  function showChanged(page, total) {
    // 表示中の通知はいったん上に戻し、新しい通知をあらためて下ろす。
    changedEl.classList.add('is-reset');
    changedEl.classList.remove('show');
    changedEl.textContent = '切り替わりました ✓ ' + page + ' / ' + total;
    void changedEl.offsetWidth;
    changedEl.classList.remove('is-reset');
    changedEl.classList.add('show');
    if (changedTimer !== null) {
      window.clearTimeout(changedTimer);
    }
    changedTimer = window.setTimeout(function () {
      changedEl.classList.remove('show');
      changedTimer = null;
    }, 1000);
  }

  // 失敗や切断の後は反映を確認できないので、待ちを捨てて表示も消す。
  function cancelChanged() {
    pendingNav = null;
    hideChanged();
  }

  function hideChanged() {
    if (changedTimer !== null) {
      window.clearTimeout(changedTimer);
      changedTimer = null;
    }
    changedEl.classList.remove('show');
  }

  function updateNavButtons() {
    const dimmed = connectionKind !== 'connected' || currentPage === 0;
    btnPrev.classList.toggle('is-disabled', dimmed);
    btnNext.classList.toggle('is-disabled', dimmed);
  }

  function renderTimer() {
    const ms = SlideTimer.elapsed(timerState, Date.now());
    const v = SlideTimer.view(ms, settings.target);
    timerLabelEl.textContent = v.label;
    timerLabelEl.className = 'main-label' + (v.tone ? ' ' + v.tone : '');
    timerEl.textContent = v.main;
    timerEl.className =
      'timer' +
      (v.tone ? ' ' + v.tone : '') +
      (SlideUI.isLongTime(v.main) ? ' is-long' : '');
    timerSideEl.textContent = v.side;
    btnToggleTimer.textContent = timerState.running ? '一時停止' : '再開';
  }

  function setStatus(text, kind) {
    connectionKind = kind;
    if (kind !== 'connected') {
      cancelChanged();
    }
    statusTextEl.textContent = text;
    statusDotEl.classList.remove('is-connected', 'is-error');
    if (kind === 'connected') {
      statusDotEl.classList.add('is-connected');
    } else if (kind === 'error') {
      statusDotEl.classList.add('is-error');
    }
    updateNavButtons();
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
    const oldPage = currentPage;
    const pageChanged = oldPage !== st.page;
    const animDir = SlideUI.animationDirection(oldPage, st.page, lastNavSentAt, performance.now());
    currentPage = st.page;

    const change = SlideUI.confirmChange(pendingNav, oldPage, st.page, performance.now());
    pendingNav = change.pending;
    if (change.confirmed) {
      showChanged(st.page, st.total);
    } else if (pageChanged) {
      // 表示中のページ番号が古くなるので消す。
      hideChanged();
    }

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

    updateNavButtons();

    if (pageChanged) {
      slideNoteEl.scrollTop = 0;
    }

    if (animDir) {
      const cls = animDir === 'next' ? 'in-next' : 'in-prev';
      const animTargets = [slideTitleEl, slideNoteEl];
      for (let i = 0; i < animTargets.length; i++) {
        animTargets[i].classList.remove('in-next', 'in-prev');
        void animTargets[i].offsetWidth;
        animTargets[i].classList.add(cls);
      }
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

  // QR を読み直したら合言葉が変わりうるので、コピー済みの表示を戻す。
  function resetOnboarding() {
    btnOnboardCopy.textContent = '合言葉をコピー';
    onboardStatusEl.textContent = '';
    onboardingEl.scrollTop = 0;
  }

  function loadToken(fromHashOnly) {
    const hashToken = extractTokenFromHash();
    if (hashToken) {
      fromQR = true;
      onboardingDismissed = false;
      resetOnboarding();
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
    cancelChanged();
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
          authFromPaste = false;
          startPingLoop(ws);
        }
        setStatus('接続中', 'connected');
        renderState(msg.state);
      } else if (msg.type === 'error') {
        cancelChanged();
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
        const wasFromPaste = authFromPaste;
        authFromPaste = false;
        authFailed = true;
        token = '';
        safeStorageRemove(TOKEN_KEY);
        setStatus(isStandalone() ? MSG_PASTE_TOKEN : MSG_RESCAN_QR, 'error');
        if (isStandalone() && wasFromPaste) {
          authErrorEl.textContent = '合言葉が違います。Safari でコピーし直してください';
        }
        updateAuthOverlay();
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

  function sendNav(type, fromSwipe) {
    if (!authenticated || !activeWS || activeWS.readyState !== WebSocket.OPEN) {
      showToast(MSG_NOT_CONNECTED);
      return;
    }
    if (fromSwipe) {
      if (!currentPage || currentPage === 0) {
        return;
      }
      const edge = SlideUI.edgeMessage(type, currentPage, currentTotal);
      if (edge) {
        showToast(edge);
        return;
      }
    }
    const now = performance.now();
    if (now - lastNavClick[type] < NAV_COOLDOWN_MS) {
      return;
    }
    lastNavClick[type] = now;
    try {
      activeWS.send(JSON.stringify({ type: type }));
      lastNavSentAt = now;
      // 開始前や端のページでは切り替わらないので、反映待ちに数えない。
      if (currentPage > 0 && !SlideUI.edgeMessage(type, SlideUI.expectedPage(pendingNav, currentPage, now), currentTotal)) {
        pendingNav = SlideUI.trackNav(pendingNav, type, now);
      }
      if (fromSwipe) {
        showToast(type === 'next' ? '次へ ›' : '‹ 戻る');
      }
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
    sendNav('prev', false);
  });

  btnNext.addEventListener('click', function () {
    sendNav('next', false);
  });

  swipeAreaEl.addEventListener('pointerdown', function (e) {
    if (!e.isPrimary) {
      return;
    }
    if (e.button !== 0) {
      return;
    }
    if (isOverlayOpen()) {
      swipeStart = null;
      return;
    }
    swipeStart = {
      id: e.pointerId,
      x: e.clientX,
      y: e.clientY,
      t: performance.now(),
    };
  });

  window.addEventListener('pointerup', function (e) {
    if (!swipeStart || e.pointerId !== swipeStart.id) {
      return;
    }
    const start = swipeStart;
    swipeStart = null;
    if (isOverlayOpen()) {
      return;
    }
    const rect = appEl.getBoundingClientRect();
    const dir = SlideUI.detectSwipe(
      start,
      { x: e.clientX, y: e.clientY, t: performance.now() },
      rect.left,
      rect.right
    );
    if (!dir) {
      return;
    }
    acquireWakeLock();
    sendNav(dir, true);
  });

  window.addEventListener('pointercancel', function (e) {
    if (!swipeStart || e.pointerId !== swipeStart.id) {
      return;
    }
    swipeStart = null;
  });

  btnSettings.addEventListener('click', function () {
    setSheetOpen(true);
  });

  btnCloseSettings.addEventListener('click', function () {
    setSheetOpen(false);
  });

  sheetBackdropEl.addEventListener('click', function () {
    setSheetOpen(false);
  });

  targetPresetsEl.addEventListener('click', function (e) {
    const btn = e.target.closest('button[data-m]');
    if (!btn) {
      return;
    }
    saveSettings({
      target: Number(btn.dataset.m),
      font: settings.font,
      dark: settings.dark,
    });
  });

  btnTargetDown.addEventListener('click', function () {
    saveSettings({
      target: Math.max(0, settings.target - 1),
      font: settings.font,
      dark: settings.dark,
    });
  });

  btnTargetUp.addEventListener('click', function () {
    saveSettings({
      target: Math.min(180, settings.target + 1),
      font: settings.font,
      dark: settings.dark,
    });
  });

  btnFontDown.addEventListener('click', function () {
    saveSettings({
      target: settings.target,
      font: Math.max(17, settings.font - 2),
      dark: settings.dark,
    });
  });

  btnFontUp.addEventListener('click', function () {
    saveSettings({
      target: settings.target,
      font: Math.min(33, settings.font + 2),
      dark: settings.dark,
    });
  });

  themeButtonsEl.addEventListener('click', function (e) {
    const btn = e.target.closest('button[data-d]');
    if (!btn) {
      return;
    }
    saveSettings({
      target: settings.target,
      font: settings.font,
      dark: btn.dataset.d === '1',
    });
  });

  btnCopyToken.addEventListener('click', function () {
    if (!token) {
      return;
    }
    if (!navigator.clipboard || typeof navigator.clipboard.writeText !== 'function') {
      copyTokenStatusEl.textContent = 'コピーできませんでした';
      return;
    }
    navigator.clipboard.writeText(token).then(
      function () {
        copyTokenStatusEl.textContent = 'コピーしました。ホーム画面版で接続すると消去します';
      },
      function () {
        copyTokenStatusEl.textContent = 'コピーできませんでした';
      }
    );
  });

  btnOnboardCopy.addEventListener('click', function () {
    const failed = function () {
      btnOnboardCopy.textContent = '合言葉をコピー';
      onboardStatusEl.textContent = 'コピーできませんでした。もう一度押してください';
    };
    if (!navigator.clipboard || typeof navigator.clipboard.writeText !== 'function') {
      onboardStatusEl.textContent = 'この接続ではコピーできません。「このまま Safari で使う」を選んでください';
      return;
    }
    if (!token) {
      failed();
      return;
    }
    navigator.clipboard.writeText(token).then(function () {
      btnOnboardCopy.textContent = 'コピーしました ✓';
      onboardStatusEl.textContent = '次は 2 に進んでください';
    }, failed);
  });

  btnOnboardSkip.addEventListener('click', function () {
    onboardingDismissed = true;
    updateAuthOverlay();
  });

  function submitToken() {
    tokenInputEl.blur();
    window.scrollTo(0, 0);
    authErrorEl.textContent = '';
    const parsed = SlideUI.parseToken(tokenInputEl.value);
    if (!parsed) {
      authErrorEl.textContent = '合言葉の形式が正しくありません';
      return;
    }
    tokenInputEl.value = '';
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      navigator.clipboard.writeText(' ').catch(function () {
        // 失敗は無視
      });
    }
    token = parsed;
    safeStorageSet(TOKEN_KEY, token);
    authFailed = false;
    authFromPaste = true;
    updateAuthOverlay();
    clearReconnectTimer();
    closeActiveWS();
    latencyEl.textContent = '';
    connect();
  }

  btnConnectToken.addEventListener('click', submitToken);

  tokenInputEl.addEventListener('keydown', function (e) {
    if (e.key === 'Enter') {
      e.preventDefault();
      submitToken();
    }
  });

  window.addEventListener('hashchange', function () {
    const nextToken = loadToken(true);
    if (!nextToken) {
      return;
    }
    token = nextToken;
    authFailed = false;
    authFromPaste = false;
    updateAuthOverlay();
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

  applySettings();
  window.setInterval(renderTimer, 200);
  acquireWakeLock();

  token = loadToken(false);
  updateAuthOverlay();
  if (!token) {
    setStatus(isStandalone() ? MSG_PASTE_TOKEN : MSG_RESCAN_QR, 'error');
  } else {
    connect();
  }
})();
