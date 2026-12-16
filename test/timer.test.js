'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const T = require('../internal/server/web/timer.js');

test('starts running from zero', () => {
  const s = T.create(1000);
  assert.equal(s.running, true);
  assert.equal(T.elapsed(s, 1000), 0);
  assert.equal(T.elapsed(s, 6000), 5000);
});

test('pause keeps the elapsed time and resume continues from it', () => {
  let s = T.pause(T.create(0), 3000);
  assert.equal(s.running, false);
  assert.equal(T.elapsed(s, 99000), 3000);
  assert.equal(T.elapsed(T.pause(s, 50000), 99000), 3000);
  s = T.resume(s, 10000);
  assert.equal(T.elapsed(s, 12000), 5000);
  assert.equal(T.elapsed(T.resume(s, 11000), 12000), 5000);
});

test('reset goes to zero and keeps running or paused', () => {
  assert.equal(T.elapsed(T.reset(T.create(0), 5000), 7000), 2000);
  const p = T.reset(T.pause(T.create(0), 3000), 5000);
  assert.equal(p.running, false);
  assert.equal(T.elapsed(p, 9000), 0);
});

test('survives a JSON round trip', () => {
  const s = JSON.parse(JSON.stringify(T.create(0)));
  assert.equal(T.elapsed(s, 2000), 2000);
});

test('format', () => {
  assert.equal(T.format(0), '00:00');
  assert.equal(T.format(65999), '01:05');
  assert.equal(T.format(3600000), '60:00');
});
