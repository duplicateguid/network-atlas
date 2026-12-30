// The note about a device. What the user is typing is never replaced by a live
// update, and is kept when the view is left without saving.

import { button, el, panel } from '../../components.js';

const longestNote = 4000; // maxNote of internal/server
const drafts = new Map(); // by device id

/** A text field ends its lines with \n, whatever was stored. */
const normalised = (note) => (note ?? '').replace(/\r\n?/g, '\n');

/** Returns { node, update(note), leave(), discard() }. onSave(text) resolves with true once it is stored. */
export function createNote(id, onSave) {
  let stored = '';
  const input = el('textarea', { id: 'device-note', class: 'field', rows: 4, maxlength: longestNote, oninput: () => showActions() });
  const save = button('Save note', () => send(), { kind: 'primary' });
  const actions = el('div', { class: 'row', hidden: true }, save, button('Discard', () => reset()));
  const node = panel({ class: 'stack tight' },
    el('h2', null, el('label', { for: 'device-note' }, 'Note')),
    el('div', null, input), actions); // a textarea counts as :empty, which a stack hides

  const isChanged = () => input.value !== stored;
  function showActions() {
    actions.hidden = !isChanged();
  }
  function reset() {
    input.value = stored;
    showActions();
    input.focus();
  }
  async function send() {
    const sent = input.value;
    save.disabled = true;
    const saved = await onSave(sent);
    save.disabled = false;
    // The server trims it. Take that over unless the user has typed on.
    if (saved && input.value === sent) reset();
  }

  function update(note) {
    const untouched = !isChanged();
    stored = normalised(note);
    if (drafts.has(id)) {
      input.value = drafts.get(id);
      drafts.delete(id);
    } else if (untouched) {
      input.value = stored;
    }
    showActions();
  }
  function leave() {
    if (isChanged()) drafts.set(id, input.value);
  }
  function discard() {
    input.value = stored;
  }
  return { node, update, leave, discard };
}
