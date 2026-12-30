// When the sweep and the inventory run by themselves.

import { el, panel, redraw } from '../../components.js';
import { checkbox, createForm, field } from './form.js';
import { intervalText } from './text.js';

const intervals = [5, 15, 30, 60, 180, 360, 720, 1440];
const defaultTime = '06:00';

/** The choices, with the stored one among them when it is another. */
export function intervalOptions(stored) {
  const minutes = [...new Set([...intervals, stored])].filter((value) => value > 0).sort((a, b) => a - b);
  return [...minutes.map((value) => ({ id: String(value), label: intervalText(value) })), { id: '0', label: 'Only when I ask' }];
}

export const readSchedule = ({ sweepIntervalMinutes, inventoryAt }) => ({
  interval: String(sweepIntervalMinutes), daily: inventoryAt !== '', time: inventoryAt || defaultTime,
});
export const composeSchedule = ({ interval, daily, time }) => ({
  sweepIntervalMinutes: Number(interval), inventoryAt: daily ? time : '',
});
export const checkSchedule = ({ daily, time }) => (daily && !time ? 'Choose a time for the inventory' : '');

/** Returns { node, update(settings, savedSection) }. onSave is that of createForm. */
export function createSchedule(onSave) {
  const interval = el('select', { class: 'field' });
  const daily = el('input', { type: 'checkbox' });
  const time = el('input', { class: 'field time', type: 'time' });
  const timeRow = field('Inventory at', time);
  const showTime = (draft) => { timeRow.hidden = !draft.values().daily; };
  const form = createForm({
    section: 'schedule', label: 'Schedule', read: readSchedule, compose: composeSchedule, check: checkSchedule, onSave,
    controls: { interval, daily, time },
    onEdit: (name, draft) => showTime(draft),
    body: [field('Sweep every', interval), checkbox('Run the inventory every day', daily), timeRow],
  });

  function update(settings, savedSection) {
    const { sweepIntervalMinutes } = settings.schedule;
    redraw(interval, intervalOptions(sweepIntervalMinutes).map(({ id, label }) => el('option', { value: id }, label)));
    form.update(settings, savedSection);
    showTime(form.draft);
  }
  return { node: panel({ class: 'stack tight' }, el('h2', null, 'Schedule'), form.node), update };
}
