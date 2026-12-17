'use strict';

(() => {
  const STATUS_TEXT = {
    connected: '接続中',
    'no-presenter': '発表者ビューがありません',
    'auth-failed': '合言葉が違います',
    'no-token': '合言葉が設定されていません',
    disconnected: 'サーバーに接続できません',
  };

  const statusEl = document.getElementById('status');
  const openOptionsBtn = document.getElementById('open-options');

  openOptionsBtn.addEventListener('click', () => {
    chrome.runtime.openOptionsPage();
  });

  chrome.runtime
    .sendMessage({ type: 'get-status' })
    .then((res) => {
      const code = res && typeof res.status === 'string' ? res.status : '';
      statusEl.textContent = STATUS_TEXT[code] || STATUS_TEXT.disconnected;
    })
    .catch(() => {
      statusEl.textContent = STATUS_TEXT.disconnected;
    });
})();
