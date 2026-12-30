// The three ways of discovering, and the scans that are running.

import { chip, el, panel, redraw } from '../../components.js';
import { redrawKeyed } from '../changes/focus.js';
import { action } from './form.js';
import { progressBar, progressWords } from './runs.js';
import { isRunning, reachText, tierText } from './text.js';

const tiers = [
  {
    id: 'listen', title: 'Listen',
    text: 'Watches the neighbour table and mDNS announcements, so a device shows up soon after it joins. Sends no probes; the mDNS service it listens through asks its own questions.',
  },
  {
    id: 'sweep', title: 'Sweep', action: 'Run a sweep',
    text: 'Probes the approved networks. Confirms who is still here and finds quiet devices.',
  },
  {
    id: 'inventory', title: 'Inventory', action: 'Run the inventory',
    text: 'The slow, rarely changing parts: services, names, service banners, and the hardware and listening sockets of this machine.',
    note: reachText,
  },
];

function tierPanel(tier, status, schedule, onRun) {
  const { chip: mark, figures } = tierText(status, schedule);
  return [
    el('div', { class: 'tier-head' }, el('h2', null, tier.title), chip(mark.text, mark.tone)),
    el('div', { class: 'dim' }, tier.text),
    tier.note && el('div', { class: 'dim small' }, tier.note),
    el('div', { class: 'mono' }, figures),
    tier.action && el('div', { class: 'tier-action' },
      action(tier.action, () => onRun(tier.id), { 'data-key': tier.id, 'aria-disabled': String(status.running) })),
  ];
}

/** Returns { node, update(statuses, schedule) }. onRun(tier) starts one. */
export function createTiers(onRun) {
  const panels = new Map(tiers.map((tier) => [tier.id, panel({ class: 'stack tight', tabindex: '-1' })]));
  const node = el('div', { class: 'tiers' }, [...panels.values()]);

  function update(statuses, schedule) {
    for (const tier of tiers) {
      const place = panels.get(tier.id);
      const status = statuses.find((entry) => entry.tier === tier.id);
      place.hidden = !status;
      if (status) redrawKeyed(place, tierPanel(tier, status, schedule, onRun), place);
    }
  }
  return { node, update };
}

/** A panel for each scan that is running. Returns { node, update(runs, statuses) }. */
export function createProgress() {
  const places = ['sweep', 'inventory'].map((tier) => {
    const words = el('div');
    const bar = el('div');
    return { tier, words, bar, node: panel({ class: 'stack tight', hidden: true }, words, bar) };
  });
  const node = el('div', { class: 'stack progress' }, places.map((place) => place.node));

  function update(runs, statuses) {
    for (const { tier, words, bar, node: place } of places) {
      // A run that was cut off stays "running" in the store; its tier does not.
      const active = statuses.some((status) => status.tier === tier && status.running);
      const run = active && runs.find((entry) => entry.tier === tier && isRunning(entry));
      place.hidden = !run;
      redraw(words, [run && progressWords(run)]);
      redraw(bar, [run && progressBar(run)]);
    }
    node.hidden = places.every((place) => place.node.hidden);
  }
  return { node, update };
}
