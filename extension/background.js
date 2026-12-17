'use strict';

importScripts('relay.js');

const DEFAULT_ACTION_TITLE = 'Slide Remote';
const AUTH_FAILED_ACTION_TITLE = '合言葉が違います。クリックして設定を確認してください';

if (chrome.storage.local.setAccessLevel) {
  chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' }).catch(() => {});
}

function showAuthErrorBadge() {
  chrome.action.setBadgeText({ text: '!' });
  chrome.action.setTitle({ title: AUTH_FAILED_ACTION_TITLE });
}

function clearAuthErrorBadge() {
  chrome.action.setBadgeText({ text: '' });
  chrome.action.setTitle({ title: DEFAULT_ACTION_TITLE });
}

const relay = createRelay({
  openSocket(url) {
    return new WebSocket(url);
  },
  getSettings() {
    return chrome.storage.local.get(['token', 'port']);
  },
  now() {
    return Date.now();
  },
  onAuthFailed() {
    showAuthErrorBadge();
  },
});

chrome.action.onClicked.addListener(() => {
  chrome.runtime.openOptionsPage();
});

chrome.runtime.onConnect.addListener((port) => {
  if (port.name === 'slide-remote') {
    relay.addPort(port);
  }
});

chrome.storage.onChanged.addListener((changes, areaName) => {
  if (areaName === 'local' && (changes.token || changes.port)) {
    clearAuthErrorBadge();
    relay.settingsChanged();
  }
});
