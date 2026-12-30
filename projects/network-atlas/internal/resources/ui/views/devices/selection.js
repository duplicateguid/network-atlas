// Which device the side panel shows. remembered is { selected, automatic }:
// automatic marks a choice the page made, which only suits a window wide enough
// to show the panel beside the table.

import { byPresence, filters } from '../../device-info.js';

export function pick(remembered, id) {
  remembered.selected = id;
  remembered.automatic = false;
}

/** Keeps a selection that still exists; otherwise a wide window gets the newest device or the first. */
export function chooseDefault(remembered, devices, wide) {
  if (devices.some((device) => device.id === remembered.selected)) return;
  const sorted = [...devices].sort(byPresence);
  remembered.selected = wide ? (sorted.find(filters.new) ?? sorted[0])?.id ?? null : null;
  remembered.automatic = true;
}

/** The window became wide or narrow: the panel must not slide over a page unasked. */
export function resized(remembered, devices, wide) {
  if (wide) chooseDefault(remembered, devices, wide);
  else if (remembered.automatic) remembered.selected = null;
}
