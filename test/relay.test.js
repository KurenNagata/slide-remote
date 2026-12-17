'use strict';

const { describe, it } = require('node:test');
const assert = require('node:assert/strict');
const { createRelay } = require('../extension/relay.js');

function createFakePort() {
  const messageListeners = [];
  const disconnectListeners = [];
  const posted = [];
  let disconnected = false;

  return {
    posted,
    postMessage(msg) {
      if (disconnected) {
        throw new Error('port is disconnected');
      }
      posted.push(msg);
    },
    onMessage: {
      addListener(fn) {
        messageListeners.push(fn);
      },
    },
    onDisconnect: {
      addListener(fn) {
        disconnectListeners.push(fn);
      },
    },
    emitMessage(msg) {
      for (const fn of messageListeners) {
        fn(msg);
      }
    },
    disconnect() {
      disconnected = true;
      for (const fn of disconnectListeners) {
        fn();
      }
    },
  };
}

function createFakeSocket(url) {
  const sent = [];
  const sock = {
    url,
    sent,
    closed: false,
    onopen: null,
    onmessage: null,
    onclose: null,
    send(data) {
      assert.equal(typeof data, 'string', 'socket.send must be called with a JSON string');
      sent.push(JSON.parse(data));
    },
    close() {
      sock.closed = true;
    },
    open() {
      if (sock.onopen) {
        sock.onopen();
      }
    },
    receive(obj) {
      if (sock.onmessage) {
        sock.onmessage({ data: JSON.stringify(obj) });
      }
    },
    triggerClose(code = 1006) {
      sock.closed = true;
      if (sock.onclose) {
        sock.onclose({ code });
      }
    },
  };
  return sock;
}

async function flushMicrotasks() {
  for (let i = 0; i < 5; i++) {
    await Promise.resolve();
  }
}

function createFakeTimers() {
  let nextId = 1;
  const active = new Map();
  const cleared = [];

  return {
    active,
    cleared,
    setInterval(fn, ms) {
      const id = nextId++;
      active.set(id, { id, fn, ms });
      return id;
    },
    clearInterval(id) {
      cleared.push(id);
      active.delete(id);
    },
    tickAll() {
      for (const entry of Array.from(active.values())) {
        if (active.has(entry.id)) {
          entry.fn();
        }
      }
    },
  };
}

describe('createRelay', () => {
  it('exports createRelay on both module.exports and globalThis', () => {
    assert.equal(typeof createRelay, 'function');
    assert.equal(globalThis.createRelay, createRelay);
  });

  it('connects with default port 8766, sends auth on open, and flushes latest state on ready', async () => {
    let nowMs = 10000;
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'secret-token' };
      },
      now: () => nowMs,
    });

    const p1 = createFakePort();
    relay.addPort(p1);
    const st1 = { type: 'state', title: 'Slide 1', note: 'Note 1', page: 1, total: 3 };
    p1.emitMessage(st1);
    await flushMicrotasks();

    assert.equal(sockets.length, 1);
    assert.equal(sockets[0].url, 'ws://127.0.0.1:8766/ext');
    assert.deepEqual(sockets[0].sent, []);

    sockets[0].open();
    assert.deepEqual(sockets[0].sent, [{ type: 'auth', token: 'secret-token' }]);

    // ready 前に届いた新しい状態も ready 後に最新が送られる
    const st2 = { type: 'state', title: 'Slide 2', note: 'Note 2', page: 2, total: 3 };
    p1.emitMessage(st2);
    assert.equal(sockets[0].sent.length, 1);

    sockets[0].receive({ type: 'ready' });
    assert.deepEqual(sockets[0].sent, [
      { type: 'auth', token: 'secret-token' },
      st2,
    ]);
  });

  it('uses custom port from settings', async () => {
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 9123 };
      },
      now: () => 10000,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 1 });
    await flushMicrotasks();

    assert.equal(sockets.length, 1);
    assert.equal(sockets[0].url, 'ws://127.0.0.1:9123/ext');
  });

  it('does not connect when token is empty', async () => {
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: '', port: 8766 };
      },
      now: () => 10000,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 1 });
    await flushMicrotasks();

    assert.equal(sockets.length, 0);
  });

  it('throttles reconnect attempts to at least 2 seconds', async () => {
    let nowMs = 10000;
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    sockets[0].triggerClose(1006);

    // 前の試行から 2 秒未満なら再接続しない
    nowMs = 11999;
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    // 2 秒以上経てば再接続する
    nowMs = 12000;
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();
    assert.equal(sockets.length, 2);
  });

  it('creates only one socket even when multiple messages arrive while getSettings is pending', async () => {
    let resolveSettings;
    const settingsPromise = new Promise((resolve) => {
      resolveSettings = resolve;
    });
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      getSettings: () => settingsPromise,
      now: () => 10000,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T1', note: '', page: 1, total: 3 });
    p.emitMessage({ type: 'state', title: 'T2', note: '', page: 2, total: 3 });
    p.emitMessage({ type: 'state', title: 'T3', note: '', page: 3, total: 3 });

    resolveSettings({ token: 'tok', port: 8766 });
    await flushMicrotasks();

    assert.equal(sockets.length, 1);
  });

  it('selects the most recently added port for state and commands', async () => {
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => 10000,
    });

    const p1 = createFakePort();
    relay.addPort(p1);
    const s1 = { type: 'state', title: 'P1', note: '', page: 1, total: 5 };
    p1.emitMessage(s1);
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });
    sockets[0].sent.length = 0;

    // p2 を後から追加すると p2 が選ばれる
    const p2 = createFakePort();
    relay.addPort(p2);

    // 選ばれていない p1 の state は送られない
    p1.emitMessage({ type: 'state', title: 'P1-new', note: '', page: 2, total: 5 });
    assert.deepEqual(sockets[0].sent, []);

    // 選ばれている p2 の state は送られる
    const s2 = { type: 'state', title: 'P2', note: '', page: 1, total: 2 };
    p2.emitMessage(s2);
    assert.deepEqual(sockets[0].sent, [s2]);

    // サーバーからの命令は選ばれている p2 にだけ届く
    sockets[0].receive({ type: 'next' });
    sockets[0].receive({ type: 'prev' });
    assert.deepEqual(p1.posted, []);
    assert.deepEqual(p2.posted, [{ type: 'next' }, { type: 'prev' }]);
  });

  it('falls back to remaining port state on disconnect and sends gone when all ports disconnect', async () => {
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => 10000,
    });

    const p1 = createFakePort();
    const p2 = createFakePort();
    relay.addPort(p1);
    const p1State = { type: 'state', title: 'P1', note: 'N1', page: 2, total: 4 };
    p1.emitMessage(p1State);
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });

    relay.addPort(p2);
    const p2State = { type: 'state', title: 'P2', note: 'N2', page: 1, total: 3 };
    p2.emitMessage(p2State);
    sockets[0].sent.length = 0;

    // 選ばれていた p2 が切れると p1 の直近の状態を送る
    p2.disconnect();
    assert.deepEqual(sockets[0].sent, [p1State]);

    // 命令も p1 へ届くようになる
    sockets[0].receive({ type: 'next' });
    assert.deepEqual(p1.posted, [{ type: 'next' }]);

    // 残りの p1 も切れると gone を送る
    sockets[0].sent.length = 0;
    p1.disconnect();
    assert.deepEqual(sockets[0].sent, [{ type: 'gone' }]);
  });

  it('sends ping on port message when at least 20 seconds have passed since last ping', async () => {
    let nowMs = 10000;
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
    });

    const p = createFakePort();
    relay.addPort(p);
    const st = { type: 'state', title: 'T', note: '', page: 1, total: 3 };
    p.emitMessage(st);
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });
    sockets[0].sent.length = 0;

    // 19.999 秒後 -> ping は送らない
    nowMs = 29999;
    p.emitMessage(st);
    assert.equal(sockets[0].sent.filter((m) => m.type === 'ping').length, 0);

    // 20 秒経過 -> ping を送る
    nowMs = 30000;
    p.emitMessage(st);
    assert.equal(sockets[0].sent.filter((m) => m.type === 'ping').length, 1);

    // 前の ping から 19.999 秒後 -> まだ送らない
    nowMs = 49999;
    p.emitMessage(st);
    assert.equal(sockets[0].sent.filter((m) => m.type === 'ping').length, 1);

    // 前の ping から 20 秒後 -> 2回目の ping を送る
    nowMs = 50000;
    p.emitMessage(st);
    assert.equal(sockets[0].sent.filter((m) => m.type === 'ping').length, 2);
  });

  it('stops reconnecting after close code 4001 until settingsChanged is called', async () => {
    let nowMs = 10000;
    let currentSettings = { token: 'bad-token', port: 8766 };
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return currentSettings;
      },
      now: () => nowMs,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    sockets[0].open();
    sockets[0].triggerClose(4001);

    // 十分時間が経っても 4001 の後は再接続しない
    nowMs = 20000;
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    // settingsChanged() 後は新しい設定で再接続できる
    currentSettings = { token: 'good-token', port: 8766 };
    relay.settingsChanged();
    nowMs = 23000;
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();
    assert.equal(sockets.length, 2);

    sockets[1].open();
    assert.deepEqual(sockets[1].sent, [{ type: 'auth', token: 'good-token' }]);
  });

  it('settingsChanged closes active socket and allows reconnecting with new settings', async () => {
    let nowMs = 10000;
    let currentSettings = { token: 'tok1', port: 8766 };
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return currentSettings;
      },
      now: () => nowMs,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();
    sockets[0].open();
    sockets[0].receive({ type: 'ready' });

    currentSettings = { token: 'tok2', port: 8767 };
    relay.settingsChanged();
    assert.equal(sockets[0].closed, true);

    nowMs = 13000;
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 2, total: 2 });
    await flushMicrotasks();

    assert.equal(sockets.length, 2);
    assert.equal(sockets[1].url, 'ws://127.0.0.1:8767/ext');
    sockets[1].open();
    assert.deepEqual(sockets[1].sent, [{ type: 'auth', token: 'tok2' }]);
  });

  it('starts a 20000ms ping interval on ready and stops it on socket close', async () => {
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => 10000,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();

    sockets[0].open();
    assert.equal(timers.active.size, 0);

    sockets[0].receive({ type: 'ready' });
    assert.equal(timers.active.size, 1);
    const [entry] = Array.from(timers.active.values());
    assert.equal(entry.ms, 20000);

    sockets[0].sent.length = 0;
    timers.tickAll();
    timers.tickAll();
    assert.deepEqual(sockets[0].sent, [{ type: 'ping' }, { type: 'ping' }]);

    sockets[0].triggerClose(1006);
    assert.equal(timers.active.size, 0);
  });

  it('stops ping interval on settingsChanged', async () => {
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => 10000,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });
    assert.equal(timers.active.size, 1);

    relay.settingsChanged();
    assert.equal(timers.active.size, 0);
  });

  it('stops ping interval when relay closes socket on last port disconnect', async () => {
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => 10000,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });
    assert.equal(timers.active.size, 1);

    p.disconnect();
    assert.equal(timers.active.size, 0);
  });

  it('does not connect if all ports disconnect before getSettings resolves', async () => {
    let resolveSettings;
    const settingsPromise = new Promise((resolve) => {
      resolveSettings = resolve;
    });
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      getSettings: () => settingsPromise,
      now: () => 10000,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 2 });
    p.disconnect();

    resolveSettings({ token: 'tok', port: 8766 });
    await flushMicrotasks();

    assert.equal(sockets.length, 0);
  });

  it('sends gone then closes socket when last port disconnects while ready, and allows reconnect after 2s', async () => {
    let nowMs = 10000;
    const timers = createFakeTimers();
    const sockets = [];
    const order = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        const origSend = s.send;
        const origClose = s.close;
        s.send = (data) => {
          const parsed = JSON.parse(data);
          if (parsed.type === 'gone') {
            order.push('gone');
          }
          origSend(data);
        };
        s.close = () => {
          order.push('close');
          origClose();
        };
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p1 = createFakePort();
    relay.addPort(p1);
    const st = { type: 'state', title: 'T', note: '', page: 1, total: 2 };
    p1.emitMessage(st);
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });
    sockets[0].sent.length = 0;

    p1.disconnect();
    assert.deepEqual(sockets[0].sent, [{ type: 'gone' }]);
    assert.equal(sockets[0].closed, true);
    assert.deepEqual(order, ['gone', 'close']);

    // 新しい Port から 2 秒未満では再接続しない
    const p2 = createFakePort();
    relay.addPort(p2);
    nowMs = 11999;
    p2.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    // 2 秒以上経てば再接続できる
    nowMs = 12000;
    p2.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 2);
  });

  it('closes socket without sending gone when last port disconnects before ready, and allows reconnect after 2s', async () => {
    let nowMs = 10000;
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p1 = createFakePort();
    relay.addPort(p1);
    const st = { type: 'state', title: 'T', note: '', page: 1, total: 2 };
    p1.emitMessage(st);
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].sent.length = 0;

    p1.disconnect();
    assert.deepEqual(sockets[0].sent, []);
    assert.equal(sockets[0].closed, true);

    const p2 = createFakePort();
    relay.addPort(p2);
    nowMs = 11999;
    p2.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    nowMs = 12000;
    p2.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 2);
  });

  it('sends gone when active port disconnects and remaining port has no state', async () => {
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => 10000,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p1 = createFakePort();
    const p2 = createFakePort();
    relay.addPort(p1);
    relay.addPort(p2);
    p2.emitMessage({ type: 'state', title: 'P2', note: '', page: 1, total: 3 });
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });
    sockets[0].sent.length = 0;

    p2.disconnect();
    assert.deepEqual(sockets[0].sent, [{ type: 'gone' }]);
    assert.equal(sockets[0].closed, false);
  });

  it('stops reconnecting after close code 4003 until settingsChanged is called', async () => {
    let nowMs = 10000;
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p = createFakePort();
    relay.addPort(p);
    const st = { type: 'state', title: 'T', note: '', page: 1, total: 2 };
    p.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });
    sockets[0].triggerClose(4003);

    nowMs = 20000;
    p.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    relay.settingsChanged();
    nowMs = 23000;
    p.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 2);
  });

  it('stops reconnecting after close code 4003 until addPort is called', async () => {
    let nowMs = 10000;
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    const p1 = createFakePort();
    relay.addPort(p1);
    const st = { type: 'state', title: 'T', note: '', page: 1, total: 2 };
    p1.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    sockets[0].open();
    sockets[0].receive({ type: 'ready' });
    sockets[0].triggerClose(4003);

    nowMs = 20000;
    p1.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 1);

    const p2 = createFakePort();
    relay.addPort(p2);
    nowMs = 23000;
    p2.emitMessage(st);
    await flushMicrotasks();
    assert.equal(sockets.length, 2);
  });

  it('calls onAuthFailed once on close code 4001 and not on other close codes', async () => {
    let nowMs = 10000;
    let authFailedCount = 0;
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
      onAuthFailed() {
        authFailedCount += 1;
      },
    });

    const p = createFakePort();
    relay.addPort(p);
    const st = { type: 'state', title: 'T', note: '', page: 1, total: 2 };
    p.emitMessage(st);
    await flushMicrotasks();

    sockets[0].open();
    sockets[0].triggerClose(1006);
    assert.equal(authFailedCount, 0);

    nowMs = 13000;
    p.emitMessage(st);
    await flushMicrotasks();

    sockets[1].open();
    sockets[1].triggerClose(4001);
    assert.equal(authFailedCount, 1);
  });

  it('reports status in priority order: auth-failed, no-presenter, connected, disconnected', async () => {
    let nowMs = 10000;
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
    });

    // Port が 0 個なら no-presenter
    assert.equal(relay.status(), 'no-presenter');

    // Port を追加したがまだ未接続なら disconnected
    const p1 = createFakePort();
    relay.addPort(p1);
    assert.equal(relay.status(), 'disconnected');

    const st = { type: 'state', title: 'T', note: '', page: 1, total: 2 };
    p1.emitMessage(st);
    await flushMicrotasks();

    // open だけではまだ ready ではないので disconnected
    sockets[0].open();
    assert.equal(relay.status(), 'disconnected');

    // ready 受信後は connected
    sockets[0].receive({ type: 'ready' });
    assert.equal(relay.status(), 'connected');

    // 通常切断後は Port が残っているので disconnected
    sockets[0].triggerClose(1006);
    assert.equal(relay.status(), 'disconnected');

    // 認証失敗(4001)後は auth-failed
    nowMs = 13000;
    p1.emitMessage(st);
    await flushMicrotasks();
    sockets[1].open();
    sockets[1].triggerClose(4001);
    assert.equal(relay.status(), 'auth-failed');

    // auth-failed は Port が 0 個になっても no-presenter より優先される
    p1.disconnect();
    assert.equal(relay.status(), 'auth-failed');

    // settingsChanged で認証失敗が解除され、Port 0 個なので no-presenter に戻る
    relay.settingsChanged();
    assert.equal(relay.status(), 'no-presenter');

    // 再接続して connected になり、全 Port 切断で no-presenter に戻る
    const p2 = createFakePort();
    relay.addPort(p2);
    nowMs = 16000;
    p2.emitMessage(st);
    await flushMicrotasks();
    sockets[2].open();
    sockets[2].receive({ type: 'ready' });
    assert.equal(relay.status(), 'connected');

    p2.disconnect();
    assert.equal(relay.status(), 'no-presenter');
  });

  it('calls onReady every time server ready message is received', async () => {
    let nowMs = 10000;
    let readyCount = 0;
    const timers = createFakeTimers();
    const sockets = [];
    const relay = createRelay({
      openSocket(url) {
        const s = createFakeSocket(url);
        sockets.push(s);
        return s;
      },
      async getSettings() {
        return { token: 'tok', port: 8766 };
      },
      now: () => nowMs,
      setInterval: timers.setInterval,
      clearInterval: timers.clearInterval,
      onReady() {
        readyCount += 1;
      },
    });

    const p = createFakePort();
    relay.addPort(p);
    const st = { type: 'state', title: 'T', note: '', page: 1, total: 2 };
    p.emitMessage(st);
    await flushMicrotasks();

    sockets[0].open();
    assert.equal(readyCount, 0);

    sockets[0].receive({ type: 'ready' });
    assert.equal(readyCount, 1);

    // 切断して再接続後、再度 ready を受けたらもう1回呼ばれる
    sockets[0].triggerClose(1006);
    nowMs = 13000;
    p.emitMessage(st);
    await flushMicrotasks();

    sockets[1].open();
    assert.equal(readyCount, 1);

    sockets[1].receive({ type: 'ready' });
    assert.equal(readyCount, 2);
  });
});

describe('createRelay status without a token', () => {
  it('reports no-token while a presenter is open and the token is empty', async () => {
    let settings = { token: '', port: 8766 };
    const relay = createRelay({
      openSocket: (url) => createFakeSocket(url),
      async getSettings() {
        return settings;
      },
      now: () => 10000,
    });
    const p = createFakePort();
    relay.addPort(p);
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 1 });
    await flushMicrotasks();
    assert.equal(relay.status(), 'no-token');

    settings = { token: 'tok', port: 8766 };
    relay.settingsChanged();
    p.emitMessage({ type: 'state', title: 'T', note: '', page: 1, total: 1 });
    await flushMicrotasks();
    assert.equal(relay.status(), 'disconnected');
  });
});
