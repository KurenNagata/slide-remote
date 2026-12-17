'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const UI = require('../internal/server/web/ui.js');

test('normalizeSettings returns defaults for non-objects and empty object', () => {
  const def = { target: 0, font: 21, dark: false };
  assert.deepEqual(UI.normalizeSettings(null), def);
  assert.deepEqual(UI.normalizeSettings(undefined), def);
  assert.deepEqual(UI.normalizeSettings('invalid'), def);
  assert.deepEqual(UI.normalizeSettings(42), def);
  assert.deepEqual(UI.normalizeSettings(true), def);
  assert.deepEqual(UI.normalizeSettings({}), def);
});

test('normalizeSettings validates and clamps target, font, and dark', () => {
  assert.deepEqual(UI.normalizeSettings({ target: 15, font: 25, dark: true }), {
    target: 15,
    font: 25,
    dark: true,
  });

  // target boundaries and non-integers
  assert.equal(UI.normalizeSettings({ target: 0 }).target, 0);
  assert.equal(UI.normalizeSettings({ target: 180 }).target, 180);
  assert.equal(UI.normalizeSettings({ target: -1 }).target, 0);
  assert.equal(UI.normalizeSettings({ target: 181 }).target, 180);
  assert.equal(UI.normalizeSettings({ target: 10.5 }).target, 0);
  assert.equal(UI.normalizeSettings({ target: '10' }).target, 0);
  assert.equal(UI.normalizeSettings({ target: NaN }).target, 0);
  assert.equal(UI.normalizeSettings({ target: Infinity }).target, 0);

  // font boundaries, step-of-2 check after clamping, and non-integers
  assert.equal(UI.normalizeSettings({ font: 17 }).font, 17);
  assert.equal(UI.normalizeSettings({ font: 19 }).font, 19);
  assert.equal(UI.normalizeSettings({ font: 33 }).font, 33);
  assert.equal(UI.normalizeSettings({ font: 16 }).font, 17);
  assert.equal(UI.normalizeSettings({ font: 0 }).font, 17);
  assert.equal(UI.normalizeSettings({ font: 34 }).font, 33);
  assert.equal(UI.normalizeSettings({ font: 100 }).font, 33);
  assert.equal(UI.normalizeSettings({ font: 18 }).font, 21);
  assert.equal(UI.normalizeSettings({ font: 20 }).font, 21);
  assert.equal(UI.normalizeSettings({ font: 32 }).font, 21);
  assert.equal(UI.normalizeSettings({ font: 21.5 }).font, 21);
  assert.equal(UI.normalizeSettings({ font: '21' }).font, 21);
  assert.equal(UI.normalizeSettings({ font: NaN }).font, 21);

  // dark is true only when strictly true
  assert.equal(UI.normalizeSettings({ dark: true }).dark, true);
  assert.equal(UI.normalizeSettings({ dark: false }).dark, false);
  assert.equal(UI.normalizeSettings({ dark: 1 }).dark, false);
  assert.equal(UI.normalizeSettings({ dark: 'true' }).dark, false);
  assert.equal(UI.normalizeSettings({ dark: {} }).dark, false);
});

test('detectSwipe detects left/right directions and 60px distance boundary', () => {
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: 140, y: 200, t: 200 }, 0, 390),
    'next'
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: 260, y: 200, t: 200 }, 0, 390),
    'prev'
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: 141, y: 200, t: 200 }, 0, 390),
    null
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: 259, y: 200, t: 200 }, 0, 390),
    null
  );
});

test('detectSwipe enforces 24px edge exclusion boundary', () => {
  // left = 0, right = 390 -> valid start.x in [24, 366]
  assert.equal(
    UI.detectSwipe({ x: 23, y: 200, t: 0 }, { x: 120, y: 200, t: 200 }, 0, 390),
    null
  );
  assert.equal(
    UI.detectSwipe({ x: 24, y: 200, t: 0 }, { x: 120, y: 200, t: 200 }, 0, 390),
    'prev'
  );
  assert.equal(
    UI.detectSwipe({ x: 367, y: 200, t: 0 }, { x: 270, y: 200, t: 200 }, 0, 390),
    null
  );
  assert.equal(
    UI.detectSwipe({ x: 366, y: 200, t: 0 }, { x: 270, y: 200, t: 200 }, 0, 390),
    'next'
  );

  // non-zero left offset: left = 10, right = 400 -> valid start.x in [34, 376]
  assert.equal(
    UI.detectSwipe({ x: 33, y: 200, t: 0 }, { x: 130, y: 200, t: 200 }, 10, 400),
    null
  );
  assert.equal(
    UI.detectSwipe({ x: 34, y: 200, t: 0 }, { x: 130, y: 200, t: 200 }, 10, 400),
    'prev'
  );
  assert.equal(
    UI.detectSwipe({ x: 377, y: 200, t: 0 }, { x: 280, y: 200, t: 200 }, 10, 400),
    null
  );
  assert.equal(
    UI.detectSwipe({ x: 376, y: 200, t: 0 }, { x: 280, y: 200, t: 200 }, 10, 400),
    'next'
  );
});

test('detectSwipe enforces 800ms duration boundary', () => {
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 100 }, { x: 100, y: 200, t: 899 }, 0, 390),
    'next'
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 100 }, { x: 100, y: 200, t: 900 }, 0, 390),
    null
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 100 }, { x: 100, y: 200, t: 901 }, 0, 390),
    null
  );
});

test('detectSwipe enforces 30 degree angle boundary', () => {
  // tan(30 deg) ~= 0.57735
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: 300, y: 257, t: 200 }, 0, 390),
    'prev'
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: 300, y: 143, t: 200 }, 0, 390),
    'prev'
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: 300, y: 258, t: 200 }, 0, 390),
    null
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: 300, y: 142, t: 200 }, 0, 390),
    null
  );
  // tighter check around 30 degrees (dx = -1000, tan(30 deg) * 1000 ~= 577.35)
  assert.equal(
    UI.detectSwipe({ x: 1200, y: 600, t: 0 }, { x: 200, y: 1177, t: 200 }, 0, 1400),
    'next'
  );
  assert.equal(
    UI.detectSwipe({ x: 1200, y: 600, t: 0 }, { x: 200, y: 1178, t: 200 }, 0, 1400),
    null
  );
});

test('edgeMessage returns messages at first and last slide only', () => {
  assert.equal(UI.edgeMessage('prev', 1, 10), '最初のスライドです');
  assert.equal(UI.edgeMessage('prev', 1, 0), '最初のスライドです');
  assert.equal(UI.edgeMessage('prev', 1, 1), '最初のスライドです');
  assert.equal(UI.edgeMessage('prev', 2, 10), '');
  assert.equal(UI.edgeMessage('prev', 0, 10), '');

  assert.equal(UI.edgeMessage('next', 10, 10), '最後のスライドです');
  assert.equal(UI.edgeMessage('next', 1, 1), '最後のスライドです');
  assert.equal(UI.edgeMessage('next', 9, 10), '');
  assert.equal(UI.edgeMessage('next', 0, 0), '');
  assert.equal(UI.edgeMessage('', 1, 10), '');
});

test('animationDirection returns direction within 1000ms of navAt', () => {
  assert.equal(UI.animationDirection(1, 2, 1000, 1500), 'next');
  assert.equal(UI.animationDirection(3, 2, 1000, 1500), 'prev');
  assert.equal(UI.animationDirection(1, 2, 1000, 2000), 'next');
  assert.equal(UI.animationDirection(1, 2, 1000, 2001), null);

  assert.equal(UI.animationDirection(2, 2, 1000, 1100), null);
  assert.equal(UI.animationDirection(null, 1, 1000, 1100), null);
  assert.equal(UI.animationDirection(0, 1, 1000, 1100), null);
  assert.equal(UI.animationDirection(1, 0, 1000, 1100), null);
  assert.equal(UI.animationDirection(1, 2, 0, 500), null);
  assert.equal(UI.animationDirection(1, 2, -10, 500), null);
});

test('parseToken extracts and validates token format', () => {
  const token32 = 'AbCdEf0123456789_-abcdefghijklmn';
  const token200 = 'A'.repeat(200);

  assert.equal(UI.parseToken(token32), token32);
  assert.equal(UI.parseToken(token200), token200);
  assert.equal(UI.parseToken('  \t' + token32 + '\n '), token32);
  assert.equal(UI.parseToken('https://example.com/#t=' + token32), token32);
  assert.equal(UI.parseToken('  https://example.com/#t=' + token32 + '  '), token32);

  assert.equal(UI.parseToken('a'.repeat(31)), '');
  assert.equal(UI.parseToken('a'.repeat(201)), '');
  assert.equal(UI.parseToken('a'.repeat(31) + '!'), '');
  assert.equal(UI.parseToken('a'.repeat(16) + ' ' + 'a'.repeat(16)), '');
  assert.equal(UI.parseToken('https://example.com/#t=short'), '');
  assert.equal(UI.parseToken(''), '');
  assert.equal(UI.parseToken('   '), '');
  assert.equal(UI.parseToken(null), '');
  assert.equal(UI.parseToken(undefined), '');
  assert.equal(UI.parseToken(12345), '');
  assert.equal(UI.parseToken({}), '');
});

test('isLongTime returns true when length is 6 or more', () => {
  assert.equal(UI.isLongTime(''), false);
  assert.equal(UI.isLongTime('00:00'), false);
  assert.equal(UI.isLongTime('59:59'), false);
  assert.equal(UI.isLongTime('+00:01'), true);
  assert.equal(UI.isLongTime('100:00'), true);
  assert.equal(UI.isLongTime('+100:00'), true);
});

test('detectSwipe rejects missing values and time going backwards', () => {
  assert.equal(UI.detectSwipe({}, {}, 0, 390), null);
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 500 }, { x: 100, y: 200, t: 400 }, 0, 390),
    null
  );
  assert.equal(
    UI.detectSwipe({ x: 200, y: 200, t: 0 }, { x: NaN, y: 200, t: 100 }, 0, 390),
    null
  );
});

test('animationDirection rejects NaN pages and time going backwards', () => {
  assert.equal(UI.animationDirection(NaN, 2, 1000, 1500), null);
  assert.equal(UI.animationDirection(1, NaN, 1000, 1500), null);
  assert.equal(UI.animationDirection(1, 2, 1000, 900), null);
});

test('shouldShowOnboarding is true only right after a QR scan in the browser', () => {
  const base = { fromQR: true, standalone: false, token: 'x', authFailed: false, dismissed: false };
  assert.equal(UI.shouldShowOnboarding(base), true);
  assert.equal(UI.shouldShowOnboarding({ ...base, fromQR: false }), false);
  assert.equal(UI.shouldShowOnboarding({ ...base, standalone: true }), false);
  assert.equal(UI.shouldShowOnboarding({ ...base, token: '' }), false);
  assert.equal(UI.shouldShowOnboarding({ ...base, authFailed: true }), false);
  assert.equal(UI.shouldShowOnboarding({ ...base, dismissed: true }), false);
});

test('confirmChange confirms only page changes caused by this phone', () => {
  const sent = UI.trackNav(null, 'next', 1000);
  assert.deepEqual(sent, { next: [1000], prev: [] });

  assert.deepEqual(UI.confirmChange(sent, 3, 4, 1600), { confirmed: true, pending: null });
  // ラグが大きくても5秒までは反映とみなす
  assert.equal(UI.confirmChange(sent, 3, 4, 6000).confirmed, true);
  assert.deepEqual(UI.confirmChange(sent, 3, 4, 6001), { confirmed: false, pending: null });
  // 向きが違う、ページが変わらないときは出さない
  assert.equal(UI.confirmChange(sent, 4, 3, 1600).confirmed, false);
  assert.deepEqual(UI.confirmChange(sent, 3, 3, 1600), { confirmed: false, pending: sent });
  // 開始・終了をまたいだら、未確認の操作は捨てる
  assert.deepEqual(UI.confirmChange(sent, 0, 1, 1600), { confirmed: false, pending: null });
  assert.deepEqual(UI.confirmChange(sent, 3, 0, 1600), { confirmed: false, pending: null });
  // PC だけで操作した場合
  assert.equal(UI.confirmChange(null, 3, 4, 1600).confirmed, false);
});

test('confirmChange expires each press on its own', () => {
  let pending = UI.trackNav(null, 'next', 1000);
  pending = UI.trackNav(pending, 'next', 4000);
  // 後の操作が、前の操作の期限を延ばさない
  assert.deepEqual(UI.confirmChange(pending, 3, 4, 7000), { confirmed: true, pending: null });

  pending = UI.trackNav(UI.trackNav(null, 'next', 1000), 'next', 1400);
  const first = UI.confirmChange(pending, 3, 4, 1600);
  assert.deepEqual(first, { confirmed: true, pending: { next: [1400], prev: [] } });
  assert.deepEqual(UI.confirmChange(first.pending, 4, 5, 2000), { confirmed: true, pending: null });
  assert.deepEqual(UI.confirmChange(pending, 3, 5, 1600), { confirmed: true, pending: null });
});

test('confirmChange keeps both directions while the PC is lagging', () => {
  let pending = UI.trackNav(UI.trackNav(null, 'next', 1000), 'next', 1400);
  pending = UI.trackNav(pending, 'prev', 1500);
  const result = UI.confirmChange(pending, 3, 4, 1800);
  assert.equal(result.confirmed, true);
  assert.deepEqual(result.pending, { next: [1400], prev: [1500] });
});

test('expectedPage includes presses the PC has not applied yet', () => {
  const pending = UI.trackNav(null, 'next', 1000);
  assert.equal(UI.expectedPage(pending, 1, 1500), 2);
  assert.equal(UI.expectedPage(pending, 1, 7000), 1);
  assert.equal(UI.expectedPage(null, 3, 1500), 3);
});
