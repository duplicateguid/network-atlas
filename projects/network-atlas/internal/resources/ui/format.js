// Times and numbers as text. "Now" is the server's clock, so that a page on
// another machine with a wrong clock still says "2 minutes ago" correctly.

const second = 1000;
const minute = 60 * second;
const hour = 60 * minute;
const day = 24 * hour;

let offset = 0;

export function setServerTime(generatedAt) {
  const time = Date.parse(generatedAt);
  if (!Number.isNaN(time)) offset = time - Date.now();
}
export const now = () => Date.now() + offset;

const locale = 'en-GB';
const clockFormat = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' });
const secondsFormat = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const dayFormat = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short' });
const dateFormat = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', year: 'numeric' });
const numberFormat = new Intl.NumberFormat('en');

const formatted = (format, value) => (value ? format.format(new Date(value)) : '');
/** 13:45 */
export const clock = (value) => formatted(clockFormat, value);
/** 13:19:04 */
export const clockSeconds = (value) => formatted(secondsFormat, value);
/** 27 Dec */
export const dayMonth = (value) => formatted(dayFormat, value);
/** 3 Nov 2026 */
export const date = (value) => formatted(dateFormat, value);
/** 4,212 */
export const number = (value) => numberFormat.format(value);

export const plural = (count, one, many = `${one}s`) => `${number(count)} ${count === 1 ? one : many}`;
/** 8 becomes "08", as the readouts show it. */
export const pad2 = (count) => String(count).padStart(2, '0');

function largestUnit(ms) {
  if (ms >= day) return [Math.floor(ms / day), 'd', 'day'];
  if (ms >= hour) return [Math.floor(ms / hour), 'h', 'hour'];
  if (ms >= minute) return [Math.floor(ms / minute), 'min', 'minute'];
  return [Math.max(0, Math.floor(ms / second)), 's', 'second'];
}

/** A length of time as "3 h", or "3 hours" when long is set. */
export function duration(ms, long = false) {
  const [count, short, name] = largestUnit(ms);
  return long ? plural(count, name) : `${count} ${short}`;
}

/** "3 h ago", or "3 hours ago" when long is set. Empty when there is no time. */
export function ago(value, long = false) {
  if (!value) return '';
  const ms = now() - Date.parse(value);
  return ms < 5 * second ? 'just now' : `${duration(ms, long)} ago`;
}

/** 3250585 becomes "3.1 MB". */
export function bytes(count) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let value = count;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${unit === 0 ? value : value.toFixed(1)} ${units[unit]}`;
}
