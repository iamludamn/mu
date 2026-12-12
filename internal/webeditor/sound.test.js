import assert from 'node:assert/strict';
import test from 'node:test';
import {listenForKeySounds} from './sound.js';

function keyboard() {
  const target = new EventTarget(), sounds = [];
  const listener = listenForKeySounds(target, kind => sounds.push(kind));
  const send = (type, fields) => target.dispatchEvent(Object.assign(new Event(type), fields));
  const key = (key, fields) => send('keydown', {key, ...fields});
  const update = data => send('compositionupdate', {data});
  return {sounds, send, key, update, listener};
}

test('pinyin keydown, preedit and candidate selection play once per key', () => {
  const {sounds, send, key, update} = keyboard();
  key('n');
  send('compositionstart');
  update('n');
  send('keyup');
  key('Process', {code:'KeyI', keyCode:229});
  update('ni');
  update('ni');
  send('keyup');
  key('Process', {code:'Space', keyCode:229});
  update('你');
  send('compositionend');
  assert.deepEqual(sounds, ['normal', 'normal', 'space']);
});

test('preedit without usable key events ignores duplicates, conversion and cancellation', () => {
  const {sounds, send, key, update} = keyboard();
  key('Unidentified', {keyCode:229});
  update('n');
  update('ni');
  update('ni');
  update('n');
  send('blur');
  update('n');
  update('你');
  send('compositionend');
  update('n');
  update('');
  send('compositionend');
  assert.deepEqual(sounds, ['normal', 'normal', 'backspace', 'normal', 'normal']);
});

test('shortcuts, navigation and events after destroy are silent', () => {
  const {sounds, key, listener} = keyboard();
  key('a', {metaKey:true});
  key('v', {ctrlKey:true});
  key('x', {altKey:true});
  key('ArrowUp');
  key('Process', {code:'ArrowDown', keyCode:229});
  key('Enter', {synthetic:true});
  key('A', {shiftKey:true});
  key('Tab');
  key('Enter');
  key('Backspace');
  key('Process', {code:'Delete', keyCode:229});
  listener.destroy();
  key('a');
  assert.deepEqual(sounds, ['normal', 'space', 'enter', 'backspace', 'backspace']);
});
