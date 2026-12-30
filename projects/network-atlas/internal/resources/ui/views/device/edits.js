// The changes only the device view offers. As in device-actions.js, each
// resolves with the response, or with undefined when nothing was sent or the
// request failed, and ask stands in for the dialog in tests.

import * as api from '../../api.js';
import { labelLimit, saveEdit } from '../../device-actions.js';
import { displayName, knownTypes, typeLabel } from '../../device-info.js';
import { askText, confirm } from '../../dialog.js';
import { suggestionsOf } from '../../suggestions.js';
import { YOURS } from './facts.js';

const sameText = (a, b) => a.toLowerCase() === b.toLowerCase();

/** "nas" and "NAS" are the known type nas; anything else is kept as typed. */
export const typeFrom = (text) => ['unknown', ...knownTypes].find((type) => sameText(type, text) || sameText(typeLabel(type), text)) ?? text;

/** Only the user's own type is edited; the discovered one is just the placeholder. */
export async function setType(context, device, ask = askText) {
  const own = (device.facts ?? []).find((fact) => fact.field === 'type' && fact.level === YOURS)?.value ?? '';
  const prefilled = own && typeLabel(own);
  const answer = await ask({
    title: 'Set type', label: 'Type', value: prefilled, placeholder: typeLabel(device.type),
    options: knownTypes.map(typeLabel), maxLength: labelLimit,
    hint: 'Choose one or type another. Leave it empty to show the discovered type again.',
  });
  // A custom type is shown with a capital: unchanged, it must send nothing.
  if (answer === null || answer === prefilled || typeFrom(answer) === own) return undefined;
  return saveEdit(context, device.id, { type: typeFrom(answer) });
}

/** The fact the device would show without the user's own model. */
const discoveredModel = (device) => ['stated', 'derived']
  .map((level) => (device.facts ?? []).find((fact) => fact.field === 'model' && fact.level === level && fact.value))
  .find(Boolean)?.value ?? '';

/** Only the user's own model is edited; the discovered one is just the placeholder. */
export async function setModel(context, device, ask = askText) {
  const own = (device.facts ?? []).find((fact) => fact.field === 'model' && fact.level === YOURS)?.value ?? '';
  const model = await ask({
    title: 'Set model', label: 'Model', value: own, placeholder: discoveredModel(device),
    maxLength: labelLimit,
    hint: 'Your model wins over anything discovered. Leave it empty to show the discovered model again.',
  });
  if (model === null || model === own) return undefined;
  return saveEdit(context, device.id, { model });
}

export const removeTag = (context, device, tag) =>
  saveEdit(context, device.id, { tags: (device.tags ?? []).filter((known) => known !== tag) });

/** action is "accept" or "dismiss". */
export async function decide(context, id, factId, action) {
  const response = await context.attempt(() => api.decideSuggestion(id, factId, action));
  if (response) context.setNetwork(response.network);
  return response;
}

/** Asks the model about one device, whether or not it was answered before. */
export const analyse = (context, id) => context.attempt(() => api.enrich('run', id));

const proposals = (device) => suggestionsOf(device).map(({ field, value }) => JSON.stringify([field, value]));

/**
 * Follows one request to suggest again, to say when its answer brought nothing
 * new. Returns { sent(), isAnsweredWithNothing(device) }; call sent() once the
 * request was accepted, and give the second each device fetched after that.
 */
export function watchAnswer(device) {
  const before = new Set(proposals(device));
  let out = false;
  let over = false;
  return {
    sent: () => { out = true; },
    isAnsweredWithNothing(now) {
      if (!out || over || now.enrichment === 'analysing') return false;
      over = true;
      // A failure says so itself.
      return now.enrichment !== 'failed' && proposals(now).every((proposal) => before.has(proposal));
    },
  };
}

/** Resolves with whether the device was forgotten. */
export async function forget(context, device, ask = confirm) {
  const sure = await ask({
    title: 'Forget device', submit: 'Forget',
    text: `${displayName(device)} is removed with its facts, tags, note and presence. Its past changes stay in Changes. This cannot be undone. If it is still on the network, it comes back as a new device.`,
  });
  if (!sure) return false;
  return await context.attempt(() => api.forgetDevice(device.id)) !== undefined; // the answer is null
}
