(() => {
  'use strict';

  const POLL_INTERVAL_MS = 500;
  const HEARTBEAT_INTERVAL_MS = 2000;
  const OBSERVER_THROTTLE_MS = 100;
  const MAX_TITLE_CHARS = 500;
  const MAX_NOTE_CHARS = 20000;

  const HEADER_SELECTOR = '.punch-viewer-speakernotes-text-header';
  const NOTES_SELECTOR = '.punch-viewer-speakernotes-text-body-zoomable';
  const PAGE_SELECTOR =
    '.punch-viewer-speakernotes-page-container .punch-viewer-speakernotes-page';
  const NEXT_BUTTON_SELECTOR = '.punch-viewer-speakernotes-page-next';
  const PREV_BUTTON_SELECTOR = '.punch-viewer-speakernotes-page-previous';

  let detected = false;
  let lastSerialized = null;
  let lastSentAt = 0;
  let port = null;
  let stopped = false;
  let intervalId = null;
  let observer = null;
  let lastRunAt = 0;
  let throttleTimer = null;
  const warnedErrors = new Set();

  function warnOnce(err) {
    const key =
      err && typeof err === 'object'
        ? `${err.name || 'Error'}: ${err.message || ''}`
        : String(err);
    if (!warnedErrors.has(key)) {
      warnedErrors.add(key);
      console.warn('[slide-remote]', err);
    }
  }

  function truncateChars(text, max) {
    if (typeof text !== 'string') {
      return '';
    }
    if (text.length <= max) {
      return text;
    }
    const chars = Array.from(text);
    if (chars.length <= max) {
      return text;
    }
    return chars.slice(0, max).join('');
  }

  function stopAll() {
    stopped = true;
    if (intervalId !== null) {
      clearInterval(intervalId);
      intervalId = null;
    }
    if (throttleTimer !== null) {
      clearTimeout(throttleTimer);
      throttleTimer = null;
    }
    if (observer !== null) {
      observer.disconnect();
      observer = null;
    }
    port = null;
  }

  function clickNavButton(type) {
    const selector =
      type === 'next'
        ? NEXT_BUTTON_SELECTOR
        : type === 'prev'
          ? PREV_BUTTON_SELECTOR
          : null;
    if (!selector) {
      return;
    }
    const el = document.querySelector(selector);
    if (!el) {
      return;
    }
    for (const eventType of ['mouseover', 'mousedown', 'mouseup', 'click']) {
      el.dispatchEvent(new MouseEvent(eventType, { bubbles: true, cancelable: true }));
    }
  }

  function ensurePort() {
    if (port !== null) {
      return port;
    }
    let nextPort;
    try {
      nextPort = chrome.runtime.connect({ name: 'slide-remote' });
    } catch (err) {
      warnOnce(err);
      if (!chrome.runtime?.id) {
        stopAll();
      } else {
        port = null;
        lastSentAt = 0;
      }
      return null;
    }
    port = nextPort;
    lastSentAt = 0;

    nextPort.onMessage.addListener((msg) => {
      if (!msg || typeof msg !== 'object') {
        return;
      }
      if (msg.type === 'next' || msg.type === 'prev') {
        clickNavButton(msg.type);
      }
    });

    nextPort.onDisconnect.addListener(() => {
      if (port === nextPort) {
        port = null;
        lastSentAt = 0;
      }
    });

    return nextPort;
  }

  // 要素全体の innerText は段落の間に空行が入るため、段落ごとに読んでつなぐ。
  function readNotes() {
    const notesEl = document.querySelector(NOTES_SELECTOR);
    if (!notesEl) {
      return '';
    }
    // 箇条書き(ul > li > p)でも、1行は1つの p。
    const blocks = [...notesEl.querySelectorAll('p')];
    const text = blocks.length
      ? joinParagraphs(blocks.map((el) => el.innerText))
      : notesEl.innerText;
    return normalizeNotes(text);
  }

  function readTitle() {
    const pageEl = document.querySelector(PAGE_SELECTOR);
    if (!pageEl) {
      return '';
    }
    const textEls = pageEl.querySelectorAll('svg text');
    if (textEls.length === 0) {
      return '';
    }
    const chars = [];
    for (let i = 0; i < textEls.length; i++) {
      const el = textEls[i];
      const rect = el.getBoundingClientRect();
      chars.push({
        text: el.textContent || '',
        top: rect.top,
        left: rect.left,
        height: rect.height,
      });
    }
    return guessTitle(chars);
  }

  function poll() {
    if (stopped) {
      return;
    }
    lastRunAt = Date.now();
    try {
      const header = document.querySelector(HEADER_SELECTOR);
      if (!header) {
        if (port !== null) {
          const oldPort = port;
          port = null;
          lastSerialized = null;
          lastSentAt = 0;
          try {
            oldPort.disconnect();
          } catch (_) {
            // ignore disconnect errors
          }
        }
        return;
      }

      if (!detected) {
        detected = true;
        console.log('[slide-remote] 発表者ビューを検出');
      }

      const page = parsePageNumber(header.textContent);
      if (!page) {
        return;
      }

      const note = truncateChars(readNotes(), MAX_NOTE_CHARS);
      const title = truncateChars(readTitle(), MAX_TITLE_CHARS);

      const payload = {
        type: 'state',
        title,
        note,
        page: page.current,
        total: page.total,
      };
      const serialized = JSON.stringify(payload);
      const now = Date.now();

      const activePort = ensurePort();
      if (!activePort) {
        return;
      }

      if (serialized !== lastSerialized || now - lastSentAt >= HEARTBEAT_INTERVAL_MS) {
        try {
          activePort.postMessage(payload);
          lastSerialized = serialized;
          lastSentAt = now;
        } catch (err) {
          warnOnce(err);
          if (!chrome.runtime?.id) {
            stopAll();
          } else {
            port = null;
            lastSentAt = 0;
          }
        }
      }
    } catch (err) {
      warnOnce(err);
    }
  }

  function schedulePoll() {
    if (stopped) {
      return;
    }
    const elapsed = Date.now() - lastRunAt;
    if (elapsed >= OBSERVER_THROTTLE_MS) {
      if (throttleTimer !== null) {
        clearTimeout(throttleTimer);
        throttleTimer = null;
      }
      poll();
      return;
    }
    if (throttleTimer === null) {
      throttleTimer = setTimeout(() => {
        throttleTimer = null;
        poll();
      }, OBSERVER_THROTTLE_MS - elapsed);
    }
  }

  // ドキュメントなど、スライド以外のページでは定期確認を始めない。
  // 発表者ビューは about:blank として開かれる可能性があるので通す。
  if (location.protocol !== 'about:' && !location.pathname.startsWith('/presentation/')) {
    return;
  }

  console.log('[slide-remote] 読み込みました', location.protocol, location.pathname.split('/').pop());

  poll();
  intervalId = setInterval(poll, POLL_INTERVAL_MS);

  if (typeof MutationObserver !== 'undefined' && document.body) {
    observer = new MutationObserver(() => {
      schedulePoll();
    });
    observer.observe(document.body, {
      subtree: true,
      childList: true,
      characterData: true,
      attributes: true,
    });
  }
})();
