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

  chrome.storage.local
    .get(['token', 'port'])
    .then((items) => {
      if (typeof items.token === 'string') {
        tokenInput.value = items.token;
      }
      const p = Number(items.port);
      if (Number.isInteger(p) && p >= 1 && p <= 65535) {
        portInput.value = String(p);
      } else {
        portInput.value = String(DEFAULT_PORT);
      }
    })
    .catch(() => {
      setStatus('設定の読み込みに失敗しました。', true);
    });

  form.addEventListener('submit', (ev) => {
    ev.preventDefault();
    const token = tokenInput.value.trim();
    const rawPort = portInput.value.trim();
    const port = rawPort === '' ? DEFAULT_PORT : Number(rawPort);

    if (!token) {
      setStatus('拡張用の合言葉を入力してください。', true);
      return;
    }

    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      setStatus('ポート番号は 1〜65535 の整数で入力してください。', true);
      return;
    }

    chrome.storage.local
      .set({ token, port })
      .then(() => {
        tokenInput.value = token;
        portInput.value = String(port);
        setStatus('保存しました。', false);
      })
      .catch(() => {
        setStatus('保存に失敗しました。', true);
      });
  });
})();
