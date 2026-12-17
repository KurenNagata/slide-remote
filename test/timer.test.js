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

test('view without target shows elapsed time', () => {
  assert.deepEqual(T.view(0, 0), {
    label: '経過',
    main: '00:00',
    side: '',
    tone: '',
  });
  assert.deepEqual(T.view(65999, 0), {
    label: '経過',
    main: '01:05',
    side: '',
    tone: '',
  });
  assert.deepEqual(T.view(6000000, 0), {
    label: '経過',
    main: '100:00',
    side: '',
    tone: '',
  });
});

test('view with target handles countdown and 60s/30s/0s boundaries', () => {
  // targetMin = 5 (300s)
  assert.deepEqual(T.view(239999, 5), {
    label: '残り',
    main: '01:01',
    side: '経過 03:59',
    tone: '',
  });
  // exact 60s remaining -> warn
  assert.deepEqual(T.view(240000, 5), {
    label: '残り',
    main: '01:00',
    side: '経過 04:00',
    tone: 'warn',
  });
  assert.deepEqual(T.view(269000, 5), {
    label: '残り',
    main: '00:31',
    side: '経過 04:29',
    tone: 'warn',
  });
  // exact 30s remaining -> danger
  assert.deepEqual(T.view(270000, 5), {
    label: '残り',
    main: '00:30',
    side: '経過 04:30',
    tone: 'danger',
  });
  assert.deepEqual(T.view(299000, 5), {
    label: '残り',
    main: '00:01',
    side: '経過 04:59',
    tone: 'danger',
  });
  // exact 0s remaining -> still 残り 00:00
  assert.deepEqual(T.view(300000, 5), {
    label: '残り',
    main: '00:00',
    side: '経過 05:00',
    tone: 'danger',
  });
  // sub-second floor still 0s remaining
  assert.deepEqual(T.view(300999, 5), {
    label: '残り',
    main: '00:00',
    side: '経過 05:00',
    tone: 'danger',
  });
});

test('view with target handles overtime', () => {
  assert.deepEqual(T.view(301000, 5), {
    label: '超過',
    main: '+00:01',
    side: '経過 05:01',
    tone: 'danger',
  });
  assert.deepEqual(T.view(365999, 5), {
    label: '超過',
    main: '+01:05',
    side: '経過 06:05',
    tone: 'danger',
  });
});
