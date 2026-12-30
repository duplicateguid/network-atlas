// The changes view: what came, went and changed on the network.

import * as api from '../api.js';
import { button, choice, el, failure, loading, redraw } from '../components.js';
import { renameDevice, saveEdit } from '../device-actions.js';
import { CHANGE_RECORDED, DEVICE_CHANGED, DEVICE_REMOVED, RESYNC, SCAN_PROGRESS } from '../events.js';
import { number } from '../format.js';
import { singleFlight } from '../single-flight.js';
import { comparisonBar, feed, nothing } from './changes/feed.js';
import { focusRow, redrawKeyed } from './changes/focus.js';
import { kinds, ranges, stillNeedsLook } from './changes/kinds.js';
import { attention, online } from './changes/side.js';

const second = 1000;
const dayTick = 60 * second; // "Today" becomes "Yesterday"
const reloadDelay = second;
// 30 days can hold thousands of changes, too many to draw at once.
const pageSize = 50;

// Kept while another view is shown, so that coming back finds things as they were.
const remembered = { range: ranges[0].id, kind: kinds[0].id };

function rememberFrom(query) {
  for (const [name, options] of [['range', ranges], ['kind', kinds]]) {
    const asked = query.get(name);
    if (options.some(({ id }) => id === asked)) remembered[name] = asked;
  }
}

class ChangesView {
  constructor(root, context) {
    this.context = context;
    this.root = root;
    this.response = null; // the last model.ChangesResponse of the chosen range
    this.failed = false;
    // { attention, online } of the last response: they do not depend on the
    // range, so they stay while another one loads, or fails to.
    this.side = null;
    this.devices = null; // the stored devices by id
    this.revision = 0; // counts what events and edits did to devices
    this.limit = pageSize;
    this.allAttention = false;
    this.changesFlight = null;
    this.devicesFlight = singleFlight(() => this.fetchDevices(), reloadDelay);
    rememberFrom(context.query);

    this.rangeRow = el('div');
    this.kindRow = el('div');
    this.problem = el('div');
    this.comparison = el('div');
    this.feed = el('div', { class: 'stack' });
    this.more = el('div');
    this.feedSection = el('section', { class: 'stack', tabindex: '-1', 'aria-label': 'Changes' }, this.feed, this.more);
    this.attention = el('section', { tabindex: '-1', 'aria-label': 'Needs a look' });
    this.online = el('section', { 'aria-label': 'Devices online' });
  }

  mount() {
    this.root.append(el('div', { class: 'columns changes-view' },
      el('div', { class: 'wide stack' },
        el('div', { class: 'row apart' }, el('h1', null, 'Changes'), this.rangeRow),
        this.kindRow, this.problem, this.comparison, this.feedSection),
      el('aside', { class: 'side stack' }, this.attention, this.online)));
    this.listen();
    this.devicesFlight.request();
    this.openRange();
  }

  // --- Data ---

  listen() {
    const { on, every } = this.context;
    on(CHANGE_RECORDED, ({ change }) => {
      // The user's own edits are in the device's history, not in this feed.
      if (change?.kind !== 'edited') this.changesFlight.request();
    });
    on(DEVICE_CHANGED, ({ device }) => this.merge(device));
    on(DEVICE_REMOVED, ({ deviceId }) => this.updateDevices((devices) => devices.delete(deviceId)));
    on(SCAN_PROGRESS, ({ scan }) => scan.status !== 'running' && this.reload());
    on(RESYNC, () => this.reload());
    every(dayTick, () => this.render());
  }

  reload() {
    this.devicesFlight.request();
    this.changesFlight.request();
  }

  /** Each range has its own flight, so it need not wait for the one before. */
  openRange() {
    this.changesFlight?.stop();
    this.response = null;
    this.failed = false;
    this.limit = pageSize;
    this.problem.replaceChildren();
    const flight = singleFlight(() => this.fetchChanges(flight), reloadDelay);
    this.changesFlight = flight;
    this.render();
    flight.request();
  }

  async fetchChanges(flight) {
    const outdated = () => flight !== this.changesFlight || this.context.signal.aborted;
    try {
      const response = await api.changes(remembered.range, this.context.signal);
      if (outdated()) return;
      this.context.setNetwork(response.network);
      this.response = response;
      this.side = { attention: response.attention, online: response.online };
      this.failed = false;
      this.clearProblem();
    } catch (error) {
      if (outdated() || error.name === 'AbortError') return;
      this.failed = true;
      // An equal panel stays, so its button keeps the focus and the alert is not repeated.
      redraw(this.problem, [failure('Changes unavailable', error, () => this.reload())]);
    }
    this.render();
  }

  clearProblem() {
    // "Try again" goes with the panel, so its focus moves to the feed.
    if (this.problem.contains(document.activeElement)) this.feedSection.focus({ preventScroll: true });
    this.problem.replaceChildren();
  }

  /** Tells what the feed cannot: which devices are still stored, and are known. */
  async fetchDevices() {
    const { revision } = this;
    try {
      const response = await api.devices(this.context.signal);
      if (this.context.signal.aborted) return;
      if (this.devices && revision !== this.revision) return; // it may be older; another load follows
      this.devices = new Map(response.devices.map((device) => [device.id, device]));
    } catch {
      return; // the feed works without; the next reload tries again
    }
    this.render();
  }

  updateDevices(change) {
    this.revision += 1;
    this.devicesFlight.changed();
    if (!this.devices) return;
    change(this.devices);
    this.render();
  }

  merge(device) {
    this.updateDevices((devices) => devices.set(device.id, device));
  }

  // --- Actions ---

  choose(name, id) {
    if (remembered[name] === id) return;
    remembered[name] = id;
    this.limit = pageSize;
    if (name === 'range') this.openRange();
    else this.render();
  }

  /** Takes over the device of an edit's response, if there is one. */
  async apply(edit) {
    const response = await edit;
    if (response && !this.context.signal.aborted) this.merge(response.device);
  }

  async rename(deviceId, changeId) {
    const device = this.devices?.get(deviceId);
    if (!device) return;
    await this.apply(renameDevice(this.context, device));
    // A live update can replace the button behind the dialog, which then has
    // nowhere to give the focus back to.
    if (this.context.signal.aborted || document.activeElement !== document.body) return;
    focusRow(this.feed, changeId, this.feedSection);
  }

  markKnown(deviceId) {
    return this.apply(saveEdit(this.context, deviceId, { known: true }));
  }

  showMore(changes) {
    const first = changes[this.limit];
    this.limit += pageSize;
    this.render();
    focusRow(this.feed, first?.id, this.feedSection);
  }

  // --- Drawing ---

  render() {
    this.renderFilters();
    this.renderFeed();
    if (this.response) redraw(this.comparison, [comparisonBar(this.response.comparison)]);
    this.renderSide();
  }

  renderSide() {
    if (!this.side) return;
    this.renderAttention();
    redraw(this.online, [online(this.side.online)]);
  }

  renderFilters() {
    const changes = this.response?.changes;
    const label = (kind) => (changes ? `${kind.label} ${number(changes.filter(kind.has).length)}` : kind.label);
    redraw(this.rangeRow, [choice('Period', ranges, remembered.range, (id) => this.choose('range', id))]);
    redraw(this.kindRow, [choice('Kind of change', kinds.map((kind) => ({ id: kind.id, label: label(kind) })),
      remembered.kind, (id) => this.choose('kind', id))]);
  }

  visible() {
    return this.response.changes.filter(kinds.find(({ id }) => id === remembered.kind).has);
  }

  renderFeed() {
    if (!this.response) {
      this.comparison.replaceChildren();
      this.more.replaceChildren();
      redraw(this.feed, [!this.failed && loading('Reading the stored changes')]);
      return;
    }
    const changes = this.visible();
    const period = ranges.find(({ id }) => id === remembered.range).label;
    redrawKeyed(this.feed, changes.length ? feed(changes.slice(0, this.limit), this.devices, {
      onName: (deviceId, changeId) => this.rename(deviceId, changeId),
      onKnown: (deviceId) => this.markKnown(deviceId),
    }) : [nothing(this.response.changes.length > 0, period)], this.feedSection);
    this.renderMore(changes.length - this.limit);
  }

  renderMore(left) {
    redrawKeyed(this.more, [left > 0 && button(
      `Show ${Math.min(pageSize, left)} more of ${number(left)}`, () => this.showMore(this.visible()), { 'data-key': 'more' })], this.feedSection);
  }

  renderAttention() {
    const items = this.side.attention.filter((item) => !this.devices || stillNeedsLook(item, this.devices.get(item.deviceId)));
    redrawKeyed(this.attention, [attention(items, this.devices, {
      all: this.allAttention,
      onAll: () => {
        this.allAttention = true;
        this.attention.focus({ preventScroll: true });
        this.render();
      },
      onKnown: (deviceId) => this.markKnown(deviceId),
    })], this.attention);
  }

  leave() {
    this.changesFlight.stop();
    this.devicesFlight.stop();
  }
}

export default {
  title: 'Changes',
  mount(root, context) {
    const view = new ChangesView(root, context);
    view.mount();
    return () => view.leave();
  },
};
