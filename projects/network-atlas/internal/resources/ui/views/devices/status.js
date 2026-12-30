// The counts, the new-device banner and the enrichment strip.

import { button, chip, el, panel, readout, running } from '../../components.js';
import { awayThisWeek, describe, displayName, filters, primaryAddress, serviceSummary } from '../../device-info.js';
import { ago, clockSeconds, duration, now, pad2, plural } from '../../format.js';
import { deviceHref } from '../../routes.js';

const amber = 'amber';
const violet = 'violet';
const bannerNames = 4;

const count = (devices, test) => pad2(devices.filter(test).length);

export const counts = (devices) => [
  readout(count(devices, filters.online), 'online now'),
  readout(count(devices, filters.new), 'new since yesterday', { tone: amber, panelTone: amber }),
  readout(count(devices, filters.unidentified), 'unidentified', { tone: 'blue' }),
  readout(count(devices, awayThisWeek), 'away this week', { tone: 'dim' }),
];

const services = (device) => {
  const summary = serviceSummary(device, 3);
  return device.services?.length ? `Offers ${summary}.` : 'No advertised services.';
};

function singleContact(device) {
  return [
    el('strong', null, displayName(device)), ` joined ${ago(device.firstSeen, true)} at `,
    el('span', { class: 'mono' }, primaryAddress(device) || 'an unknown address'), `. ${describe(device)}. ${services(device)}`,
  ];
}

function severalContacts(devices) {
  const names = devices.slice(0, bannerNames).map(displayName);
  if (devices.length > bannerNames) names.push(`${devices.length - bannerNames} more`);
  return [el('strong', null, plural(devices.length, 'device')), ` joined in the last 24 hours: ${names.join(', ')}.`];
}

/** One new device is opened; several are listed by the New filter. */
const bannerAction = (fresh, onReview) => (fresh.length === 1
  ? el('a', { class: 'textlink', href: deviceHref(fresh[0].id) }, 'Open')
  : el('button', { type: 'button', class: 'textlink', onclick: () => onReview(fresh) }, 'Review'));

/** Null when nothing is new. actions: { onReview(devices), onKnown(device) } */
export function newContacts(devices, { onReview, onKnown }) {
  const fresh = devices.filter(filters.new);
  if (!fresh.length) return null;
  const single = fresh.length === 1;
  return panel({ tone: amber, class: 'row' },
    chip(single ? 'New contact' : 'New contacts', amber),
    el('span', { class: 'grow wrap' }, single ? singleContact(fresh[0]) : severalContacts(fresh)),
    bannerAction(fresh, onReview),
    single && button('Mark known', () => onKnown(fresh[0])));
}

function waitingText(ai) {
  if (!ai.waiting) return '';
  if (ai.callsToday >= ai.dailyLimit) return `${plural(ai.waiting, 'device')} queued, but today's limit of ${plural(ai.dailyLimit, 'call')} is used up.`;
  return `${plural(ai.waiting, 'device')} queued for the next request.`;
}

/** What enrichment is doing, as sentences. Exported for its tests. */
export function enrichmentSentences(ai) {
  const sentences = [];
  if (ai.analysing) {
    const { sentAt, deviceIds } = ai.analysing;
    sentences.push(`Analysing ${plural(deviceIds.length, 'device')} in one request.`,
      `Sent ${clockSeconds(sentAt)}, ${duration(now() - Date.parse(sentAt))} ago.`);
  } else if (ai.lastError) {
    sentences.push(`The last request failed: ${ai.lastError}.`);
  }
  if (ai.enabled) sentences.push(waitingText(ai));
  else sentences.push('Turned off.');
  if (ai.suggestionsWaiting) sentences.push(`${plural(ai.suggestionsWaiting, 'suggestion')} waiting for you.`);
  if (sentences.every((sentence) => !sentence)) sentences.push(`Nothing waiting. ${plural(ai.enriched, 'device')} enriched.`);
  return sentences.filter(Boolean);
}

/**
 * The strip. It is hidden while enrichment is off and has left nothing to
 * decide. update's reviewable says that a stored device has a suggestion, which
 * offers to accept them all.
 */
export function createEnrichmentStrip(onAcceptAll) {
  const text = el('span', { class: 'strip-text wrap' });
  const progress = running('Enrichment request in progress', violet);
  const acceptAll = button('Accept all AI suggestions', onAcceptAll, { kind: violet, hidden: true });
  const node = panel({ tone: violet, class: 'stack tight', hidden: true },
    el('div', { class: 'row' }, chip('AI enrichment', violet), text,
      // Grouped, so that they wrap together and Settings is never left alone.
      el('span', { class: 'row strip-actions' }, acceptAll,
        el('a', { class: 'textlink tone-violet', href: '#/scans' }, 'Settings'))),
    progress);

  let offered = false;
  function update(ai, reviewable = offered) {
    offered = reviewable;
    acceptAll.hidden = !reviewable;
    node.hidden = !reviewable && !(ai?.enabled || ai?.analysing || ai?.suggestionsWaiting);
    if (node.hidden || !ai) return;
    const next = enrichmentSentences(ai).join(' ');
    if (text.textContent !== next) text.textContent = next;
    progress.hidden = !ai.analysing;
  }
  return { node, update, focus: () => acceptAll.focus() };
}
