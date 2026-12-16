(() => {
  'use strict';

  const POLL_INTERVAL_MS = 500;
  const HEADER_SELECTOR = '.punch-viewer-speakernotes-text-header';
  const NOTES_SELECTOR = '.punch-viewer-speakernotes-text-body-zoomable';
  const PAGE_SELECTOR =
    '.punch-viewer-speakernotes-page-container .punch-viewer-speakernotes-page';

  let detected = false;
  let lastSerialized = null;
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
    try {
      const header = document.querySelector(HEADER_SELECTOR);
      if (!header) {
        return;
      }

      if (!detected) {
        detected = true;
        console.log('[slide-remote] 発表者ビューを検出');
      }

      const page = parsePageNumber(header.textContent);
      const notes = readNotes();
      const title = readTitle();

      const payload = { page, title, notes };
      const serialized = JSON.stringify(payload);
      if (serialized !== lastSerialized) {
        lastSerialized = serialized;
        console.log('[slide-remote]', serialized);
      }
    } catch (err) {
      warnOnce(err);
    }
  }

  // ドキュメントなど、スライド以外のページでは定期確認を始めない。
  // 発表者ビューは about:blank として開かれる可能性があるので通す。
  if (location.protocol !== 'about:' && !location.pathname.startsWith('/presentation/')) {
    return;
  }

  console.log('[slide-remote] 読み込みました', location.protocol, location.pathname.split('/').pop());

  poll();
  setInterval(poll, POLL_INTERVAL_MS);
})();
