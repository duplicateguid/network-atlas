// The devices view: contact scope, counts, table and side panel.

import * as api from '../api.js';
import { button, el, empty, failure, loading, panel, redraw } from '../components.js';
import { byPresence, displayName, filters, isNew, matches } from '../device-info.js';
import { askText } from '../dialog.js';
import { AI_STATUS, CHANGE_RECORDED, DEVICE_CHANGED, DEVICE_REMOVED, RESYNC, SCAN_PROGRESS } from '../events.js';
import { createScope } from './devices/scope.js';
import { sidePanel } from './devices/side-panel.js';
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
const detailDelay = second;
// Matches the breakpoint in devices.css where the panel leaves the table's side.
const beside = matchMedia('(min-width: 1101px)');

// Kept while another view is shown, so that coming back finds things as they were.
const remembered = { filter: 'all', search: '', selected: null };

class DevicesView {
  constructor(root, context) {
    this.context = context;
    this.root = root;
    this.devices = [];
    this.ai = null;
    this.loaded = false;
    this.detail = undefined;
    this.detailFor = null;
    this.detailTimer = 0;
    this.frame = 0;
    if (Object.hasOwn(filters, context.query.get('filter') ?? '')) remembered.filter = context.query.get('filter');

    const select = (id) => this.select(id);
    this.scope = createScope(select);
    this.table = createTable(select);
    this.strip = createEnrichmentStrip();
    this.tiles = el('div', { class: 'tiles' });
    this.banner = el('div');
    this.problem = el('div');
    this.filterRow = el('div', { class: 'row', role: 'group', 'aria-label': 'Filter devices' });
    this.message = el('div');
    this.side = panel({ tag: 'aside', class: 'side device-side', 'aria-label': 'Selected device', hidden: true });
    this.sideContent = el('div', { class: 'side-content' });
    this.side.append(this.sideContent);
    this.side.addEventListener('keydown', ({ key }) => {
      if (key === 'Escape' && !beside.matches) this.close();
    });
    if (!beside.matches) remembered.selected = null; // it would cover the page
  }

  mount() {
    this.root.append(loading('Reading the stored devices'));
    this.listen();
    this.load();
  }

  build() {
    const search = el('input', {
      class: 'field', type: 'search', value: remembered.search, placeholder: 'name, IP, MAC, vendor, service',
      autocomplete: 'off', spellcheck: 'false', oninput: () => {
        remembered.search = search.value.trim();
        this.render();
      },
    });
    this.root.replaceChildren(el('div', { class: 'columns' },
      el('section', { class: 'wide stack' },
        el('h1', null, 'Devices'),
        this.problem,
        el('div', { class: 'overview' }, this.scope.node,
          el('div', { class: 'stack' }, this.tiles, this.banner, this.strip.node)),
        el('div', { class: 'row' }, el('label', { class: 'searchbox' }, 'Search', search), this.filterRow),
        this.table.node, this.message),
      this.side));
  }

  // --- Data ---

  async load() {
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
    if (!this.loaded) {
      this.loaded = true;
      this.build();
    }
    this.problem.replaceChildren();
    this.chooseDefault();
    this.render();
    this.loadDetail();
  }

  showProblem(error) {
    const box = failure('Devices unavailable', error, () => this.load());
    if (this.loaded) this.problem.replaceChildren(box);
    else this.root.replaceChildren(el('div', { class: 'stack' }, el('h1', null, 'Devices'), box));
  }

  listen() {
    const { on, every } = this.context;
    on(DEVICE_CHANGED, ({ device }) => this.merge(device));
    on(DEVICE_REMOVED, ({ deviceId }) => this.remove(deviceId));
    on(CHANGE_RECORDED, ({ deviceId, change }) => this.refreshDetail(deviceId ?? change?.deviceId));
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
    this.devices[index] = { ...device, new: isNew(device), presence: this.devices[index].presence };
    this.schedule();
    this.refreshDetail(device.id);
  }

  remove(id) {
    this.devices = this.devices.filter((device) => device.id !== id);
    if (remembered.selected === id) remembered.selected = null;
    this.schedule();
  }

  // --- Selection ---

  selected() {
    return this.devices.find((device) => device.id === remembered.selected);
  }

  chooseDefault() {
    if (this.selected()) return;
    const sorted = [...this.devices].sort(byPresence);
    remembered.selected = beside.matches ? (sorted.find(filters.new) ?? sorted[0])?.id ?? null : null;
  }

  select(id) {
    remembered.selected = id;
    this.render();
    this.loadDetail();
    if (!beside.matches) this.side.querySelector('.side-close')?.focus();
  }

  close() {
    const id = remembered.selected;
    remembered.selected = null;
    this.render();
    this.table.focus(id);
  }

  /** History and 30-day presence come with the single device, not with the list. */
  async loadDetail() {
    const id = remembered.selected;
    if (!id) return;
    let detail;
    try {
      detail = await api.device(id, this.context.signal);
    } catch (error) {
      if (error.name === 'AbortError') return;
      detail = { error };
    }
    if (remembered.selected !== id) return;
    this.detail = detail;
    this.detailFor = id;
    this.schedule();
  }

  refreshDetail(id) {
    if (id !== remembered.selected) return;
    clearTimeout(this.detailTimer);
    this.detailTimer = setTimeout(() => this.loadDetail(), detailDelay);
  }

  // --- Edits ---

  async edit(device, change) {
    const response = await this.context.attempt(() => api.editDevice(device.id, change));
    if (!response) return;
    this.context.setNetwork(response.network);
    this.merge(response.device);
  }

  async rename(device) {
    const name = await askText({
      title: 'Rename', label: 'Name', value: displayName(device),
      hint: 'Your name wins over anything discovered. Leave it empty to show the discovered name again.',
    });
    if (name !== null) this.edit(device, { name });
  }

  async addTag(device) {
    const used = [...new Set(this.devices.flatMap((known) => known.tags ?? []))];
    const answer = await askText({ title: 'Add tag', label: 'Tag', submit: 'Add', options: used, hint: 'Separate several with commas.' });
    const added = (answer ?? '').split(',').map((text) => text.trim()).filter(Boolean);
    if (added.length) this.edit(device, { tags: [...new Set([...(device.tags ?? []), ...added])] });
  }

  review(fresh) {
    if (fresh.length === 1) this.select(fresh[0].id);
    else this.filterBy('new');
  }

  filterBy(filter) {
    remembered.filter = filter;
    this.render();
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
    const visible = this.devices.filter(filters[remembered.filter])
      .filter((device) => matches(device, remembered.search)).sort(byPresence);
    this.scope.update(this.devices, remembered.selected);
    redraw(this.tiles, counts(this.devices));
    this.renderBanner();
    this.strip.update(this.ai);
    this.renderFilters();
    this.table.update(visible, remembered.selected);
    this.table.node.hidden = visible.length === 0;
    this.renderMessage(visible.length);
    this.renderSide();
  }

  renderBanner() {
    const banner = newContacts(this.devices, {
      onReview: (fresh) => this.review(fresh),
      onKnown: (device) => this.edit(device, { known: true }),
    });
    this.banner.hidden = !banner;
    redraw(this.banner, [banner]);
  }

  renderFilters() {
    redraw(this.filterRow, filterButtons.map(({ id, label }) => button(
      `${label} ${this.devices.filter(filters[id]).length}`, () => this.filterBy(id),
      { 'aria-pressed': String(id === remembered.filter) })));
  }

  renderMessage(shown) {
    if (shown) this.message.replaceChildren();
    else if (this.devices.length) this.message.replaceChildren(empty('No device matches', 'Clear the search or choose another filter.'));
    else this.message.replaceChildren(empty('No devices stored yet', 'They appear here as they are found. Scan now starts a sweep.'));
  }

  renderSide() {
    const device = this.selected();
    this.side.hidden = !device;
    if (!device) return;
    const detail = this.detailFor === device.id ? this.detail : undefined;
    redraw(this.sideContent, sidePanel(device, detail, {
      onRename: () => this.rename(this.selected()),
      onTag: () => this.addTag(this.selected()),
      onClose: () => this.close(),
    }));
  }

  leave() {
    clearTimeout(this.detailTimer);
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
