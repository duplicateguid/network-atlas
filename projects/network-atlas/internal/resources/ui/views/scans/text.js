// What the scans view says about runs, collectors, tiers and requests. No DOM here.

import { ago, clock, dayMonth, duration, now, number, plural } from '../../format.js';

/** How far discovery reaches. */
export const reachText = 'Host probes go only to private networks you approved (here or in the configuration file), but mDNS questions go out on every network this machine is on, approved or not.';

const second = 1000;
const RUNNING = 'running';

/** A time as "13:45", with the day in front when it is not today. */
export function moment(value) {
  if (!value) return '';
  const day = dayMonth(value);
  return day === dayMonth(now()) ? clock(value) : `${day} ${clock(value)}`;
}

/** How long something took: "0.1 s", "38 s" or "1 min 20 s". */
export function took(ms) {
  if (ms < 10 * second) return `${(ms / second).toFixed(1)} s`;
  const whole = Math.round(ms / second);
  if (whole < 60) return `${whole} s`;
  const rest = whole % 60;
  return rest ? `${Math.floor(whole / 60)} min ${rest} s` : `${whole / 60} min`;
}

const own = (table, key, fallback) => (Object.hasOwn(table, key) ? table[key] : fallback);

const tierLabels = { listen: 'Listen', sweep: 'Sweep', inventory: 'Inventory' };
export const tierLabel = (tier) => own(tierLabels, tier, tier);

const triggers = { schedule: 'Schedule', manual: 'On request', import: 'Imported' };
export const triggerLabel = (trigger) => own(triggers, trigger, trigger);

const runMarks = {
  [RUNNING]: { text: 'Running', tone: 'blue' },
  ok: { text: 'OK', tone: 'aqua' },
  failed: { text: 'Failed', tone: 'red' },
  cancelled: { text: 'Cancelled', tone: 'dim' },
};
const collectorMarks = {
  ...runMarks,
  timeout: { text: 'Timed out', tone: 'amber' },
  unavailable: { text: 'Not installed', tone: 'amber' },
  'not-applicable': { text: 'Not here', tone: 'dim' },
  paused: { text: 'Paused', tone: 'amber' },
};
const unknownMark = (status) => ({ text: status, tone: 'dim' });
export const runMark = ({ status }) => own(runMarks, status, unknownMark(status));
export const collectorMark = ({ status }) => own(collectorMarks, status, unknownMark(status));

export const isRunning = (run) => run?.status === RUNNING;

const elapsed = (run) => Math.max(0, now() - Date.parse(run.startedAt));

export const runTook = (run) => took(isRunning(run) ? elapsed(run) : run.durationMs);
export const runFound = (run) => run.error || (run.status === 'cancelled' ? 'Stopped before it finished' : `${number(run.progress.answered)} answered`);

/** The listeners never finish, so they have no duration. */
export function collectorTook(state) {
  if (state.tier === 'listen') return ['ok', RUNNING].includes(state.status) ? 'live' : '';
  return state.lastRunAt ? took(state.durationMs) : '';
}

export function collectorLastRun(state) {
  if (isRunning(state)) return state.tier === 'listen' ? 'live' : 'now';
  return state.lastRunAt ? ago(state.lastRunAt) : 'never';
}

export function collectorFound(state) {
  const retry = state.status === 'paused' && state.retryAfter && `Tries again ${moment(state.retryAfter)}.`;
  return [state.summary, retry].filter(Boolean).join(' ');
}

/** The headline and the figures of a running scan. */
export function progressText(run) {
  const { step, steps, done, total, target, answered } = run.progress;
  return {
    title: [`${tierLabel(run.tier)} running`, target && `probing ${target}`].filter(Boolean).join(' · '),
    figures: [
      steps > 0 && `step ${step} of ${steps}`,
      total > 0 && `${number(done)} of ${plural(total, 'address', 'addresses')}`,
      `${number(answered)} answered`, duration(elapsed(run)),
    ].filter(Boolean).join(' · '),
  };
}

const joined = (...parts) => parts.filter(Boolean).join(' · ');

function listenText(tier) {
  return {
    chip: tier.running ? { text: 'Listening', tone: 'aqua' } : { text: 'Not listening', tone: 'amber' },
    figures: joined(`${plural(tier.eventsToday, 'sighting')} today`, tier.lastAt && `last ${ago(tier.lastAt)}`),
  };
}

export const intervalText = (minutes) =>
  (minutes % 60 === 0 ? plural(minutes / 60, 'hour') : plural(minutes, 'minute'));

function planned(tier, schedule) {
  if (!schedule) return { text: 'Scheduled', tone: 'dim' };
  if (tier === 'sweep') {
    return { text: schedule.sweepIntervalMinutes ? `Every ${intervalText(schedule.sweepIntervalMinutes)}` : 'On request', tone: 'dim' };
  }
  return { text: schedule.inventoryAt ? `Daily at ${schedule.inventoryAt}` : 'On request', tone: 'dim' };
}

/** A model.TierStatus as { chip: { text, tone }, figures }. schedule may still be unknown. */
export function tierText(tier, schedule) {
  if (tier.tier === 'listen') return listenText(tier);
  return {
    chip: tier.running ? runMarks[RUNNING] : planned(tier.tier, schedule),
    figures: joined(
      tier.lastAt ? `last ${moment(tier.lastAt)}` : 'never ran',
      tier.typicalDurationMs > 0 && `typically ${took(tier.typicalDurationMs)}`,
      Date.parse(tier.nextAt) > now() && `next ${moment(tier.nextAt)}`),
  };
}

// The names in a request come from devices. A line break or a control that turns
// the direction of text could make the preview read as something it is not.
const unprintable = /[\p{Cc}\p{Zl}\p{Zp}\u200e\u200f\u061c\u202a-\u202e\u2066-\u2069]+/gu;
const printable = (text) => String(text).replace(unprintable, ' ');
const named = (values) => (values ?? []).map(({ value, source }) => `${printable(value)} (${printable(source)})`);

function lines(label, values, none) {
  const shown = values.length ? values : [none];
  return shown.map((value, index) => `${(index ? '' : label).padEnd(11)}${value}`);
}

const previewed = (device) => [
  ...lines('vendor:', device.vendor ? [printable(device.vendor)] : [], 'none'),
  ...lines('mac:', [device.privateMac ? 'private (address not sent)' : 'not private (address not sent)'], ''),
  ...lines('names:', named(device.names), 'none'),
  ...lines('services:', (device.services ?? []).map(printable), 'none'),
  ...lines('probes:', named(device.probes), 'none'),
].join('\n');

/** The devices of a model.EnrichRequest as text. */
export const previewText = (request) => (request?.devices ?? []).map(previewed).join('\n\n');

export function lastCheckText(info) {
  const check = info?.lastCheck;
  if (!check) return 'not tested since Network Atlas started';
  if (check.ok) return `worked ${moment(check.at)} · ${took(check.durationMs)}`;
  return `failed ${moment(check.at)} · ${printable(check.error || 'no reason given')}`;
}

const cliLabels = { claude: 'Claude Code', copilot: 'GitHub Copilot' };
export const cliIds = Object.keys(cliLabels);
export const cliLabel = (cli) => own(cliLabels, cli, cli);

/** Where the models in the list come from. state is that of models.js. */
export function modelsText({ list, error, loading } = {}) {
  if (loading) return 'Reading the models';
  if (error) return `The models could not be read: ${error.message}.`;
  if (!list) return '';
  if (list.source === 'stale') return 'An earlier list: the CLI has not confirmed it lately.';
  if (list.source === 'fallback') return 'A built-in list: the CLI has not been read yet.';
  return list.cli === 'claude'
    ? "The CLI's own aliases. Each follows the newest model of its family."
    : 'Read from the CLI, at most an hour ago.';
}
