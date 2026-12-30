// The presence of a device as days of blocks. No DOM here.

import { clock, dayMonth } from '../../format.js';

const hour = 60 * 60 * 1000;
const listedGaps = 4;

const stateText = { seen: 'seen', missed: 'not seen', before: 'not found yet' };

function stateOf(block, end, firstSeen) {
  if (block === '1') return 'seen';
  return end <= firstSeen ? 'before' : 'missed';
}

/**
 * Splits a model.Presence into local days: [{ day, cells: [{ state, title }] }].
 * Blocks are aligned to UTC, so the first and last day may have fewer.
 */
export function heatDays(presence, firstSeen) {
  const start = Date.parse(presence.start);
  const length = presence.blockHours * hour;
  const days = [];
  for (const [index, block] of [...presence.blocks].entries()) {
    const from = start + index * length;
    const state = stateOf(block, from + length, Date.parse(firstSeen));
    const day = dayMonth(from);
    if (days.at(-1)?.day !== day) days.push({ day, cells: [] });
    days.at(-1).cells.push({ state, title: `${day}, ${clock(from)} to ${clock(from + length)}: ${stateText[state]}` });
  }
  return days;
}

/** The heatmap in words, for those who do not see it. */
export function heatSummary(presence, days) {
  const gaps = days.filter(({ cells }) => cells.some(({ state }) => state === 'missed')).map(({ day }) => day);
  const seen = `Seen in ${presence.percent}% of the ${presence.blockHours}-hour blocks`;
  if (!gaps.length) return `${seen}, without gaps`;
  if (gaps.length > listedGaps) return `${seen}, with gaps on ${gaps.length} days`;
  return `${seen}, with gaps on ${gaps.join(', ')}`;
}
