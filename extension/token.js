'use strict';

const TOKEN_PATTERN = /^[A-Za-z0-9_-]{32,200}$/;

function isToken(text) {
  if (typeof text !== 'string') {
    return false;
  }
  return TOKEN_PATTERN.test(text.trim());
}

globalThis.isToken = isToken;

if (typeof module !== 'undefined') {
  module.exports = { isToken };
}
