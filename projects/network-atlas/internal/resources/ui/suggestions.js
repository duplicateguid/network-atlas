// What a model proposed for a device. Only acceptAll does requests.

import * as api from './api.js';
import { displayName, typeLabel } from './device-info.js';
import { fieldLabel, splitTags, SUGGESTED, YOURS } from './views/device/facts.js';

const nameField = 'name';
const typeField = 'type';
const tagsField = 'tags';
/** The order in which the fields are listed and accepted. */
const fieldOrder = [nameField, typeField, 'model', tagsField];
/** From the least sure to the most. */
const confidences = ['low', 'medium', 'high'];
const notFound = 404;

const orderOf = ({ field }) => (fieldOrder.includes(field) ? fieldOrder.indexOf(field) : fieldOrder.length);

export const suggestionsOf = (device) =>
  (device.facts ?? []).filter((fact) => fact.level === SUGGESTED && fact.id);

/** The least sure of them; one that says nothing known counts as low. */
function lowestConfidence(facts) {
  const ranks = facts.map((fact) => Math.max(confidences.indexOf(fact.suggestion?.confidence), 0));
  return confidences[Math.min(...ranks)];
}

/** Whether the user's own value for a field is there to be replaced. Tags only add. */
const isUsersOwn = (device, field) =>
  field !== tagsField && (device.facts ?? []).some((fact) => fact.level === YOURS && fact.field === field && fact.value);

const unique = (values) => [...new Set(values.filter(Boolean))];

const detailText = ({ field, value }) => (field === typeField ? typeLabel(value) : value);

/** "a", "a and b", "a, b and c". */
export const listed = (words) => [words.slice(0, -1).join(', '), words.at(-1)].filter(Boolean).join(' and ');

/** What of the user's own a review item would replace, as a sentence. */
export const replacesSentence = ({ replaces }) =>
  `Replaces your ${listed(replaces.map((label) => label.toLowerCase()))}.`;

/** What there is to review for a device, or null without suggestions. */
export function reviewItem(device) {
  const facts = suggestionsOf(device).sort((a, b) => orderOf(a) - orderOf(b));
  if (!facts.length) return null;
  const factIds = facts.map((fact) => fact.id);
  const confidence = lowestConfidence(facts);
  const replaces = unique(facts.filter(({ field }) => isUsersOwn(device, field)).map(({ field }) => fieldLabel(field)));
  return {
    deviceId: device.id,
    factIds,
    key: `${device.id}:${[...factIds].sort().join(',')}`,
    name: facts.find(({ field }) => field === nameField)?.value ?? '',
    currentName: displayName(device),
    details: facts.filter(({ field }) => field !== nameField && field !== tagsField).map(detailText),
    tags: unique(facts.filter(({ field }) => field === tagsField).flatMap(({ value }) => splitTags(value))),
    rationale: unique(facts.map((fact) => fact.suggestion?.rationale)).join(' '),
    confidence,
    replaces,
    ticked: confidence !== confidences[0] && !replaces.length,
  };
}

/** Accepts one suggestion: the response, or null when it was replaced meanwhile. */
async function acceptOne(context, deviceId, factId) {
  try {
    const response = await api.decideSuggestion(deviceId, factId, 'accept');
    context.setNetwork(response.network);
    return response;
  } catch (error) {
    if (error.status === notFound) return null;
    throw error;
  }
}

/**
 * Accepts the suggestions of review items, one at a time. Resolves with
 * { devices, missed, responses }: how many devices had something accepted, how
 * many suggestions were replaced meanwhile, and the server's answers in order.
 * Any other failure is told to the user and ends it.
 */
export async function acceptAll(context, items) {
  const accepted = new Set();
  const responses = [];
  let missed = 0;
  try {
    for (const { deviceId, factIds } of items) {
      for (const factId of factIds) {
        const response = await acceptOne(context, deviceId, factId);
        if (!response) {
          missed += 1;
          continue;
        }
        accepted.add(deviceId);
        responses.push(response);
      }
    }
  } catch (error) {
    context.notify(error.message, 'red');
  }
  return { devices: accepted.size, missed, responses };
}
