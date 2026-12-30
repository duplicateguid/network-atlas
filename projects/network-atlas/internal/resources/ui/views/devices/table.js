// The device table. Rows are kept between updates and rebuilt only when what
// they show changed, so that focus and animations survive live updates.

import { chip, chipLink, el, presenceBar, running, table } from '../../components.js';
import { describe, displayName, isUnanswered, primaryAddress, serviceSummary, stateOf } from '../../device-info.js';
import { deviceHref } from '../../routes.js';

const columns = [
  { label: 'Device', class: 'col-device' },
  { label: 'Address', class: 'col-address' },
  { label: 'State', class: 'col-state' },
  { label: 'Last 7 days', class: 'col-presence' },
  { label: 'Services', class: 'col-services' },
];

const violet = 'violet';

/** Where a device stands with AI enrichment, or null when there is nothing to say. */
export function enrichmentMark(device) {
  switch (device.enrichment) {
    case 'queued': return el('div', { class: 'enrichment waiting' }, chip('Queued', violet));
    case 'analysing': return el('div', { class: 'enrichment' }, chip('Analysing', violet), running('Analysing', violet));
    case 'suggested': return el('div', { class: 'enrichment' }, chipLink('Suggestion ready', violet, deviceHref(device.id)));
    case 'failed': return el('div', { class: 'enrichment' }, chip('Analysis failed', 'red'), el('span', { class: 'dim small' }, 'tried again next run'));
    default: return isUnanswered(device)
      ? el('div', { class: 'enrichment' }, chip('Analysed', violet), el('span', { class: 'dim small' }, 'still unidentified')) : null;
  }
}

function buildRow(device, selected, onSelect) {
  const state = stateOf(device);
  const choose = (event) => {
    if (!event.target.closest('a')) onSelect(device.id);
  };
  return el('tr', { class: selected ? 'selected' : undefined, onclick: choose },
    el('th', { scope: 'row' },
      el('button', { type: 'button', class: 'device-name wrap', 'aria-pressed': String(selected) }, displayName(device)),
      el('div', { class: 'dim small wrap' }, describe(device)),
      enrichmentMark(device)),
    el('td', { class: 'mono wrap' }, primaryAddress(device) || 'None'),
    el('td', null, chip(state.text, state.tone)),
    el('td', null, presenceBar(device.presence)),
    el('td', { class: 'dim wrap' }, serviceSummary(device)));
}

function signatureOf(device, selected) {
  return JSON.stringify([selected, displayName(device), describe(device), device.enrichment, primaryAddress(device),
    stateOf(device), device.presence, serviceSummary(device)]);
}

/** Returns { node, update(devices, selectedId), focus(id) }. */
export function createTable(onSelect) {
  const body = el('tbody');
  const node = table(columns, body, { class: 'devices' });
  let rows = new Map();

  function rowFor(device, selected) {
    const signature = signatureOf(device, selected);
    const known = rows.get(device.id);
    return known?.signature === signature ? known : { signature, row: buildRow(device, selected, onSelect) };
  }

  function update(devices, selectedId) {
    const focused = [...rows].find(([, { row }]) => row.contains(document.activeElement))?.[0];
    const next = new Map(devices.map((device) => [device.id, rowFor(device, device.id === selectedId)]));
    const wanted = [...next.values()].map(({ row }) => row);
    const same = wanted.length === body.children.length && wanted.every((row, index) => row === body.children[index]);
    rows = next;
    if (same) return;
    body.replaceChildren(...wanted);
    if (focused) next.get(focused)?.row.querySelector('button').focus({ preventScroll: true });
  }
  const focus = (id) => rows.get(id)?.row.querySelector('button').focus();
  return { node, update, focus };
}
