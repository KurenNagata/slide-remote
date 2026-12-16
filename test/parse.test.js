'use strict';

const { describe, it } = require('node:test');
const assert = require('node:assert/strict');
const {
  parsePageNumber,
  normalizeNotes,
  guessTitle,
  joinParagraphs,
} = require('../extension/parse.js');

describe('parsePageNumber', () => {
  it('parses Japanese slide page format with spaces', () => {
    assert.deepEqual(parsePageNumber('スライド 2 / 3'), { current: 2, total: 3 });
  });

  it('parses English "Slide X of Y" format', () => {
    assert.deepEqual(parsePageNumber('Slide 12 of 30'), { current: 12, total: 30 });
  });

  it('parses compact Japanese format without spaces', () => {
    assert.deepEqual(parsePageNumber('スライド2/3'), { current: 2, total: 3 });
  });

  it('ignores surrounding whitespace', () => {
    assert.deepEqual(parsePageNumber('  スライド 2 / 3  '), { current: 2, total: 3 });
    assert.deepEqual(parsePageNumber('\n Slide 1 of 10 \n'), { current: 1, total: 10 });
  });

  it('handles boundary valid page numbers', () => {
    assert.deepEqual(parsePageNumber('スライド 1 / 1'), { current: 1, total: 1 });
    assert.deepEqual(parsePageNumber('Slide 30 of 30'), { current: 30, total: 30 });
  });

  it('returns null for empty, null, undefined, or non-matching inputs', () => {
    assert.equal(parsePageNumber(''), null);
    assert.equal(parsePageNumber('   '), null);
    assert.equal(parsePageNumber(null), null);
    assert.equal(parsePageNumber(undefined), null);
    assert.equal(parsePageNumber('スライド 2'), null);
    assert.equal(parsePageNumber('hello'), null);
  });

  it('returns null when current is 0 or exceeds total', () => {
    assert.equal(parsePageNumber('0 / 3'), null);
    assert.equal(parsePageNumber('スライド 0 / 3'), null);
    assert.equal(parsePageNumber('4 / 3'), null);
    assert.equal(parsePageNumber('スライド 4 / 3'), null);
    assert.equal(parsePageNumber('スライド 0 / 0'), null);
  });
});

describe('normalizeNotes', () => {
  it('returns empty string for null, undefined, or empty input', () => {
    assert.equal(normalizeNotes(null), '');
    assert.equal(normalizeNotes(undefined), '');
    assert.equal(normalizeNotes(''), '');
    assert.equal(normalizeNotes(' \u00A0\u200B\r\n  '), '');
  });

  it('converts CRLF to LF', () => {
    assert.equal(normalizeNotes('line1\r\nline2\r\nline3'), 'line1\nline2\nline3');
  });

  it('replaces NBSP (U+00A0) with regular space', () => {
    assert.equal(normalizeNotes('hello\u00A0world'), 'hello world');
  });

  it('removes zero-width space (U+200B)', () => {
    assert.equal(normalizeNotes('a\u200Bb\u200Bc'), 'abc');
  });

  it('trims trailing whitespace on each line while preserving leading indentation', () => {
    assert.equal(
      normalizeNotes('line1   \n  line2\t \nline3\u00A0'),
      'line1\n  line2\nline3',
    );
  });

  it('collapses three or more consecutive newlines into two', () => {
    assert.equal(normalizeNotes('a\n\nb'), 'a\n\nb');
    assert.equal(normalizeNotes('a\n\n\nb'), 'a\n\nb');
    assert.equal(normalizeNotes('a\n\n\n\n\nb'), 'a\n\nb');
  });

  it('trims leading and trailing whitespace and newlines from the whole text', () => {
    assert.equal(normalizeNotes('  \n\n  hello\nworld  \n\n  '), 'hello\nworld');
  });

  it('applies all normalization rules together', () => {
    const input = '\r\n  タイトル\u200B\u00A0 \r\n\r\n\r\n本文\u00A0テスト   \r\n\r\n';
    assert.equal(normalizeNotes(input), 'タイトル\n\n本文 テスト');
  });
});

describe('joinParagraphs', () => {
  it('puts one newline between paragraphs', () => {
    assert.equal(joinParagraphs(['ノート1の目印', '2行目']), 'ノート1の目印\n2行目');
  });

  it('keeps an intentionally empty paragraph as one blank line', () => {
    assert.equal(joinParagraphs(['a', '\n', 'b']), 'a\n\nb');
    assert.equal(joinParagraphs(['a', '', 'b']), 'a\n\nb');
  });
});

describe('guessTitle', () => {
  it('returns empty string for empty array, null, undefined, or whitespace-only chars', () => {
    assert.equal(guessTitle([]), '');
    assert.equal(guessTitle(null), '');
    assert.equal(guessTitle(undefined), '');
    assert.equal(
      guessTitle([
        { text: ' ', top: 10, left: 10, height: 20 },
        { text: '  ', top: 10, left: 20, height: 20 },
      ]),
      '',
    );
  });

  it('concatenates the top-most line sorted by left and excludes lower lines', () => {
    const chars = [
      { text: 'B', top: 10, left: 30, height: 20 },
      { text: 'body', top: 60, left: 10, height: 16 },
      { text: 'A', top: 10, left: 10, height: 20 },
      { text: 'C', top: 10, left: 50, height: 20 },
    ];
    assert.equal(guessTitle(chars), 'ABC');
  });

  it('keeps spaces within the title line and trims leading/trailing spaces', () => {
    const chars = [
      { text: ' ', top: 10, left: 0, height: 20 },
      { text: 'Hello', top: 10, left: 10, height: 20 },
      { text: ' ', top: 10, left: 40, height: 20 },
      { text: 'World', top: 10, left: 50, height: 20 },
      { text: ' ', top: 10, left: 90, height: 20 },
    ];
    assert.equal(guessTitle(chars), 'Hello World');
  });

  it('ignores whitespace-only chars when picking the top-most baseline char', () => {
    const chars = [
      { text: ' ', top: 0, left: 10, height: 20 },
      { text: 'Title', top: 40, left: 10, height: 20 },
    ];
    assert.equal(guessTitle(chars), 'Title');
  });

  it('includes chars whose vertical center is within half of baseline height and excludes others', () => {
    // baseline: top=10, height=20 -> center=20, tolerance=10 (center in [10, 30])
    const chars = [
      { text: 'Base', top: 10, left: 10, height: 20 }, // center=20 (diff=0)
      { text: 'In', top: 20, left: 30, height: 20 }, // center=30 (diff=10, inclusive)
      { text: 'Small', top: 15, left: 50, height: 10 }, // center=20 (diff=0)
      { text: 'Out', top: 21, left: 70, height: 20 }, // center=31 (diff=11, excluded)
    ];
    assert.equal(guessTitle(chars), 'BaseInSmall');
  });

  it('ignores elements with height <= 0', () => {
    const chars = [
      { text: 'ZeroTop', top: 0, left: 10, height: 0 },
      { text: 'NegTop', top: 5, left: 10, height: -10 },
      { text: 'Real', top: 20, left: 10, height: 20 },
      { text: 'ZeroSameLine', top: 20, left: 30, height: 0 },
      { text: 'Title', top: 20, left: 50, height: 20 },
    ];
    assert.equal(guessTitle(chars), 'RealTitle');
  });

  it('returns empty string when all elements have height <= 0', () => {
    const chars = [
      { text: 'A', top: 10, left: 10, height: 0 },
      { text: 'B', top: 10, left: 20, height: -5 },
    ];
    assert.equal(guessTitle(chars), '');
  });
});
