// What to show for a device, worked out from its API shape. No DOM here.

import { duration, now } from './format.js';

export const ONLINE = 'online';
export const AWAY = 'away';
const newWindow = 24 * 60 * 60 * 1000; // model.NewWindow
const week = 7 * newWindow;

const typeLabels = {
  router: 'Router', computer: 'Computer', display: 'Display', speaker: 'Speaker', tv: 'TV',
  printer: 'Printer', nas: 'NAS', phone: 'Phone', peripheral: 'Peripheral',
};
/** The types the user can choose from; others are allowed too. */
export const knownTypes = Object.keys(typeLabels);

const sourceLabels = {
  you: 'you', rules: 'rule', ai: 'AI', metadata: 'this machine', ip: 'interface list', neighbour: 'neighbour table',
  nmap: 'sweep', mdns: 'mDNS', 'mac-prefix': 'MAC prefix', netbios: 'NetBIOS', llmnr: 'LLMNR', dns: 'DNS',
  upnp: 'UPnP', banner: 'banner', ss: 'socket list', lsusb: 'USB', lspci: 'PCI', bluetooth: 'Bluetooth',
};
export const sourceLabel = (source) => (Object.hasOwn(sourceLabels, source) ? sourceLabels[source] : source);

export const isUnidentified = (device) => !device.type || device.type === 'unknown';

export function typeLabel(type) {
  if (!type || type === 'unknown') return 'Unidentified';
  if (Object.hasOwn(typeLabels, type)) return typeLabels[type];
  return type.charAt(0).toUpperCase() + type.slice(1);
}

const probeFields = ['model', 'upnp-type', 'ssh-banner', 'http-title', 'http-server', 'tls-subject'];

/** Whether a model was asked what the device is, and that is still open. */
export const isUnanswered = (device) => device.enrichment === 'done' && isUnidentified(device);

/** What discovery found that could tell a model what the device is, in words. */
export function evidenceText(device) {
  const facts = (device.facts ?? []).filter(({ level, value }) => value && (level === 'stated' || level === 'derived'));
  const has = (...fields) => facts.some(({ field }) => fields.includes(field));
  const found = [
    has('name', 'hostname') && 'a name',
    has('vendor') && 'the vendor',
    (device.services ?? []).some(({ source }) => source !== 'ss') && 'its services',
    has(...probeFields) && 'its answers to probes',
  ].filter(Boolean);
  if (found.length) return found.join(', ');
  return device.privateMac ? 'a private MAC address' : 'its MAC address';
}

/** The address to show: a current one, IPv4 before IPv6. */
export function primaryAddress(device) {
  const addresses = device.addresses ?? [];
  const current = addresses.filter((address) => address.current);
  const usable = current.length ? current : addresses;
  return (usable.find((address) => address.family === 'ipv4') ?? usable[0])?.ip ?? '';
}

/** The end of an address, as the scope labels it: ".31". */
export function shortAddress(ip) {
  if (!ip) return '';
  return ip.includes(':') ? `:${ip.split(':').pop()}` : `.${ip.split('.').pop()}`;
}

export const displayName = (device) =>
  device.name || device.hostname || primaryAddress(device) || device.mac || 'Unnamed device';

/** "Display · Google Nest Hub" */
export function describe(device) {
  const parts = [typeLabel(device.type)];
  if (device.thisMachine) parts.unshift('This machine');
  const make = device.model || device.vendor;
  if (make) parts.push(make);
  if (device.privateMac) parts.push('private MAC');
  return parts.join(' · ');
}

/** The distinct service labels: "SSH · Samba · 2 more". */
export function serviceSummary(device, limit = 2) {
  const labels = [...new Set((device.services ?? []).map((service) => service.label || service.name))];
  if (!labels.length) return 'None advertised';
  const shown = labels.slice(0, limit);
  if (labels.length > limit) shown.push(`${labels.length - limit} more`);
  return shown.join(' · ');
}

/** "Google Cast · tcp 8009" */
export function serviceText(service) {
  const where = [service.protocol, service.port].filter(Boolean).join(' ');
  return [service.label || service.name, where].filter(Boolean).join(' · ');
}

const age = (device) => now() - Date.parse(device.lastSeen);

/** The state as chip text and tone. */
export function stateOf(device) {
  if (device.state === AWAY) return { text: `Away ${duration(age(device))}`, tone: 'dim' };
  return device.new ? { text: 'New', tone: 'amber' } : { text: 'Online', tone: 'aqua' };
}

/** model.DeviceView.New, for a device from an event, which does not carry it. */
export const isNew = (device) => !device.known && now() - Date.parse(device.firstSeen) < newWindow;

export const filters = {
  all: () => true,
  online: (device) => device.state === ONLINE,
  new: (device) => device.new,
  unidentified: isUnidentified,
  offline: (device) => device.state === AWAY,
};

export const awayThisWeek = (device) => device.state === AWAY && age(device) <= week;

const searchable = (device) => [
  device.name, device.hostname, device.mac, device.vendor, device.model, typeLabel(device.type),
  ...(device.tags ?? []),
  ...(device.addresses ?? []).map((address) => address.ip),
  ...(device.services ?? []).flatMap((service) => [service.label, service.name, service.port]),
].filter(Boolean).join('\n').toLowerCase();

/** Every word of the search must appear somewhere in the device. */
export function matches(device, search) {
  const text = searchable(device);
  return search.toLowerCase().split(/\s+/).every((word) => text.includes(word));
}

const sortKey = (ip) => (ip.includes(':') ? `~${ip}` : ip.split('.').map((part) => part.padStart(3, '0')).join('.'));

/** Online devices by address, then the others by how recently they were seen. */
export function byPresence(a, b) {
  if (a.state !== b.state) return a.state === ONLINE ? -1 : 1;
  if (a.state === AWAY) return Date.parse(b.lastSeen) - Date.parse(a.lastSeen);
  const [first, second] = [sortKey(primaryAddress(a)), sortKey(primaryAddress(b))];
  if (first === second) return 0;
  return first < second ? -1 : 1;
}

/**
 * One line for an entry of a device's history or the changes feed.
 * U3 and U2 may show more; this is the short form.
 */
export function changeText(change) {
  const service = change.service ? serviceText(change.service) : 'service';
  switch (change.kind) {
    case 'joined': return change.seenBy?.length ? `First seen, by ${change.seenBy.map(sourceLabel).join(' and ')}` : 'First seen';
    case 'went-away': return 'Stopped answering';
    case 'came-back': return change.awaySeconds ? `Back online after ${duration(change.awaySeconds * 1000)} away` : 'Back online';
    case 'address-changed': return `Address changed from ${change.from || 'none'} to ${change.to || 'none'}`;
    case 'service-added': return `New service: ${service}`;
    case 'service-removed': return `Service gone: ${service}`;
    case 'service-exposure': return `${service} moved from ${change.from} to ${change.to}`;
    case 'edited': return change.to ? `You set ${change.field} to ${change.to}` : `You cleared your ${change.field}`;
    default: return change.kind;
  }
}
