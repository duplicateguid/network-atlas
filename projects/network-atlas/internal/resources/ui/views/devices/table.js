// The device table. Rows are kept between updates and rebuilt only when what
// they show changed, so that focus and animations survive live updates. The
// name is a link to the device, and a plain click elsewhere in the row opens it.

import { chip, el, presenceBar, running, table } from '../../components.js';
import { describe, displayName, isUnanswered, primaryAddress, serviceSummary, stateOf } from '../../device-info.js';
import { deviceHref } from '../../routes.js';

/** Made afresh for each table: a column's label may be an element. */
const columns = () => [
  { label: 'Device', class: 'col-device' },
  { label: 'Address', class: 'col-address' },
  { label: 'State', class: 'col-state' },
  { label: 'Last 7 days', class: 'col-presence' },
  { label: 'Services', class: 'col-services' },
  { label: el('span', { class: 'unseen' }, 'Open'), class: 'col-open' },
];

const violet = 'violet';

/** Where a device stands with AI enrichment, or null when there is nothing to say. */
export function enrichmentMark(device) {
  switch (device.enrichment) {
    case 'queued': return el('div', { class: 'enrichment waiting' }, chip('Queued', violet));
    case 'analysing': return el('div', { class: 'enrichment' }, chip('Analysing', violet), running('Analysing', violet));
    case 'suggested': return el('div', { class: 'enrichment' }, chip('Suggestion ready', violet));
    case 'failed': return el('div', { class: 'enrichment' }, chip('Analysis failed', 'red'), el('span', { class: 'dim small' }, 'tried again next run'));
    default: return isUnanswered(device)
      ? el('div', { class: 'enrichment' }, chip('Analysed', violet), el('span', { class: 'dim small' }, 'still unidentified')) : null;
  }
}

/** Whether a click on a row, outside its link, is one that means to open it. */
function opensRow(event) {
  const modified = event.ctrlKey || event.metaKey || event.shiftKey || event.altKey;
  if (event.defaultPrevented || event.button !== 0 || modified || event.target.closest('a')) return false;
  const selection = getSelection();
  // Text selected in the row is being copied, not clicked.
  return selection.isCollapsed || !(selection.containsNode?.(event.currentTarget, true) ?? true);
}

function buildRow(device, marked) {
  const state = stateOf(device);
  const href = deviceHref(device.id);
  const open = (event) => {
    if (opensRow(event)) location.hash = href;
  };
  return el('tr', { class: marked ? 'selected' : undefined, onclick: open },
    el('th', { scope: 'row' },
      el('a', { class: 'device-name wrap', href }, displayName(device)),
      el('div', { class: 'dim small wrap' }, describe(device)),
      enrichmentMark(device)),
    el('td', { class: 'mono wrap' }, primaryAddress(device) || 'None'),
    el('td', null, chip(state.text, state.tone)),
    el('td', null, presenceBar(device.presence)),
    el('td', { class: 'dim wrap' }, serviceSummary(device)),
    el('td', { class: 'next', 'aria-hidden': 'true' }, '›'));
}

function signatureOf(device, marked) {
  return JSON.stringify([marked, displayName(device), describe(device), device.enrichment, primaryAddress(device),
    stateOf(device), device.presence, serviceSummary(device)]);
}

/**
 * Returns { node, update(devices, markedId), find(id) }. The marked row is the
 * one the user came back from; find gives a row that is shown.
 */
export function createTable() {
  const body = el('tbody');
  const node = table(columns(), body, { class: 'devices' });
  let rows = new Map();

  function rowFor(device, marked) {
    const signature = signatureOf(device, marked);
    const known = rows.get(device.id);
    return known?.signature === signature ? known : { signature, row: buildRow(device, marked) };
  }

  function update(devices, markedId) {
    const focused = [...rows].find(([, { row }]) => row.contains(document.activeElement))?.[0];
    const next = new Map(devices.map((device) => [device.id, rowFor(device, device.id === markedId)]));
    const wanted = [...next.values()].map(({ row }) => row);
    const same = wanted.length === body.childNodes.length && wanted.every((row, index) => row === body.childNodes[index]);
    rows = next;
    if (same) return;
    body.replaceChildren(...wanted);
    if (focused) next.get(focused)?.row.querySelector('a').focus({ preventScroll: true });
  }

  return { node, update, find: (id) => rows.get(id)?.row };
}
