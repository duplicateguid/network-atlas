import assert from 'node:assert/strict';
import { beforeEach, test } from 'node:test';

import { el } from '../ui/components.js';
import { onEscape } from '../ui/escape.js';
import { installDom } from './dom.js';

let main;
beforeEach(() => {
  installDom();
  main = el('main', { tabindex: -1 });
  document.body.append(main);
});

/** Listens, and counts how often the action ran. */
function listen() {
  const calls = { count: 0 };
  calls.stop = onEscape(() => { calls.count += 1; });
  return calls;
}

const press = (node, extra) => node.dispatch('keydown', { key: 'Escape', ...extra });

test('only a fresh Escape that nobody else took runs the action', () => {
  const calls = listen();
  const cases = [
    [{}, 1], [{ key: 'Enter' }, 0], [{ repeat: true }, 0], [{ isComposing: true }, 0], [{ defaultPrevented: true }, 0],
  ];
  for (const [extra, want] of cases) {
    calls.count = 0;
    press(main, extra);
    assert.equal(calls.count, want);
  }
});

test('an open dialog keeps the key, until it is closed', () => {
  const calls = listen();
  const dialog = el('dialog', null);
  document.body.append(dialog);
  dialog.showModal();
  press(dialog);
  assert.equal(calls.count, 0);
  dialog.close();
  press(main);
  assert.equal(calls.count, 1);
});

test('in a field it only leaves the field', () => {
  const calls = listen();
  for (const tag of ['input', 'textarea', 'select']) {
    const field = el(tag, null);
    main.append(field);
    field.focus();
    const event = press(field);
    assert.equal(calls.count, 0);
    assert.ok(event.defaultPrevented);
    assert.equal(document.activeElement, main);
  }
});

test('without a main the field is still left', () => {
  listen();
  main.remove();
  const field = el('input', null);
  document.body.append(field);
  field.focus();
  press(field);
  assert.equal(document.activeElement, document.body);
});

test('it stops listening when told to', () => {
  const calls = listen();
  calls.stop();
  press(main);
  assert.equal(calls.count, 0);
});
