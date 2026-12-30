// The panels beside the feed: what needs a look, and how many devices were online.

import { button, el, panel, svg } from '../../components.js';
import { displayName } from '../../device-info.js';
import { clock, dayMonth, plural } from '../../format.js';
import { deviceHref } from '../../routes.js';
import { attentionText } from './kinds.js';

const hour = 60 * 60 * 1000;
const shownAttention = 6;

function attentionRow(item, device, onKnown) {
  const { deviceId } = item;
  const name = device ? displayName(device) : item.deviceName;
  return el('li', { class: 'attention-item', 'data-row': deviceId, tabindex: '-1' },
    el('div', { class: 'wrap' },
      el('a', { href: deviceHref(deviceId), 'data-key': `${deviceId}-open` }, name), ` ${attentionText(item, device)}`),
    button('Mark known', () => onKnown(deviceId), { 'data-key': `${deviceId}-known`, 'aria-label': `Mark known: ${name}` }));
}

/** items is the attention list, devices a Map by id or null. */
export function attention(items, devices, { all, onAll, onKnown }) {
  const shown = all ? items : items.slice(0, shownAttention);
  const more = items.length - shown.length;
  return panel({ tone: items.length ? 'amber' : undefined, class: 'stack tight' },
    el('h2', null, 'Needs a look'),
    items.length
      ? el('ul', { class: 'attention' }, shown.map((item) => attentionRow(item, devices?.get(item.deviceId), onKnown)))
      : el('span', { class: 'dim' }, 'Nothing right now.'),
    more > 0 && el('div', null, button(`Show ${more} more`, onAll, { 'data-key': 'more' })));
}

/** One bar for each block of a model.OnlineSeries, as { count, title }. */
export function onlineBars({ start, blockHours, counts }) {
  const length = blockHours * hour;
  return counts.map((count, index) => {
    const from = Date.parse(start) + index * length;
    return { count, title: `${dayMonth(from)}, ${clock(from)} to ${clock(from + length)}: ${plural(count, 'device')}` };
  });
}

/** The scale starts at zero, so the height of a bar can be compared. */
function bar({ count, title }, index, most) {
  return svg('g', { class: 'online-bar' }, svg('title', null, title),
    svg('rect', { class: 'online-target', x: index, y: 0, width: 1, height: most }),
    svg('rect', { class: 'online-count', x: index + 0.1, y: most - count, width: 0.8, height: count }));
}

export function online(series) {
  const bars = onlineBars(series);
  const highest = Math.max(0, ...series.counts);
  const most = Math.max(1, highest); // the chart needs a height when every count is 0
  const least = Math.min(...series.counts);
  return panel({ class: 'stack tight' },
    el('h2', null, 'Devices online'),
    el('div', { class: 'row apart small dim' },
      el('span', null, `7 days, peak per ${plural(series.blockHours, 'hour')}`), el('span', null, `Highest ${highest}`)),
    svg('svg', {
      class: 'online', viewBox: `0 0 ${Math.max(1, bars.length)} ${most}`, preserveAspectRatio: 'none', role: 'img',
      'aria-label': `Devices online over 7 days, between ${least} and ${highest}`,
    }, bars.map((entry, index) => bar(entry, index, most))),
    el('div', { class: 'row apart small dim' }, el('span', null, dayMonth(series.start)), el('span', null, 'Now')));
}
