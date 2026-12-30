// The scans view: what runs when, what it found, and the settings.

import * as api from '../api.js';
import { el, failure, loading, redraw } from '../components.js';
import { confirm } from '../dialog.js';
import { AI_STATUS, RESYNC, SCAN_PROGRESS } from '../events.js';
import { plural } from '../format.js';
import { singleFlight } from '../single-flight.js';
import { focusRow, redrawKeyed } from './changes/focus.js';
import { createAI } from './scans/ai.js';
import { data } from './scans/data.js';
import { ranges } from './scans/ranges.js';
import { collectorRow, collectorTable, messageRow, moreRuns, runRow, runTable, shownRuns } from './scans/runs.js';
import { createSchedule } from './scans/schedule.js';
import { isRunning } from './scans/text.js';
import { createProgress, createTiers } from './scans/tiers.js';

const second = 1000;
const clockTick = 15 * second;
const reloadDelay = second;

const SCANS = 'scans';
const COLLECTORS = 'collectors';
const SETTINGS = 'settings';

/** Takes over a run of a live update: it may be new, and it says whether its tier runs. */
export function mergeRun(scans, run) {
  const known = scans.runs.some(({ id }) => id === run.id);
  return {
    ...scans,
    runs: known ? scans.runs.map((entry) => (entry.id === run.id ? run : entry)) : [run, ...scans.runs],
    tiers: scans.tiers.map((tier) => (tier.tier === run.tier ? { ...tier, running: isRunning(run) } : tier)),
  };
}

/** Takes over the AI status of a live update, which leaves out the CLI and the preview. */
export const mergeAI = (scans, ai) => ({ ...scans, ai: { ...ai, cli: ai.cli ?? scans.ai.cli, preview: ai.preview ?? scans.ai.preview } });

class ScansView {
  constructor(root, context) {
    this.context = context;
    this.root = root;
    this.scans = null; // the last model.ScansResponse
    this.collectors = null;
    this.settings = null; // the stored model.Settings
    this.settingsRevision = 0; // counts the settings that came with an answer to an action
    this.missed = []; // live updates since the running load of the scans began
    this.errors = new Map(); // by what could not be read
    this.allRuns = false;
    this.flights = {
      [SCANS]: singleFlight(() => this.fetchScans(), reloadDelay),
      [COLLECTORS]: singleFlight(() => this.fetchCollectors(), reloadDelay),
      [SETTINGS]: singleFlight(() => this.fetchSettings(), reloadDelay),
    };

    this.problem = el('div');
    this.progress = createProgress();
    this.tiers = createTiers((tier) => this.run(tier));
    this.collectorRows = el('tbody');
    this.runRows = el('tbody');
    this.moreRuns = el('div');
    this.runSection = el('section', { class: 'stack tight', tabindex: '-1', 'aria-label': 'Recent runs' },
      el('h2', null, 'Recent runs'), runTable(this.runRows), this.moreRuns);
    this.schedule = createSchedule((patch) => this.save(patch));
    this.ai = createAI(context.signal, {
      onSave: (patch) => this.save(patch), onTest: () => this.testCLI(), onRun: () => this.enrich(), onClear: () => this.clearSuggestions(),
    });
    this.ranges = el('section', { tabindex: '-1', 'aria-label': 'Approved ranges' });
    this.data = el('section', { tabindex: '-1', 'aria-label': 'Data' });
    this.waiting = el('div', null, loading('Reading the scans'));
    this.content = el('div', { class: 'stack', hidden: true },
      this.progress.node, this.tiers.node,
      el('div', { class: 'columns' },
        el('div', { class: 'wide stack' },
          el('section', { class: 'stack tight', 'aria-label': 'Collectors' }, el('h2', null, 'Collectors'), collectorTable(this.collectorRows)),
          this.runSection, this.ai.node),
        el('aside', { class: 'side stack' }, this.schedule.node, this.ranges, this.data)));
    // Without the settings there is nothing to change.
    this.ai.node.hidden = true;
    this.schedule.node.hidden = true;
  }

  mount() {
    this.view = el('div', { class: 'stack scans-view', tabindex: '-1' }, el('h1', null, 'Scans'), this.problem, this.waiting, this.content);
    this.root.append(this.view);
    const { on, every } = this.context;
    on(SCAN_PROGRESS, ({ scan }) => this.followScan(scan));
    on(AI_STATUS, ({ ai }) => this.followAI(ai));
    on(RESYNC, () => this.reload());
    every(clockTick, () => this.render());
    this.reload();
  }

  // --- Data ---

  reload() {
    for (const flight of Object.values(this.flights)) flight.request();
  }

  /** Runs a load, keeps what it threw, and tells whether there is an answer to use. */
  async fetch(name, load) {
    try {
      const answer = await load(this.context.signal);
      if (this.context.signal.aborted) return null;
      this.errors.delete(name);
      return answer;
    } catch (error) {
      if (this.context.signal.aborted || error.name === 'AbortError') return null;
      this.errors.set(name, error);
      this.showProblem();
      return null;
    }
  }

  async fetchScans() {
    this.missed = [];
    const response = await this.fetch(SCANS, api.scans);
    if (!response) return;
    this.context.setNetwork(response.network);
    // The answer may be older than the live updates that came while it was made.
    this.scans = this.missed.reduce((scans, merge) => merge(scans), response);
    this.render();
  }

  async fetchCollectors() {
    const response = await this.fetch(COLLECTORS, api.collectors);
    if (!response) return;
    this.collectors = response.collectors;
    this.render();
  }

  async fetchSettings() {
    const { settingsRevision } = this;
    const settings = await this.fetch(SETTINGS, api.settings);
    // An answer from before a save is out of date; another load follows it.
    if (settings && settingsRevision === this.settingsRevision) this.takeSettings(settings);
  }

  /** Takes over the answer to an action of this view, which is newer than a load that is running. */
  takeAnswer(settings, saved) {
    this.settingsRevision += 1;
    this.flights[SETTINGS].changed();
    this.takeSettings(settings, saved);
  }

  /** saved is the section that was just saved from here, if any. */
  takeSettings(settings, saved) {
    this.settings = settings;
    this.schedule.update(settings, saved);
    this.ai.updateSettings(settings, saved);
    this.schedule.node.hidden = false;
    this.render();
  }

  /** Applies a live update to what is shown, and to the answer that is on its way. */
  apply(merge) {
    this.missed.push(merge);
    if (!this.scans) return;
    this.scans = merge(this.scans);
    this.render();
  }

  followScan(run) {
    if (!run) return;
    const before = this.scans?.runs.find(({ id }) => id === run.id);
    this.apply((scans) => mergeRun(scans, run));
    // Other collectors run in each step. Within one, only the figures move.
    if (!isRunning(run) || before?.progress.step !== run.progress.step) this.flights[COLLECTORS].request();
    if (!isRunning(run)) this.flights[SCANS].request();
  }

  followAI(ai) {
    if (!ai) return;
    this.apply((scans) => mergeAI(scans, ai));
    this.flights[SCANS].request(); // for the preview of the next request
    this.flights[SETTINGS].request(); // the event also follows a change of them
  }

  // --- Actions ---

  async run(tier) {
    const run = await this.context.attempt(() => api.scanNow(tier));
    if (this.context.signal.aborted) return;
    if (run) this.followScan(run);
    else this.flights[SCANS].request();
  }

  /** Resolves with whether the settings were saved. */
  async save(patch) {
    const settings = await this.context.attempt(() => api.saveSettings(patch));
    if (this.context.signal.aborted) return false;
    if (settings) this.takeAnswer(settings, Object.keys(patch)[0]);
    // They may have been stored although the server could not apply them.
    else this.flights[SETTINGS].request();
    this.flights[SCANS].request();
    return Boolean(settings);
  }

  async approve(cidr) {
    const sure = await confirm({
      title: 'Approve this range', submit: 'Approve', kind: 'primary',
      text: `Scans will send probes to every address in ${cidr}, from the next run on. Approve it only if you may probe this network. The approval is for the range, so it also holds on another network that uses the same one. It can only be taken back in the configuration file.`,
    });
    if (!sure || this.context.signal.aborted) return;
    const settings = await this.context.attempt(() => api.approveSubnet(cidr));
    if (this.context.signal.aborted) return;
    if (settings) {
      this.apply((scans) => ({ ...scans, subnets: scans.subnets.map((subnet) => (subnet.cidr === cidr ? { ...subnet, approved: true } : subnet)) }));
      this.takeAnswer(settings);
      // A live update can replace the button behind the dialog, and the focus with it.
      if (document.activeElement === document.body) focusRow(this.ranges, cidr, this.ranges);
    }
    this.flights[SCANS].request();
  }

  async testCLI() {
    const check = await this.context.attempt(() => api.enrich('test'));
    if (this.context.signal.aborted) return;
    if (check) this.apply((scans) => ({ ...scans, ai: { ...scans.ai, cli: { ...scans.ai.cli, lastCheck: check } } }));
    this.reloadAI();
  }

  async enrich() {
    const status = await this.context.attempt(() => api.enrich('run'));
    if (this.context.signal.aborted) return;
    if (status) {
      this.apply((scans) => mergeAI(scans, status));
      if (!status.analysing) this.context.notify('No device is waiting to be sent');
    }
    this.reloadAI();
  }

  async clearSuggestions() {
    const sure = await confirm({
      title: 'Clear suggestions', submit: 'Clear',
      text: 'Every suggestion that waits for you is removed. Those you accepted stay. A device is asked about again only when what is known about it changes.',
    });
    if (!sure || this.context.signal.aborted) return;
    const answer = await this.context.attempt(() => api.clearSuggestions());
    if (this.context.signal.aborted) return;
    if (answer) this.context.notify(`${plural(answer.cleared, 'suggestion')} cleared`);
    this.reloadAI();
  }

  /** A refusal can mean that AI was turned off elsewhere, so both are read again. */
  reloadAI() {
    this.flights[SCANS].request();
    this.flights[SETTINGS].request();
  }

  showAllRuns() {
    this.allRuns = true;
    this.runSection.focus({ preventScroll: true });
    this.render();
  }

  // --- Drawing ---

  showProblem() {
    this.waiting.hidden = Boolean(this.scans || this.errors.has(SCANS));
    const [error] = this.errors.values();
    if (error) {
      // An equal panel stays, so its button keeps the focus and the alert is not repeated.
      redraw(this.problem, [failure(`Unavailable: ${[...this.errors.keys()].join(', ')}`, error, () => this.reload())]);
      return;
    }
    // "Try again" goes with the panel, so its focus moves to the view.
    if (this.problem.contains(document.activeElement)) this.view.focus({ preventScroll: true });
    this.problem.replaceChildren();
  }

  render() {
    if (this.collectors) {
      redraw(this.collectorRows, this.collectors.length ? this.collectors.map(collectorRow) : [messageRow('No collector has run yet.')]);
    }
    if (this.scans) this.renderScans();
    this.showProblem();
  }

  renderScans() {
    const { runs, tiers, subnets, storage, ai } = this.scans;
    this.content.hidden = false;
    this.progress.update(runs, tiers);
    this.tiers.update(tiers, this.settings?.schedule);
    this.renderRuns(runs);
    redrawKeyed(this.ranges, [ranges(subnets, this.settings?.schedule.approvedSubnets, (cidr) => this.approve(cidr))], this.ranges);
    redrawKeyed(this.data, [data(storage)], this.data);
    this.ai.node.hidden = !this.settings;
    if (this.settings) this.ai.updateStatus(ai);
  }

  renderRuns(runs) {
    const shown = this.allRuns ? runs : runs.slice(0, shownRuns);
    redraw(this.runRows, shown.length ? shown.map(runRow) : [messageRow('Nothing has run yet.')]);
    redrawKeyed(this.moreRuns, [moreRuns(runs, this.allRuns, () => this.showAllRuns())], this.runSection);
  }

  leave() {
    for (const flight of Object.values(this.flights)) flight.stop();
  }
}

export default {
  title: 'Scans',
  mount(root, context) {
    const view = new ScansView(root, context);
    view.mount();
    return () => view.leave();
  },
};
