'use strict';

function parsePageNumber(text) {
  if (typeof text !== 'string') {
    return null;
  }
  const match = text.match(/(\d+)(?:\s*\/\s*|\s+of\s+)(\d+)/i);
  if (!match) {
    return null;
  }
  const current = Number(match[1]);
  const total = Number(match[2]);
  if (current < 1 || total < 1 || current > total) {
    return null;
  }
  return { current, total };
}

function normalizeNotes(text) {
  if (typeof text !== 'string') {
    return '';
  }
  return text
    .replace(/\r\n?/g, '\n')
    .replace(/\u00A0/g, ' ')
    .replace(/\u200B/g, '')
    .split('\n')
    .map((line) => line.replace(/[ \t]+$/g, ''))
    .join('\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

// 段落ごとの文字をつなぐ。空の段落の innerText は改行1つになることがあるので取り除く。
function joinParagraphs(texts) {
  return texts.map((t) => t.replace(/\n$/, '')).join('\n');
}

function guessTitle(chars) {
  if (!Array.isArray(chars) || chars.length === 0) {
    return '';
  }

  const valid = chars.filter(
    (c) =>
      c &&
      typeof c.text === 'string' &&
      typeof c.top === 'number' &&
      typeof c.left === 'number' &&
      typeof c.height === 'number' &&
      c.height > 0,
  );

  const nonWhitespace = valid.filter((c) => c.text.trim().length > 0);
  if (nonWhitespace.length === 0) {
    return '';
  }

  let baseline = nonWhitespace[0];
  for (let i = 1; i < nonWhitespace.length; i++) {
    const c = nonWhitespace[i];
    if (c.top < baseline.top || (c.top === baseline.top && c.left < baseline.left)) {
      baseline = c;
    }
  }

  const baseCenter = baseline.top + baseline.height / 2;
  const tolerance = baseline.height / 2;

  const lineChars = valid
    .filter((c) => {
      const center = c.top + c.height / 2;
      return Math.abs(center - baseCenter) <= tolerance;
    })
    .sort((a, b) => a.left - b.left);

  return lineChars
    .map((c) => c.text)
    .join('')
    .trim();
}

if (typeof module !== 'undefined') {
  module.exports = {
    parsePageNumber,
    normalizeNotes,
    guessTitle,
    joinParagraphs,
  };
}
