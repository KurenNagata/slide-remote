'use strict';

importScripts('relay.js');

const DEFAULT_ACTION_TITLE = 'Slide Remote';
const AUTH_FAILED_ACTION_TITLE = '合言葉が違います。クリックして設定を確認してください';
const AUTH_FAILED_STORAGE_KEY = 'authFailed';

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
    chrome.storage.session.set({ [AUTH_FAILED_STORAGE_KEY]: true }).catch(() => {});
  },
  onReady() {
    clearAuthErrorBadge();
    chrome.storage.session.remove(AUTH_FAILED_STORAGE_KEY).catch(() => {});
  },
});

chrome.runtime.onMessage.addListener((msg, sender, sendResponse) => {
  if (!sender || sender.id !== chrome.runtime.id) {
    return;
  }
  if (!msg || typeof msg.type !== 'string') {
    return;
  }
  if (msg.type === 'settings-saved') {
    clearAuthErrorBadge();
    chrome.storage.session.remove(AUTH_FAILED_STORAGE_KEY).catch(() => {});
    relay.settingsChanged();
    return;
  }
  if (msg.type !== 'get-status') {
    return;
  }
  if (relay.status() === 'connected') {
    sendResponse({ status: 'connected' });
    return;
  }
  chrome.storage.session
    .get(AUTH_FAILED_STORAGE_KEY)
    .then((items) => {
      const latestStatus = relay.status();
      if (latestStatus === 'connected') {
        sendResponse({ status: 'connected' });
      } else if (items && items[AUTH_FAILED_STORAGE_KEY]) {
        sendResponse({ status: 'auth-failed' });
      } else {
        sendResponse({ status: latestStatus });
      }
    })
    .catch(() => {
      sendResponse({ status: relay.status() });
    });
  return true;
});

chrome.runtime.onConnect.addListener((port) => {
  if (port.name === 'slide-remote') {
    relay.addPort(port);
  }
});

chrome.storage.onChanged.addListener((changes, areaName) => {
  if (areaName === 'local' && (changes.token || changes.port)) {
    clearAuthErrorBadge();
    chrome.storage.session.remove(AUTH_FAILED_STORAGE_KEY).catch(() => {});
    relay.settingsChanged();
  }
});
