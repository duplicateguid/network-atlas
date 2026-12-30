// The tables of collectors and of recent runs, and the scans that are running.

import { button, chip, el, running, table } from '../../components.js';
import { number } from '../../format.js';
import {
  collectorFound, collectorLastRun, collectorMark, collectorTook, moment, progressText, runFound, runMark, runTook, tierLabel, triggerLabel,
} from './text.js';

/** How many runs are shown until the user asks for the rest. */
export const shownRuns = 5;

const markChip = ({ text, tone }) => chip(text, tone);

const columns = (...labels) => labels.map((label) => ({ label, class: `col-${label.toLowerCase().replace(' ', '-')}` }));
export const collectorTable = (body) =>
  table(columns('Collector', 'Tier', 'Last run', 'Took', 'Result', 'Found'), body, { class: 'scan-table' });
export const runTable = (body) =>
  table(columns('Started', 'Tier', 'Why', 'Took', 'Result', 'Found'), body, { class: 'scan-table' });

const line = (cells) => cells.map(({ content, class: extra }) => el('td', { class: extra }, content));

export const collectorRow = (state) => el('tr', null,
  el('th', { scope: 'row', class: 'wrap' }, state.label || state.name),
  line([
    { content: tierLabel(state.tier) }, { content: collectorLastRun(state) }, { content: collectorTook(state), class: 'mono' },
    { content: markChip(collectorMark(state)) }, { content: collectorFound(state), class: 'dim wrap' },
  ]));

export const runRow = (run) => el('tr', null,
  el('th', { scope: 'row' }, moment(run.startedAt)),
  line([
    { content: tierLabel(run.tier) }, { content: triggerLabel(run.trigger) }, { content: runTook(run), class: 'mono' },
    { content: markChip(runMark(run)) }, { content: runFound(run), class: 'dim wrap' },
  ]));

export const messageRow = (text) => el('tr', null, el('td', { colspan: 6, class: 'dim' }, text));

export const moreRuns = (runs, all, onAll) => !all && runs.length > shownRuns
  && button(`Show all ${number(runs.length)}`, onAll, { 'data-key': 'all-runs' });

/** The words about a running scan. Its bar is separate, so that it is not restarted. */
export function progressWords(run) {
  const { title, figures } = progressText(run);
  return el('div', { class: 'row apart' }, el('strong', { class: 'wrap' }, title), el('span', { class: 'mono dim' }, figures));
}

export function progressBar(run) {
  const { done, total } = run.progress;
  const label = `${tierLabel(run.tier)} progress`;
  return total > 0 ? el('progress', { class: 'scan-progress', max: total, value: done, 'aria-label': label }) : running(label);
}
