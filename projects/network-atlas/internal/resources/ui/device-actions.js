// The changes a user makes to a device, shared by the views that offer them.
// context is the one a view gets from the shell. Each function resolves with
// the PATCH response, whose device the view takes over, or with undefined when
// nothing was sent or the request failed. ask stands in for the dialog in tests.

import * as api from './api.js';
import { displayName } from './device-info.js';
import { askText } from './dialog.js';

/** The most characters the server takes for a name, a type or a tag. */
export const labelLimit = 100;

export async function saveEdit(context, id, change) {
  const response = await context.attempt(() => api.editDevice(id, change));
  if (response) context.setNetwork(response.network);
  return response;
}

/** Only the user's own name is edited; the discovered one is just the placeholder. */
export async function renameDevice(context, device, ask = askText) {
  const current = device.name ?? '';
  const name = await ask({
    title: 'Rename', label: 'Name', value: current, placeholder: displayName({ ...device, name: '' }),
    maxLength: labelLimit,
    hint: 'Your name wins over anything discovered. Leave it empty to show the discovered name again.',
  });
  if (name === null || name === current) return undefined;
  return saveEdit(context, device.id, { name });
}

/** devices are those whose tags are offered. */
export async function addTags(context, device, devices = [], ask = askText) {
  const options = [...new Set(devices.flatMap((known) => known.tags ?? []))];
  const answer = await ask({ title: 'Add tag', label: 'Tag', submit: 'Add', options, hint: 'Separate several with commas.' });
  const added = (answer ?? '').split(',').map((text) => text.trim()).filter(Boolean);
  if (!added.length) return undefined;
  return saveEdit(context, device.id, { tags: [...new Set([...(device.tags ?? []), ...added])] });
}
