// Keeps the focus on the same thing when a live update redraws a list. The
// controls carry a data-key, and the rows they are in a data-row and a tabindex.

import { redraw } from '../../components.js';

const keyAttribute = 'data-key';
const rowAttribute = 'data-row';

const find = (parent, attribute, value) =>
  value && [...parent.querySelectorAll(`[${attribute}]`)].find((node) => node.getAttribute(attribute) === value);

/** Focuses the row with an id, or else fallback. */
export function focusRow(parent, id, fallback) {
  (find(parent, rowAttribute, id) ?? fallback).focus({ preventScroll: true });
}

/**
 * redraw restores the focus by position, which after an update can be the
 * button of another device. Put it on the same control, or else on its row, or
 * else on fallback, so that a second key press never acts on something else.
 */
export function redrawKeyed(parent, children, fallback) {
  const active = document.activeElement;
  const held = parent.contains(active);
  const key = held && active.getAttribute(keyAttribute);
  const row = held && active.closest(`[${rowAttribute}]`)?.getAttribute(rowAttribute);
  redraw(parent, children);
  if (!held) return;
  const same = find(parent, keyAttribute, key);
  if (same) same.focus({ preventScroll: true });
  else focusRow(parent, row, fallback);
}
