// What the changes feed says and how it is filtered. No DOM here.

import { ONLINE, changeText, isUnidentified, serviceText, sourceLabel } from '../../device-info.js';
import { dayMonth, duration, now } from '../../format.js';

/** The periods the server accepts. It refuses any other. */
export const ranges = [
  { id: '24h', label: '24 hours' },
  { id: '7d', label: '7 days' },
  { id: '30d', label: '30 days' },
];

const JOINED = 'joined';
const isService = ({ kind }) => kind.startsWith('service-');

/** A change can be in more than one of these: a service of this machine is in two. */
export const kinds = [
  { id: 'all', label: 'Everything', has: () => true },
  { id: 'new', label: 'New devices', has: ({ kind }) => kind === JOINED },
  { id: 'presence', label: 'Came and went', has: ({ kind }) => kind === 'went-away' || kind === 'came-back' },
  { id: 'addresses', label: 'Addresses', has: ({ kind }) => kind === 'address-changed' },
  { id: 'services', label: 'Services', has: isService },
  { id: 'this-machine', label: 'This machine', has: ({ thisMachine }) => thisMachine },
];

export const isJoin = (change) => change.kind === JOINED;

const marks = {
  [JOINED]: { text: 'New device', tone: 'amber' },
  'went-away': { text: 'Went away', tone: 'dim' },
  'came-back': { text: 'Came back', tone: 'aqua' },
  'address-changed': { text: 'Address', tone: 'blue' },
};

/** The kind of a change as chip text and tone. */
export function markOf(change) {
  if (isService(change)) return change.thisMachine ? { text: 'This machine', tone: 'violet' } : { text: 'Service', tone: 'aqua' };
  return Object.hasOwn(marks, change.kind) ? marks[change.kind] : { text: change.kind, tone: 'dim' };
}

const moved = ({ from, to }) => `${from || 'none'} → ${to || 'none'}`;
const joinedText = ({ vendor, seenBy }) =>
  [vendor, seenBy?.length && `seen by ${seenBy.map(sourceLabel).join(' and ')}`].filter(Boolean).join(' · ');

function exposure(change) {
  const open = change.service?.exposure === 'network';
  return {
    verb: open ? 'opened a service to the network' : 'stopped offering a service to the network',
    text: change.service && serviceText(change.service), mono: moved(change),
  };
}

/**
 * A change as { verb, mono, text }: what follows the device's name, then an
 * address and words for the line below it. Either of those may be empty.
 */
export function describeChange(change) {
  const { address, service, vendor } = change;
  const offered = service && serviceText(service);
  switch (change.kind) {
    case JOINED: return { verb: 'joined the network', mono: address, text: joinedText(change) };
    case 'went-away': return { verb: 'stopped answering', mono: address, text: vendor };
    case 'came-back': return {
      verb: 'is online again', mono: address,
      text: change.awaySeconds ? `away for ${duration(change.awaySeconds * 1000, true)}` : '',
    };
    case 'address-changed': return { verb: 'moved address', mono: moved(change), text: vendor };
    case 'service-added': return { verb: 'offers a new service', text: offered };
    case 'service-removed': return { verb: 'no longer offers a service', text: offered };
    case 'service-exposure': return exposure(change);
    default: return { verb: '', text: changeText(change) };
  }
}

/** Local days of changes, newest first: [{ title, changes }]. */
export function byDay(changes) {
  const today = new Date(now());
  const yesterday = new Date(today);
  yesterday.setDate(today.getDate() - 1);
  const names = { [dayMonth(today)]: 'Today', [dayMonth(yesterday)]: 'Yesterday' };
  const days = [];
  for (const change of changes) {
    const day = dayMonth(change.at);
    const title = names[day] ?? day;
    if (days.at(-1)?.title !== title) days.push({ title, changes: [] });
    days.at(-1).changes.push(change);
  }
  return days;
}

/**
 * Whether an entry of the server's attention list still holds. device is the
 * stored one, which live updates and the user's edits keep newer than the list.
 */
export function stillNeedsLook(item, device) {
  if (!device || device.known) return false;
  return item.reason !== 'new-unidentified' || isUnidentified(device);
}

export function attentionText({ reason }, device) {
  if (reason === 'new-unidentified') return 'is new and unidentified.';
  if (reason !== 'private-mac') return 'needs a look.';
  const away = device && device.state !== ONLINE ? ' It is away now.' : '';
  return `uses a private MAC, so it may come back as a different device.${away}`;
}
