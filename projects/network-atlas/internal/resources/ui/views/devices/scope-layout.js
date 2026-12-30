// Where the contact scope puts each device. The direction is the kind of device
// and the distance from the centre is how long ago it was seen. No DOM here.

import { AWAY, isUnidentified, primaryAddress, shortAddress } from '../../device-info.js';

export const size = 300;
export const centre = size / 2;

const minute = 60_000;
const hour = 60 * minute;
const day = 24 * hour;

/** Rings from the centre out. A device lies between its ring and the one before. */
export const rings = [
  { label: 'NOW', radius: 76, within: 0 },
  { label: '1H', radius: 100, within: hour },
  { label: '1D', radius: 124, within: day },
  { label: '7D', radius: 145, within: 7 * day },
];

const quarter = Math.PI / 2;
/** Sectors by the angle of their middle; y grows downwards. */
export const sectors = [
  { id: 'network', label: 'NETWORK', angle: -quarter, x: centre, y: 16, anchor: 'middle' },
  { id: 'media', label: 'MEDIA', angle: 0, x: 294, y: 146, anchor: 'end' },
  { id: 'compute', label: 'COMPUTE + OTHER', angle: quarter, x: centre, y: 292, anchor: 'middle' },
  { id: 'unknown', label: 'UNKNOWN', angle: Math.PI, x: 6, y: 146, anchor: 'start' },
];

const media = new Set(['display', 'speaker', 'tv']);
const spread = quarter * 0.86; // keeps devices off the lines between sectors
const labelledRows = { rows: [58, 36], spacing: 27 };
const crowdedRows = { rows: [68, 58, 48, 38, 28], spacing: 10 };
const labelledCapacity = 5;
const characterWidth = 6.2;
const labelHeight = 10;
const dotRadius = 5;

export function sectorOf(device) {
  if (isUnidentified(device)) return 'unknown';
  if (device.type === 'router') return 'network';
  return media.has(device.type) ? 'media' : 'compute';
}

const polar = (angle, radius) => ({ x: centre + radius * Math.cos(angle), y: centre + radius * Math.sin(angle) });

const across = (middle, index, count, shift = 0) => middle + spread * ((index + 0.5) / count - 0.5 + shift);

/** Shares devices over the rows in proportion to how many each row can hold. */
function placeOnline(devices, middle) {
  const { rows, spacing } = devices.length <= labelledCapacity ? labelledRows : crowdedRows;
  const capacities = rows.map((radius) => Math.max(1, Math.floor((radius * spread) / spacing)));
  const total = capacities.reduce((sum, capacity) => sum + capacity, 0);
  const crowding = Math.max(1, devices.length / total);
  const placed = [];
  let next = 0;
  for (const [row, radius] of rows.entries()) {
    const chunk = devices.slice(next, next + Math.ceil(capacities[row] * crowding));
    next += chunk.length;
    chunk.forEach((device, index) => placed.push({ device, ...polar(across(middle, index, chunk.length), radius) }));
  }
  return placed;
}

function ringOf(age) {
  return rings.findIndex((ring, index) => index > 0 && age <= ring.within);
}

// Lone devices in different rings would otherwise line up behind the label.
const ringShift = [0, -0.2, 0.22, -0.3];

function placeAway(devices, middle, now) {
  const byRing = new Map();
  for (const device of devices) {
    const age = Math.max(0, now - Date.parse(device.lastSeen));
    const ring = ringOf(age);
    if (ring < 0) continue;
    if (!byRing.has(ring)) byRing.set(ring, []);
    byRing.get(ring).push({ device, age });
  }
  const placed = [];
  for (const [ring, members] of byRing) {
    const inner = rings[ring - 1];
    const outer = rings[ring];
    const shift = members.length === 1 ? ringShift[ring] : 0;
    members.forEach(({ device, age }, index) => {
      const depth = (age - inner.within) / (outer.within - inner.within);
      const radius = inner.radius + 6 + depth * (outer.radius - inner.radius - 10);
      placed.push({ device, ...polar(across(middle, index, members.length, shift), radius) });
    });
  }
  return placed;
}

function toneOf(device) {
  if (device.state === AWAY) return 'away';
  return device.new ? 'new' : 'online';
}

const boxAt = (x, y, width, height) => ({ left: x, top: y, right: x + width, bottom: y + height });
const overlaps = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
const inside = (box) => box.left >= 0 && box.top >= 0 && box.right <= size && box.bottom <= size;

function textBox({ x, y, anchor }, text) {
  const width = text.length * characterWidth;
  const start = { start: x, middle: x - width / 2, end: x - width }[anchor];
  return boxAt(start, y - labelHeight + 2, width, labelHeight);
}

const labelSpots = ({ x, y }) => [
  { x, y: y + 17, anchor: 'middle' },
  { x: x + 8, y: y + 4, anchor: 'start' },
  { x: x - 8, y: y + 4, anchor: 'end' },
  { x, y: y - 8, anchor: 'middle' },
];

/** Labels what fits, new devices first. The table has every address. */
function addLabels(dots) {
  const taken = [
    boxAt(centre - 8, centre - 8, 16, 16),
    ...sectors.map((sector) => textBox(sector, sector.label)),
    ...dots.map((dot) => boxAt(dot.x - dotRadius, dot.y - dotRadius, 2 * dotRadius, 2 * dotRadius)),
  ];
  const newFirst = [...dots].sort((a, b) => Number(b.tone === 'new') - Number(a.tone === 'new'));
  for (const dot of newFirst) {
    const text = shortAddress(primaryAddress(dot.device));
    if (!text) continue;
    for (const spot of labelSpots(dot)) {
      const box = textBox(spot, text);
      if (!inside(box) || taken.some((other) => overlaps(box, other))) continue;
      dot.label = { text, ...spot };
      taken.push(box);
      break;
    }
  }
}

/**
 * Places every device but this machine, which is the centre. older counts the
 * devices that were last seen before the outermost ring and are not placed.
 */
export function layout(devices, now) {
  const others = devices.filter((device) => !device.thisMachine);
  const dots = [];
  for (const sector of sectors) {
    const members = others.filter((device) => sectorOf(device) === sector.id);
    dots.push(...placeOnline(members.filter((device) => device.state !== AWAY), sector.angle));
    dots.push(...placeAway(members.filter((device) => device.state === AWAY), sector.angle, now));
  }
  for (const dot of dots) dot.tone = toneOf(dot.device);
  addLabels(dots);
  return { dots, older: others.length - dots.length };
}
