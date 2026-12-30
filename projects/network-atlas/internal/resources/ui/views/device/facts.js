// What the identity table says, worked out from a device's facts. No DOM here.

import { sourceLabel, typeLabel } from '../../device-info.js';
import { clock, date, dayMonth } from '../../format.js';

export const YOURS = 'yours';
export const SUGGESTED = 'suggested';
const levels = [YOURS, 'stated', 'derived', SUGGESTED]; // model.LevelPrecedence
const levelLabels = { yours: 'Yours', stated: 'Stated', derived: 'Derived', suggested: 'Suggested' };
const levelTones = { yours: 'yours', stated: 'aqua', derived: 'blue', suggested: 'violet' };

const typeField = 'type';
const tagsField = 'tags';
/** In the order the table shows them. The note has a panel of its own. */
const fieldLabels = {
  name: 'Name', type: 'Type', model: 'Model', vendor: 'Vendor', hostname: 'Hostname', tags: 'Tags',
  'private-mac': 'Private MAC', 'upnp-type': 'UPnP type', 'ssh-banner': 'SSH banner', 'http-title': 'HTTP title',
  'http-server': 'HTTP server', 'tls-subject': 'TLS subject', latency: 'Latency', 'dns-servers': 'DNS servers',
  'neighbour-state': 'Neighbour state',
};
const fields = Object.keys(fieldLabels);
/** The fields of model.Device that are resolved from facts and shown here. */
const resolvedFields = new Set(fields.slice(0, fields.indexOf(tagsField) + 1));
/** Of the fields a model suggests, those the page can change afterwards. */
const editable = new Set(['name', typeField]);
const plainFields = new Set([...resolvedFields, 'private-mac']);
const listedPorts = 3;

export const fieldLabel = (field) => (Object.hasOwn(fieldLabels, field) ? fieldLabels[field] : field);

/** Tags as the server splits them: trimmed, without blank or repeated ones. */
export const splitTags = (value) => [...new Set((value ?? '').split(',').map((tag) => tag.trim()).filter(Boolean))];

const position = (list, item) => (list.includes(item) ? list.indexOf(item) : list.length);

/** Whether another fact for the same field is the one the device shows. */
function isOverruled(device, { field, value, level }) {
  if (level === SUGGESTED || !resolvedFields.has(field)) return false;
  if (field === tagsField) return splitTags(value).join() !== (device.tags ?? []).join();
  return value !== (device[field] ?? '');
}

function valueText({ field, value }) {
  if (field === typeField) return typeLabel(value);
  if (field === tagsField) return splitTags(value).join(', ');
  if (field === 'private-mac') return value === 'true' ? 'Yes, it may change' : 'No';
  return value;
}

function portsText(ports) {
  if (!ports.length) return '';
  if (ports.length > listedPorts) return `${ports.length} ports`;
  return `${ports.length === 1 ? 'port' : 'ports'} ${ports.join(', ')}`;
}

function sourceText({ level, source, detail, observedAt, suggestion }) {
  if (level === YOURS) return { source: 'You', about: date(observedAt) };
  const seen = observedAt && `${dayMonth(observedAt)} ${clock(observedAt)}`;
  if (!suggestion) return { source: detail || sourceLabel(source), about: [detail && sourceLabel(source), seen] };
  return { source: suggestion.rationale || sourceLabel(source), about: [suggestion.cli, suggestion.model, `${suggestion.confidence} confidence`, seen] };
}

/**
 * Facts that say the same thing about different ports, such as the hostname in
 * each mDNS announcement, become one with all the ports and the latest time.
 */
export function collapse(facts) {
  const merged = new Map();
  for (const fact of facts) {
    const key = JSON.stringify([fact.field, fact.source, fact.level, fact.value, fact.detail, fact.level === SUGGESTED && fact.id]);
    const known = merged.get(key);
    const ports = [...(known?.ports ?? []), ...(fact.port ? [fact.port] : [])].sort((a, b) => a - b);
    const newest = known && !(Date.parse(fact.observedAt) > Date.parse(known.observedAt)) ? known : fact;
    merged.set(key, { ...newest, ports });
  }
  return [...merged.values()];
}

function toRow(device, fact) {
  const { source, about } = sourceText(fact);
  const suggested = fact.level === SUGGESTED;
  return {
    id: fact.id,
    field: fact.field,
    label: fieldLabel(fact.field),
    value: valueText(fact),
    mono: !plainFields.has(fact.field) || fact.field === 'hostname',
    source,
    about: [about, portsText(fact.ports)].flat().filter(Boolean).join(' · '),
    level: Object.hasOwn(levelLabels, fact.level) ? levelLabels[fact.level] : fact.level,
    tone: Object.hasOwn(levelTones, fact.level) ? levelTones[fact.level] : 'dim',
    overruled: isOverruled(device, fact),
    suggested,
    permanent: suggested && !editable.has(fact.field),
  };
}

/** The rows of the identity table: by field, and in each the fact in use first. */
export function factRows(device) {
  const facts = collapse((device.facts ?? []).filter(({ field, value }) => field !== 'note' && value));
  return facts
    .map((fact) => ({ fact, row: toRow(device, fact) }))
    .sort((a, b) => position(fields, a.fact.field) - position(fields, b.fact.field)
      || a.row.overruled - b.row.overruled
      || position(levels, a.fact.level) - position(levels, b.fact.level))
    .map(({ row }) => row);
}
