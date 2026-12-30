// Where the user is in the list of devices. Module state, so it survives a
// change of view. No DOM here.

import { displayName } from './device-info.js';

/** last is the id of the device whose page was opened last. */
export const place = { filter: 'all', search: '', last: null };

let list = []; // [{ id, name }], in the order shown
let listScroll = 0;
let returning = false;

const indexOfDevice = (id) => list.findIndex((entry) => entry.id === id);

/** Keeps the devices as shown, and how far down the list was. */
export function rememberList(devices, scrollY) {
  list = devices.map((device) => ({ id: device.id, name: displayName(device) }));
  listScroll = scrollY;
}

/** The page of a device is open. */
export function showDevice(id, name) {
  place.last = id;
  const at = indexOfDevice(id);
  if (at >= 0) list[at] = { id, name };
  returning = true;
}

/** The devices around one in the list, or null when it is not in it. */
export function neighbours(id) {
  const at = indexOfDevice(id);
  if (at < 0) return null;
  const entry = (index) => (list[index] ? { ...list[index] } : null);
  return { previous: entry(at - 1), next: entry(at + 1), position: at + 1, total: list.length };
}

export function forgetDevice(id) {
  list = list.filter((entry) => entry.id !== id);
  if (place.last === id) place.last = null;
}

/**
 * Where to go back to, once after a device page, else null. The id is null when
 * that device was forgotten since: the scroll position still holds.
 */
export function takeReturn() {
  if (!returning) return null;
  returning = false;
  return { id: place.last, scrollY: listScroll };
}
