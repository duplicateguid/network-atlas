// The tables and panels of the device view. Each function returns the nodes to
// put under a section's heading.

import { button, chip, choice, el, table } from '../../components.js';
import { sourceLabel } from '../../device-info.js';
import { clock, date, dayMonth } from '../../format.js';
import { factRows } from './facts.js';
import { heatDays, heatSummary } from './heatmap.js';
import { historyText } from './history.js';

const shortHistory = 12;
const columns = (...labels) => labels.map((label) => ({ label }));
const dim = (text) => el('p', { class: 'dim flush' }, text);

function decisions(row, onDecide) {
  return [
    el('div', { class: 'row fact-decision' },
      button('Accept', () => onDecide(row.id, 'accept'), { 'data-action': 'accept', 'aria-label': `Accept ${row.label} ${row.value}` }),
      button('Dismiss', () => onDecide(row.id, 'dismiss'), { 'data-action': 'dismiss', 'aria-label': `Dismiss ${row.label} ${row.value}` })),
    row.permanent && el('div', { class: 'dim small' }, `The ${row.label.toLowerCase()} cannot be changed or undone here once accepted.`),
  ];
}

// The id is in the row so that a suggestion with a new id, whose value may be
// the same, is drawn again with handlers for that id.
const factRow = (row, onDecide) => el('tr', { class: row.overruled && 'overruled', 'data-fact': row.suggested && row.id },
  el('th', { scope: 'row', class: 'dim' }, row.label),
  el('td', { class: row.mono ? 'mono wrap' : 'wrap' }, row.value),
  el('td', { class: 'wrap' }, row.source, row.about && el('div', { class: 'dim small' }, row.about)),
  el('td', null, chip(row.level, row.tone), row.overruled && el('div', { class: 'dim small' }, 'Not used'),
    row.suggested && decisions(row, onDecide)));

/** onDecide(factId, action) */
export function identity(device, onDecide) {
  const rows = factRows(device);
  if (!rows.length) return [dim('Nothing is known about this device yet.')];
  return [
    dim('Your own edits win over anything discovered, and survive every rescan.'),
    table(columns('Field', 'Value', 'Source', 'Level'), el('tbody', null, rows.map((row) => factRow(row, onDecide))), { class: 'device-facts' }),
  ];
}

const exposureText = { loopback: 'This machine only', network: 'Open to the network' };

function serviceRow(service) {
  const label = service.label || service.name;
  const about = [...new Set([service.name, service.instance, service.process])].filter((text) => text && text !== label);
  const reach = Object.hasOwn(exposureText, service.exposure) && [exposureText[service.exposure], ...(service.binds ?? [])].join(' · ');
  return el('tr', null,
    el('th', { scope: 'row', class: 'wrap' }, label, about.length > 0 && el('div', { class: 'dim small wrap' }, about.join(' · '))),
    el('td', { class: 'mono' }, [service.protocol, service.port].filter(Boolean).join(' ') || 'None'),
    el('td', { class: 'wrap' }, sourceLabel(service.source), reach && el('div', { class: 'dim small wrap' }, reach)),
    el('td', null, date(service.firstSeen)));
}

export function services(device) {
  if (!device.services?.length) return [dim('None advertised.')];
  return [table(columns('Service', 'Port', 'Seen by', 'Since'), el('tbody', null, device.services.map(serviceRow)), { class: 'device-services' })];
}

/** Shows one source at a time. */
export function evidence(all, selected, onSelect) {
  if (!all.length) return [dim('No raw captures are kept for this device.')];
  const shown = all.find(({ source }) => source === selected) ?? all[0];
  return [
    all.length > 1 && choice('Source of the evidence', all.map(({ source }) => ({ id: source, label: sourceLabel(source) })), shown.source, onSelect),
    dim(`From ${shown.tier} ${dayMonth(shown.observedAt)} ${clock(shown.observedAt)} · ${sourceLabel(shown.source)}`),
    el('pre', { class: 'raw device-evidence', tabindex: '0', 'aria-label': `Raw evidence from ${sourceLabel(shown.source)}` }, shown.text),
  ];
}

export function presence(device) {
  const days = heatDays(device.presence, device.firstSeen);
  return [
    el('div', { class: 'heat', role: 'img', 'aria-label': heatSummary(device.presence, days) },
      days.map(({ cells }) => el('div', { class: 'heat-day' }, cells.map(({ state, title }) => el('i', { class: state, title }))))),
    el('div', { class: 'row apart dim small' }, el('span', null, days[0]?.day), el('span', null, 'today')),
    el('div', { class: 'dim small' }, `30 days, ${device.presence.blockHours}-hour blocks`),
  ];
}

const historyLine = (change) => el('div', { class: 'history-line' },
  el('time', { class: 'mono dim', datetime: change.at, title: `${date(change.at)}, ${clock(change.at)}` }, dayMonth(change.at)),
  el('span', { class: 'wrap' }, historyText(change)));

export function history(changes, all, onAll) {
  if (!changes.length) return [dim('Nothing recorded.')];
  const shown = all ? changes : changes.slice(0, shortHistory);
  return [
    ...shown.map(historyLine),
    shown.length < changes.length && el('div', null, button(`Show all ${changes.length}`, onAll)),
  ];
}
