// Questions that need an answer before something happens.

import { button, el, panel } from './components.js';

/** Shows a dialog and resolves with the value given to close, or null when dismissed. */
function ask(title, build, describedBy) {
  return new Promise((resolve) => {
    let answer = null;
    const dialog = el('dialog', { class: 'dialog', 'aria-label': title, 'aria-describedby': describedBy });
    const close = (value) => {
      answer = value;
      dialog.close();
    };
    dialog.append(panel({ class: 'stack' }, el('h2', null, title), build(close)));
    dialog.addEventListener('close', () => {
      dialog.remove();
      resolve(answer);
    });
    document.body.append(dialog);
    dialog.showModal();
    // The focus alone puts the cursor before a value that is already there.
    dialog.querySelector('input')?.select();
  });
}

const actions = (close, submit, cancel) =>
  el('div', { class: 'row' }, submit, button('Cancel', () => close(null), cancel));

const messageId = 'dialog-message';

/**
 * Asks for a line of text. Resolves with the trimmed text, which may be empty,
 * or null when cancelled. options is a list of values to offer.
 */
export function askText({ title, label, value = '', placeholder, hint, submit = 'Save', options = [], maxLength = 200 }) {
  return ask(title, (close) => {
    const listId = options.length ? 'dialog-options' : undefined;
    const input = el('input', { class: 'field', type: 'text', value, placeholder, list: listId, autocomplete: 'off', maxlength: maxLength, autofocus: true });
    const send = (event) => {
      event.preventDefault();
      close(input.value.trim());
    };
    return el('form', { class: 'stack', onsubmit: send },
      el('label', { class: 'stack tight' }, el('span', { class: 'label' }, label), input),
      listId && el('datalist', { id: listId }, options.map((option) => el('option', { value: option }))),
      hint && el('span', { class: 'dim' }, hint),
      actions(close, el('button', { type: 'submit', class: 'btn primary' }, submit)));
  });
}

/**
 * Asks before something that cannot be undone. Resolves with true or false.
 * Cancel has the focus, so that a held Enter does not agree.
 */
export const confirm = async ({ title, text, submit, kind = 'danger' }) =>
  Boolean(await ask(title, (close) => [
    el('p', { id: messageId, class: 'dim' }, text),
    actions(close, button(submit, () => close(true), { kind }), { autofocus: true }),
  ], messageId));
