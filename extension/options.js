'use strict';

(() => {
  const DEFAULT_PORT = 8766;

  const form = document.getElementById('settings-form');
  const tokenInput = document.getElementById('token');
  const portInput = document.getElementById('port');
  const statusEl = document.getElementById('status');

  function setStatus(message, isError) {
    statusEl.textContent = message;
    statusEl.classList.remove('is-ok', 'is-error');
    if (message) {
      statusEl.classList.add(isError ? 'is-error' : 'is-ok');
    }
  }

  function resolvePortInput() {
    const rawPort = portInput.value.trim();
    const port = rawPort === '' ? DEFAULT_PORT : Number(rawPort);
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      return null;
    }
    return port;
  }

  function saveSettings(token, port) {
    return chrome.storage.local
      .set({ token, port })
      .then(() => {
        tokenInput.value = token;
        portInput.value = String(port);
        setStatus('保存しました', false);
        try {
          const p = chrome.runtime.sendMessage({ type: 'settings-saved' });
          if (p && typeof p.catch === 'function') {
            p.catch(() => {});
          }
        } catch (_) {
          // ignore sendMessage errors
        }
      })
      .catch(() => {
        setStatus('保存に失敗しました。', true);
      });
  }

  let tokenDirty = false;
  let portDirty = false;

  tokenInput.addEventListener('input', () => {
    tokenDirty = true;
  });

  portInput.addEventListener('input', () => {
    portDirty = true;
  });

  const initialLoad = chrome.storage.local
    .get(['token', 'port'])
    .then((items) => {
      if (!tokenDirty && typeof items.token === 'string') {
        tokenInput.value = items.token;
      }
      if (!portDirty) {
        const p = Number(items.port);
        if (Number.isInteger(p) && p >= 1 && p <= 65535) {
          portInput.value = String(p);
        } else {
          portInput.value = String(DEFAULT_PORT);
        }
      }
    })
    .catch(() => {
      setStatus('設定の読み込みに失敗しました。', true);
    });

  tokenInput.addEventListener('paste', (ev) => {
    const pasted = ev.clipboardData ? ev.clipboardData.getData('text') : '';
    if (!isToken(pasted)) {
      setStatus('合言葉の形式ではありません', true);
      return;
    }

    ev.preventDefault();
    const token = pasted.trim();
    tokenDirty = true;
    tokenInput.value = token;

    initialLoad.then(() => {
      const port = resolvePortInput();
      if (port === null) {
        setStatus('ポート番号は 1〜65535 の整数で入力してください。', true);
        return;
      }

      saveSettings(token, port);
    });
  });

  form.addEventListener('submit', (ev) => {
    ev.preventDefault();

    initialLoad.then(() => {
      const token = tokenInput.value.trim();

      if (!token) {
        setStatus('拡張用の合言葉を入力してください。', true);
        return;
      }

      if (!isToken(token)) {
        setStatus('合言葉の形式ではありません', true);
        return;
      }

      const port = resolvePortInput();
      if (port === null) {
        setStatus('ポート番号は 1〜65535 の整数で入力してください。', true);
        return;
      }

      saveSettings(token, port);
    });
  });
})();
