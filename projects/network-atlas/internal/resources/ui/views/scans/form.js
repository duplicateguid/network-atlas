// A form for one section of the settings, with Save and Discard once something
// in it differs from what is stored.

import { button, el } from '../../components.js';
import { createDraft } from './draft.js';

const changedText = 'These settings changed elsewhere while you were editing. Saving replaces them; Discard shows them.';

/** Keeps a button in place and focusable while its action cannot start. */
export const setBusy = (node, busy) => node.setAttribute('aria-disabled', String(busy));
const isBusy = (node) => node.getAttribute('aria-disabled') === 'true';
/** A button that does nothing while it is busy. */
export function action(label, run, options) {
  const node = button(label, () => !isBusy(node) && run(), options);
  return node;
}

/** A labelled control. It stays the same node for as long as the view is shown. */
export const field = (label, control, extra) =>
  el('label', { class: 'setting' }, el('span', null, label), el('span', { class: 'row setting-control' }, control, extra));
export const checkbox = (label, control) => el('label', { class: 'setting-check' }, control, el('span', null, label));

/**
 * section is "schedule" or "ai"; read and compose are those of createDraft.
 * controls maps the names of the values to their input or select. check(values)
 * returns what is wrong with them, or ''. onSave(patch) resolves with whether
 * they were saved. onEdit(name, draft) runs after the user changed one.
 *
 * Returns { node, draft, show, update(settings, savedSection) }. savedSection names
 * the section that the settings are the answer to a save of, if they are one.
 */
export function createForm({ section, label, read, compose, controls, check, body, onSave, onEdit = () => {} }) {
  const draft = createDraft({ read, compose });
  let sending = false;
  let saved = false;

  const status = el('p', { class: 'small flush', role: 'status' });
  const save = el('button', { type: 'submit', class: 'btn primary' }, 'Save');
  const actions = el('div', { class: 'row', hidden: true }, save, button('Discard', () => discard()));
  const node = el('form', { class: 'stack tight', 'aria-label': label, tabindex: '-1', novalidate: true, onsubmit: send },
    body, el('div', null, status), actions);

  const property = (control) => (control.getAttribute('type') === 'checkbox' ? 'checked' : 'value');

  function statusText() {
    const problem = check(draft.values());
    if (problem) return { text: problem, tone: 'tone-amber' };
    if (draft.outdated()) return { text: changedText, tone: 'tone-amber' };
    if (draft.dirty()) return { text: 'Not saved yet', tone: 'dim' };
    return { text: saved ? 'Saved' : '', tone: 'dim' };
  }

  /** Brings the controls in line with the draft, without touching those that are. */
  function show() {
    const values = draft.values();
    for (const [name, control] of Object.entries(controls)) {
      const key = property(control);
      if (control[key] !== values[name]) control[key] = values[name];
    }
    const { text, tone } = statusText();
    if (status.textContent !== text) status.textContent = text;
    status.setAttribute('class', `small flush ${tone}`);
    const idle = !draft.dirty() && !check(values);
    // The buttons go away, so the focus must not go with them.
    if (idle && actions.contains(document.activeElement)) node.focus({ preventScroll: true });
    actions.hidden = idle;
    setBusy(save, sending || Boolean(check(values)) || !draft.dirty());
  }

  function edit(name, value) {
    saved = false;
    draft.set(name, value);
    onEdit(name, draft);
    show();
  }

  function discard() {
    draft.discard();
    onEdit('', draft);
    show();
  }

  async function send(event) {
    event.preventDefault();
    if (isBusy(save) || sending) return;
    sending = true;
    const patch = draft.patch();
    draft.hold(true);
    show();
    const done = await onSave({ [section]: patch });
    draft.hold(false);
    sending = false;
    saved = done;
    show();
  }

  function update(settings, savedSection) {
    draft.update(settings[section], savedSection === section);
    show();
  }

  for (const [name, control] of Object.entries(controls)) {
    const key = property(control);
    control.addEventListener(key === 'checked' || control.localName === 'select' ? 'change' : 'input', () => edit(name, control[key]));
  }
  setBusy(save, true);
  return { node, draft, show, update };
}
