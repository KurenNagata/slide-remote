'use strict';

const { describe, it } = require('node:test');
const assert = require('node:assert/strict');
const { isToken } = require('../extension/token.js');

describe('isToken', () => {
  it('exports isToken on both module.exports and globalThis', () => {
    assert.equal(typeof isToken, 'function');
    assert.equal(globalThis.isToken, isToken);
  });

  it('returns true for valid tokens of length 32 to 200', () => {
    assert.equal(isToken('a'.repeat(32)), true);
    assert.equal(isToken('Z'.repeat(200)), true);
    assert.equal(isToken('AbCdEf0123456789_-AbCdEf0123456789_-'), true);
  });

  it('trims leading and trailing whitespace before validating', () => {
    assert.equal(isToken('  ' + 'a'.repeat(32) + '  '), true);
    assert.equal(isToken('\t\r\n' + 'A1_-'.repeat(8) + '\n\t'), true);
  });

  it('returns false for invalid length or empty strings', () => {
    assert.equal(isToken(''), false);
    assert.equal(isToken(' '.repeat(40)), false);
    assert.equal(isToken('a'.repeat(31)), false);
    assert.equal(isToken('a'.repeat(201)), false);
    assert.equal(isToken(' ' + 'a'.repeat(31) + ' '), false);
  });

  it('returns false when disallowed characters are present', () => {
    assert.equal(isToken('a'.repeat(16) + ' ' + 'a'.repeat(16)), false);
    assert.equal(isToken('a'.repeat(31) + '.'), false);
    assert.equal(isToken('a'.repeat(31) + '+'), false);
    assert.equal(isToken('a'.repeat(31) + '/'), false);
    assert.equal(isToken('a'.repeat(31) + '='), false);
    assert.equal(isToken('あ'.repeat(32)), false);
  });

  it('returns false for non-string values', () => {
    assert.equal(isToken(null), false);
    assert.equal(isToken(undefined), false);
    assert.equal(isToken(12345), false);
    assert.equal(isToken(true), false);
    assert.equal(isToken(false), false);
    assert.equal(isToken({}), false);
    assert.equal(isToken([]), false);
    assert.equal(isToken(['a'.repeat(32)]), false);
  });
});
