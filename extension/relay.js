'use strict';

function createRelay(deps) {
  const DEFAULT_PORT = 8766;
  const RECONNECT_INTERVAL_MS = 2000;
  const PING_INTERVAL_MS = 20000;
  const CLOSE_CODE_AUTH = 4001;
  const CLOSE_CODE_REPLACED = 4003;

  const openSocket = deps.openSocket;
  const getSettings = deps.getSettings;
  const now = typeof deps.now === 'function' ? deps.now : () => Date.now();
  const hasCustomSetInterval = typeof deps.setInterval === 'function';
  const setIntervalFn = hasCustomSetInterval
    ? deps.setInterval
    : (fn, ms) => globalThis.setInterval(fn, ms);
  const clearIntervalFn =
    typeof deps.clearInterval === 'function'
      ? deps.clearInterval
      : (id) => globalThis.clearInterval(id);
  const onAuthFailed =
    typeof deps.onAuthFailed === 'function' ? deps.onAuthFailed : null;
  const onReady =
    typeof deps.onReady === 'function' ? deps.onReady : null;

  const ports = [];
  let socket = null;
  let ready = false;
  let authFailed = false;
  let noToken = false;
  let replaced = false;
  let connecting = false;
  let connectGen = 0;
  let lastConnectAttempt = -Infinity;
  let lastPingAt = 0;
  let pingTimerId = null;

  function stopPingTimer() {
    if (pingTimerId !== null) {
      clearIntervalFn(pingTimerId);
      pingTimerId = null;
    }
  }

  function startPingTimer() {
    stopPingTimer();
    pingTimerId = setIntervalFn(() => {
      lastPingAt = now();
      safeSend({ type: 'ping' });
    }, PING_INTERVAL_MS);
    if (!hasCustomSetInterval && pingTimerId && typeof pingTimerId.unref === 'function') {
      pingTimerId.unref();
    }
  }

  function closeSocket() {
    stopPingTimer();
    const old = socket;
    socket = null;
    ready = false;
    if (old) {
      try {
        old.close();
      } catch (_) {
        // ignore close errors
      }
    }
  }

  function activeEntry() {
    return ports.length > 0 ? ports[ports.length - 1] : null;
  }

  function safeSend(obj) {
    if (!socket || !ready) {
      return;
    }
    try {
      socket.send(JSON.stringify(obj));
    } catch (_) {
      // ignore send errors
    }
  }

  function resolvePort(rawPort) {
    const num = Number(rawPort);
    if (Number.isInteger(num) && num >= 1 && num <= 65535) {
      return num;
    }
    return DEFAULT_PORT;
  }

  function ensureConnected() {
    if (socket || connecting || authFailed || replaced || ports.length === 0) {
      return;
    }
    const t = now();
    if (t - lastConnectAttempt < RECONNECT_INTERVAL_MS) {
      return;
    }
    lastConnectAttempt = t;
    connecting = true;
    const gen = connectGen;

    let settingsPromise;
    try {
      settingsPromise = Promise.resolve(getSettings());
    } catch (_) {
      connecting = false;
      return;
    }

    settingsPromise.then(
      (settings) => {
        if (gen !== connectGen) {
          return;
        }
        connecting = false;
        if (socket || authFailed || replaced || ports.length === 0) {
          return;
        }
        const token = settings && typeof settings.token === 'string' ? settings.token : '';
        if (!token) {
          noToken = true;
          return;
        }
        noToken = false;
        const port = resolvePort(settings && settings.port);
        const url = 'ws://127.0.0.1:' + port + '/ext';

        let s;
        try {
          s = openSocket(url);
        } catch (_) {
          return;
        }
        if (!s) {
          return;
        }

        socket = s;
        ready = false;

        s.onopen = () => {
          if (s !== socket) {
            return;
          }
          try {
            s.send(JSON.stringify({ type: 'auth', token }));
          } catch (_) {
            // ignore send errors
          }
        };

        s.onmessage = (ev) => {
          if (s !== socket) {
            return;
          }
          let msg;
          try {
            msg = JSON.parse(ev && ev.data);
          } catch (_) {
            return;
          }
          if (!msg || typeof msg.type !== 'string') {
            return;
          }

          if (msg.type === 'ready') {
            ready = true;
            lastPingAt = now();
            startPingTimer();
            if (onReady) {
              onReady();
            }
            const active = activeEntry();
            if (active && active.lastState) {
              safeSend(active.lastState);
            }
          } else if (msg.type === 'next' || msg.type === 'prev') {
            const active = activeEntry();
            if (active) {
              try {
                active.port.postMessage({ type: msg.type });
              } catch (_) {
                // ignore port errors
              }
            }
          }
        };

        s.onclose = (ev) => {
          if (s !== socket) {
            return;
          }
          stopPingTimer();
          socket = null;
          ready = false;
          if (ev && ev.code === CLOSE_CODE_AUTH) {
            authFailed = true;
            if (onAuthFailed) {
              onAuthFailed();
            }
          } else if (ev && ev.code === CLOSE_CODE_REPLACED) {
            replaced = true;
          }
        };
      },
      () => {
        if (gen === connectGen) {
          connecting = false;
        }
      },
    );
  }

  function addPort(port) {
    replaced = false;
    const entry = { port, lastState: null };
    ports.push(entry);

    port.onMessage.addListener((msg) => {
      if (!msg || typeof msg !== 'object') {
        return;
      }
      if (msg.type === 'state') {
        entry.lastState = msg;
      }
      if (activeEntry() !== entry) {
        return;
      }
      if (socket && ready) {
        if (msg.type === 'state') {
          safeSend(msg);
        }
        const t = now();
        if (t - lastPingAt >= PING_INTERVAL_MS) {
          lastPingAt = t;
          safeSend({ type: 'ping' });
        }
      } else {
        ensureConnected();
      }
    });

    port.onDisconnect.addListener(() => {
      const idx = ports.indexOf(entry);
      if (idx === -1) {
        return;
      }
      const wasActive = idx === ports.length - 1;
      ports.splice(idx, 1);
      if (!wasActive) {
        return;
      }
      const nextActive = activeEntry();
      if (nextActive) {
        if (nextActive.lastState) {
          safeSend(nextActive.lastState);
        } else {
          safeSend({ type: 'gone' });
        }
      } else {
        if (socket && ready) {
          safeSend({ type: 'gone' });
        }
        connectGen += 1;
        connecting = false;
        closeSocket();
      }
    });
  }

  function settingsChanged() {
    connectGen += 1;
    connecting = false;
    authFailed = false;
    noToken = false;
    replaced = false;
    lastConnectAttempt = -Infinity;
    closeSocket();
  }

  function status() {
    if (authFailed) {
      return 'auth-failed';
    }
    if (ports.length === 0) {
      return 'no-presenter';
    }
    if (noToken) {
      return 'no-token';
    }
    if (ready) {
      return 'connected';
    }
    return 'disconnected';
  }

  return {
    addPort,
    settingsChanged,
    status,
  };
}

globalThis.createRelay = createRelay;

if (typeof module !== 'undefined') {
  module.exports = { createRelay };
}
