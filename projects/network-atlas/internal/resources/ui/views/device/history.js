// A device's history as sentences. No DOM here.

import { changeText, typeLabel } from '../../device-info.js';
import { fieldLabel, splitTags } from './facts.js';

function tagsText({ from, to }) {
  const [before, after] = [splitTags(from), splitTags(to)];
  const added = after.filter((tag) => !before.includes(tag));
  const removed = before.filter((tag) => !after.includes(tag));
  const parts = [];
  if (added.length) parts.push(`tagged it ${added.join(', ')}`);
  if (removed.length) parts.push(`removed the ${removed.length === 1 ? 'tag' : 'tags'} ${removed.join(', ')}`);
  return `You ${parts.join(' and ') || 'changed the tags'}`;
}

function editText(change) {
  const { field, from, to } = change;
  if (field === 'tags') return tagsText(change);
  // A note can be long, and the current one is on the same page.
  if (field === 'note') return to ? `You ${from ? 'changed' : 'wrote'} the note` : 'You removed the note';
  const name = fieldLabel(field).toLowerCase();
  const text = (value) => (field === 'type' ? typeLabel(value) : value);
  if (!to) return `You removed the ${name}${from ? ` ${text(from)}` : ''}`;
  return from ? `You changed the ${name} from ${text(from)} to ${text(to)}` : `You set the ${name} to ${text(to)}`;
}

/** Unlike the changes feed, a device's history includes the user's own edits. */
export const historyText = (change) => (change.kind === 'edited' ? editText(change) : changeText(change));
