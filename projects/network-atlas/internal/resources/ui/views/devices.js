// The devices view: contact scope, counts, AI suggestions and the table.

import * as api from '../api.js';
import { button, el, empty, failure, loading, redraw } from '../components.js';
import { saveEdit } from '../device-actions.js';
import { byPresence, filters, isNew, matches, primaryAddress, shortAddress } from '../device-info.js';
import { onEscape } from '../escape.js';
import { AI_STATUS, DEVICE_CHANGED, DEVICE_REMOVED, RESYNC, SCAN_PROGRESS } from '../events.js';
import { plural } from '../format.js';
import { place, rememberList, takeReturn } from '../place.js';
import { deviceHref } from '../routes.js';
import { singleFlight } from '../single-flight.js';
import { acceptAll, reviewItem } from '../suggestions.js';
import { createScope } from './devices/scope.js';
import { createReview } from './devices/review.js';
import { counts, createEnrichmentStrip, newContacts } from './devices/status.js';
import { createTable } from './devices/table.js';

const filterButtons = [
  { id: 'all', label: 'All' },
  { id: 'online', label: 'Online' },
  { id: 'new', label: 'New' },
  { id: 'unidentified', label: 'Unidentified' },
  { id: 'offline', label: 'Offline' },
];

const second = 1000;
const agesTick = 15 * second;
const reloadDelay = second;

const openDevice = (id) => { location.hash = deviceHref(id); };

/** What there is to review, in the order of the table, with the address to show. */
function reviewItems(devices) {
  return [...devices].sort(byPresence).flatMap((device) => {
    const item = reviewItem(device);
    if (!item) return [];
    const unnamed = !device.name && !device.hostname;
    return [{ ...item, unnamed, address: shortAddress(primaryAddress(device)) }];
  });
}

/** What accepting did, or '' when there is nothing to say. */
function acceptedText({ devices, missed }) {
  const parts = [];
  if (devices) parts.push(`Accepted suggestions for ${plural(devices, 'device')}.`);
  if (missed) parts.push(`${plural(missed, 'suggestion')} replaced meanwhile and not accepted.`);
  return parts.join(' ');
}

class DevicesView {
  constructor(root, context) {
    this.context = context;
    this.root = root;
    this.devices = [];
    this.shown = [];
    this.ai = null;
    this.loaded = false;
    this.marked = null;
    this.reviewing = false;
    this.accepting = false;
    this.frame = 0;
    this.list = singleFlight(() => this.fetchList(), reloadDelay);
    if (Object.hasOwn(filters, context.query.get('filter') ?? '')) place.filter = context.query.get('filter');

    this.scope = createScope(openDevice);
    this.table = createTable();
    this.strip = createEnrichmentStrip(() => this.openReview());
    this.reviewList = createReview({ onAccept: (items) => this.accept(items), onCancel: () => this.closeReview() });
    this.tiles = el('div', { class: 'tiles' });
    this.banner = el('div');
    this.problem = el('div');
    this.filterRow = el('div', { class: 'row', role: 'group', 'aria-label': 'Filter devices' });
    this.message = el('div');
  }

  mount() {
    this.root.append(loading('Reading the stored devices'));
    // Esc only leaves a field: there is nowhere else to go from here.
    this.stopEscape = onEscape(() => {});
    this.listen();
    this.load();
  }

  build() {
    const search = el('input', {
      class: 'field', type: 'search', value: place.search, placeholder: 'name, IP, MAC, vendor, service',
      autocomplete: 'off', spellcheck: 'false', oninput: () => {
        place.search = search.value.trim();
        this.render();
      },
    });
    this.root.replaceChildren(el('section', { class: 'centred stack' },
      el('h1', null, 'Devices'),
      this.problem,
      el('div', { class: 'overview' }, this.scope.node,
        el('div', { class: 'stack' }, this.tiles, this.banner, this.strip.node)),
      this.reviewList.node,
      el('div', { class: 'row' }, el('label', { class: 'searchbox' }, 'Search', search), this.filterRow),
      this.table.node, this.message));
  }

  // --- Data ---

  load() {
    this.list.request();
  }

  async fetchList() {
    try {
      const response = await api.devices(this.context.signal);
      this.context.setNetwork(response.network);
      this.devices = response.devices;
      this.ai = response.ai;
      this.show();
    } catch (error) {
      if (error.name !== 'AbortError') this.showProblem(error);
    }
  }

  show() {
    this.problem.replaceChildren();
    if (this.loaded) {
      this.render();
      return;
    }
    this.loaded = true;
    this.build();
    const back = takeReturn();
    this.marked = back?.id ?? null;
    this.render();
    if (back) this.restore(back);
  }

  /** Puts the list where it was before a device page was opened. */
  restore({ id, scrollY }) {
    scrollTo(0, scrollY);
    const row = this.table.find(id);
    if (!row) return;
    const { top, bottom } = row.getBoundingClientRect();
    if (top < 0 || bottom > innerHeight) row.scrollIntoView({ block: 'nearest' });
    const active = document.activeElement;
    if (active === document.body || active?.localName === 'main') row.querySelector('a').focus({ preventScroll: true });
  }

  showProblem(error) {
    const box = failure('Devices unavailable', error, () => this.load());
    if (this.loaded) this.problem.replaceChildren(box);
    else this.root.replaceChildren(el('div', { class: 'centred stack' }, el('h1', null, 'Devices'), box));
  }

  listen() {
    const { on, every } = this.context;
    on(DEVICE_CHANGED, ({ device }) => this.merge(device));
    on(DEVICE_REMOVED, ({ deviceId }) => this.remove(deviceId));
    on(AI_STATUS, ({ ai }) => {
      // The event leaves the CLI out; keep the one from the last response.
      this.ai = { ...ai, cli: this.ai?.cli };
      this.schedule();
    });
    on(SCAN_PROGRESS, ({ scan }) => {
      if (scan.status !== 'running') this.load();
    });
    on(RESYNC, () => this.load());
    every(second, () => this.ai?.analysing && this.strip.update(this.ai));
    every(agesTick, () => this.schedule());
  }

  merge(device) {
    const index = this.devices.findIndex((known) => known.id === device.id);
    if (index < 0) {
      this.load(); // a new device: the event has no presence to show
      return;
    }
    this.list.changed();
    this.devices[index] = { ...device, new: isNew(device), presence: this.devices[index].presence };
    this.schedule();
  }

  remove(id) {
    this.list.changed();
    this.devices = this.devices.filter((device) => device.id !== id);
    this.schedule();
  }

  // --- Edits ---

  /** Takes over the device of an edit's response, if there is one. */
  async apply(edit) {
    const response = await edit;
    if (response) this.merge(response.device);
  }

  filterBy(filter) {
    place.filter = filter;
    this.render();
  }

  // --- Suggestions ---

  openReview() {
    this.reviewing = true;
    this.render();
    this.reviewList.focus();
  }

  closeReview() {
    this.reviewing = false;
    this.render();
    this.strip.focus();
  }

  async accept(items) {
    this.accepting = true;
    this.render();
    const result = await acceptAll(this.context, items);
    this.accepting = false;
    for (const { device } of result.responses) this.merge(device);
    const text = acceptedText(result);
    if (text) this.context.notify(text, result.missed ? 'amber' : 'violet');
    // The answers can be older than an event that came meanwhile, and what
    // replaced a missed suggestion is only in the list.
    if (result.missed || result.responses.length) this.load();
    this.render();
    if (this.reviewing && document.activeElement === document.body) this.reviewList.focus();
  }

  // --- Drawing ---

  /** Draws once for a burst of events. */
  schedule() {
    if (this.frame || !this.loaded) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.render();
    });
  }

  render() {
    this.shown = this.devices.filter(filters[place.filter])
      .filter((device) => matches(device, place.search)).sort(byPresence);
    this.scope.update(this.devices);
    redraw(this.tiles, counts(this.devices));
    this.renderBanner();
    this.renderSuggestions();
    this.renderFilters();
    this.table.update(this.shown, this.marked);
    this.table.node.hidden = this.shown.length === 0;
    this.renderMessage(this.shown.length);
  }

  renderBanner() {
    const banner = newContacts(this.devices, {
      onReview: () => this.filterBy('new'),
      onKnown: (device) => this.apply(saveEdit(this.context, device.id, { known: true })),
    });
    this.banner.hidden = !banner;
    redraw(this.banner, [banner]);
  }

  renderSuggestions() {
    const items = reviewItems(this.devices);
    this.strip.update(this.ai, items.length > 0);
    if (!items.length) this.reviewing = false;
    this.reviewList.node.hidden = !this.reviewing;
    if (this.reviewing) this.reviewList.update(items, this.accepting);
    else this.reviewList.reset();
  }

  renderFilters() {
    redraw(this.filterRow, filterButtons.map(({ id, label }) => button(
      `${label} ${this.devices.filter(filters[id]).length}`, () => this.filterBy(id),
      { 'aria-pressed': String(id === place.filter) })));
  }

  renderMessage(shown) {
    if (shown) this.message.replaceChildren();
    else if (this.devices.length) this.message.replaceChildren(empty('No device matches', 'Clear the search or choose another filter.'));
    else this.message.replaceChildren(empty('No devices stored yet', 'They appear here as they are found. Scan now starts a sweep.'));
  }

  leave() {
    if (this.loaded) rememberList(this.shown, scrollY);
    this.stopEscape();
    this.list.stop();
    cancelAnimationFrame(this.frame);
  }
}

export default {
  title: 'Devices',
  mount(root, context) {
    const view = new DevicesView(root, context);
    view.mount();
    return () => view.leave();
  },
};
