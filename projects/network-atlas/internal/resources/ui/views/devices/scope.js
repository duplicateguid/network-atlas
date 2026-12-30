// The contact scope: a picture of the device list. The table beside it holds the
// same devices for the keyboard and for screen readers.

import { el, panel, svg } from '../../components.js';
import { displayName, stateOf } from '../../device-info.js';
import { now, plural } from '../../format.js';
import { centre, layout, rings, sectors, size } from './scope-layout.js';

const rim = rings.at(-1).radius;
const diagonal = Math.SQRT1_2 * rim;

function ringLabel({ label, radius }) {
  const at = centre - Math.SQRT1_2 * radius;
  return svg('text', { x: at + 5, y: at + 13, class: 'scope-ring-label' }, label);
}

function backdrop() {
  const [near, far] = [centre - diagonal, centre + diagonal];
  return [
    svg('g', { class: 'scope-grid' },
      rings.map((ring) => svg('circle', { cx: centre, cy: centre, r: ring.radius })),
      svg('path', { class: 'scope-sectors', d: `M${near} ${near}L${far} ${far}M${far} ${near}L${near} ${far}` })),
    svg('path', { class: 'scope-sweep', d: `M${centre} ${centre}L${centre} ${centre - rim}A${rim} ${rim} 0 0 1 ${far} ${near}Z` }),
    rings.map(ringLabel),
    sectors.map((sector) => svg('text', { x: sector.x, y: sector.y, 'text-anchor': sector.anchor, class: 'scope-sector' }, sector.label)),
  ];
}

const tooltip = (device) => svg('title', null, `${displayName(device)}, ${stateOf(device).text.toLowerCase()}`);

function contact(dot, selected, onSelect) {
  const { x, y, tone, label, device } = dot;
  return svg('g', { class: `contact ${tone}`, onclick: () => onSelect(device.id) },
    tooltip(device),
    svg('circle', { class: 'contact-target', cx: x, cy: y, r: 10 }),
    tone === 'new' && svg('circle', { class: 'contact-ping', cx: x, cy: y, r: 9 }),
    device.id === selected && svg('circle', { class: 'contact-selected', cx: x, cy: y, r: 8 }),
    svg('circle', { class: 'contact-dot', cx: x, cy: y, r: 4 }),
    label && svg('text', { x: label.x, y: label.y, 'text-anchor': label.anchor }, label.text));
}

function thisMachine(device, selected, onSelect) {
  const diamond = svg('path', { class: 'contact-self', d: `M${centre} ${centre - 7}l7 7-7 7-7-7z` });
  if (!device) return diamond;
  return svg('g', { class: 'contact', onclick: () => onSelect(device.id) },
    tooltip(device), svg('circle', { class: 'contact-target', cx: centre, cy: centre, r: 12 }), diamond,
    device.id === selected && svg('circle', { class: 'contact-selected', cx: centre, cy: centre, r: 11 }));
}

function describeScope({ dots, older }) {
  const count = (tone) => dots.filter((dot) => dot.tone === tone).length;
  const parts = [`${count('online') + count('new')} seen now`, `${count('new')} of them new`, `${count('away')} away`];
  if (older) parts.push(`${older} last seen over a week ago and not shown`);
  return `Contact scope: ${plural(dots.length, 'device')} placed by type and by how recently each was seen. ${parts.join(', ')}.`;
}

const legendEntry = (className, mark, text) => el('span', { class: className }, `${mark} ${text}`);

/** Returns { node, update(devices, selectedId) }. The sweep keeps turning across updates. */
export function createScope(onSelect) {
  const contacts = svg('g');
  const picture = svg('svg', { class: 'scope', viewBox: `0 0 ${size} ${size}`, role: 'img' }, backdrop(), contacts);
  const olderNote = el('span', { hidden: true });
  const node = panel({ class: 'scope-panel stack tight' },
    el('div', { class: 'label row apart' }, el('span', null, 'Contact scope'), el('span', null, 'ring = last seen')),
    picture,
    el('div', { class: 'label row' },
      legendEntry('tone-aqua', '■', 'online'), legendEntry('tone-amber', '■', 'new'),
      legendEntry('legend-away', '■', 'away'), legendEntry('', '◆', 'this machine'), olderNote));

  let drawn = '';
  function update(devices, selected) {
    const placed = layout(devices, now());
    const self = devices.find((device) => device.thisMachine);
    const signature = JSON.stringify([selected, self?.id, placed.dots.map((dot) =>
      [dot.device.id, Math.round(dot.x), Math.round(dot.y), dot.tone, dot.label?.text, displayName(dot.device), stateOf(dot.device).text])]);
    if (signature === drawn) return;
    drawn = signature;
    contacts.replaceChildren(thisMachine(self, selected, onSelect), ...placed.dots.map((dot) => contact(dot, selected, onSelect)));
    picture.setAttribute('aria-label', describeScope(placed));
    olderNote.hidden = placed.older === 0;
    olderNote.textContent = `+${placed.older} older than 7 days`;
  }
  return { node, update };
}
