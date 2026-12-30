// The note about a device. What the user is typing is never replaced by a live
// update, and is kept when the view is left without saving.

import { button, el, panel } from '../../components.js';

const longestNote = 4000; // maxNote of internal/server
const savedText = 'Note saved';
const changedText = 'The stored note changed while you were editing. Saving replaces it; Discard shows it.';
const drafts = new Map(); // by device id: { text, base: the stored note it was typed over }

/** A text field ends its lines with \n, whatever was stored. */
const normalised = (note) => (note ?? '').replace(/\r\n?/g, '\n');

/**
 * Returns { node, update(note), leave(), discard(), kept() }. onSave(text)
 * resolves with true once it is stored.
 */
export function createNote(id, onSave) {
  let stored = '';
  let loaded = false;
  let sending = null; // the text of the save that is running
  let saved = false; // whether to say that it was
  let changed = false; // whether someone else changed the note under this edit
  const input = el('textarea', { id: 'device-note', class: 'field', rows: 4, maxlength: longestNote, oninput: () => typed() });
  const status = el('p', { class: 'dim small flush', role: 'status' });
  const save = button('Save note', () => send(), { kind: 'primary' });
  const actions = el('div', { class: 'row', hidden: true }, save, button('Discard', () => reset()));
  const node = panel({ class: 'stack tight' },
    el('h2', null, el('label', { for: 'device-note' }, 'Note')),
    el('div', null, input, status), actions); // a textarea counts as :empty, which a stack hides

  const isChanged = () => input.value !== stored;
  function showState() {
    actions.hidden = !isChanged();
    const text = (changed && isChanged() && changedText) || (saved && savedText) || '';
    if (status.textContent !== text) status.textContent = text;
  }
  function typed() {
    saved = false;
    showState();
  }
  function reset() {
    input.value = stored;
    changed = false;
    showState();
    input.focus();
  }
  async function send() {
    sending = input.value;
    save.disabled = true;
    const sent = sending;
    const stuck = !(await onSave(sent));
    sending = null;
    save.disabled = false;
    if (stuck) return;
    saved = true;
    changed = false;
    // The server trims it. Take that over unless the user has typed on.
    if (input.value === sent) reset();
    else showState();
  }

  /** Whether the stored note is now one that neither this view nor its save put there. */
  const isForeign = (before) => stored !== before && stored !== sending?.trim();

  function update(note) {
    const untouched = !isChanged();
    const draft = drafts.get(id);
    const before = draft ? draft.base : stored;
    stored = normalised(note);
    if (draft) {
      input.value = draft.text;
      drafts.delete(id);
    } else if (untouched) {
      input.value = stored;
    }
    if ((draft || (loaded && !untouched)) && isForeign(before)) changed = true;
    loaded = true;
    showState();
  }
  function leave() {
    if (isChanged()) drafts.set(id, { text: input.value, base: stored });
  }
  function discard() {
    input.value = stored;
    drafts.delete(id);
  }
  /** For when the device is gone: the unsaved text, to be copied, or null. */
  function kept() {
    const text = drafts.get(id)?.text ?? (isChanged() ? input.value : null);
    if (text === null) return null;
    const copy = el('textarea', { id: 'device-note', class: 'field', rows: 6, readonly: true });
    copy.value = text;
    return panel({ class: 'stack tight' },
      el('h2', null, el('label', { for: 'device-note' }, 'Your unsaved note')),
      el('div', null, copy));
  }
  return { node, update, leave, discard, kept };
}
