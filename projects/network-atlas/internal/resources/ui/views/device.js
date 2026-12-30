// The device view: everything known about one device, and what can be done with it.

import * as api from '../api.js';
import { el, empty, failure, loading, panel, redraw } from '../components.js';
import { addTags, renameDevice, saveEdit } from '../device-actions.js';
import { displayName } from '../device-info.js';
import { CHANGE_RECORDED, DEVICE_CHANGED, DEVICE_REMOVED, RESYNC, SCAN_PROGRESS } from '../events.js';
import { singleFlight } from '../single-flight.js';
import { analyse, decide, forget, removeTag, setType } from './device/edits.js';
import { header, tiles } from './device/header.js';
import { createNote } from './device/note.js';
import * as sections from './device/sections.js';

const second = 1000;
const agesTick = 15 * second;
const reloadDelay = second;
const notFound = 404;
const identityHeading = 'device-identity';
const factAttribute = 'data-fact';
const actionAttribute = 'data-action';

const section = (title, content) => el('section', { class: 'stack tight' }, el('h2', null, title), content);
/** A section that can be given the focus, and is then named by its heading. */
const focusableSection = (id, title, content) =>
  el('section', { class: 'stack tight', tabindex: '-1', 'aria-labelledby': id }, el('h2', { id }, title), content);
const sidePanel = (title, content) => panel({ tag: 'section', class: 'stack tight' }, el('h2', null, title), content);
const area = () => el('div', { class: 'stack tight' });

class DeviceView {
  constructor(root, context) {
    this.root = root;
    this.context = context;
    this.id = context.params.id;
    this.detail = null; // the last model.DeviceResponse
    this.edits = 0; // counts the answers to edits
    this.deciding = false;
    this.removingTag = false;
    this.gone = false;
    this.source = null; // of the evidence on screen
    this.allHistory = false;
    this.flight = singleFlight(() => this.fetchDetail(), reloadDelay);
    this.problem = el('div');
    // Takes the focus when a tag, and with it the focused button, goes.
    this.header = el('div', { class: 'stack tight', tabindex: '-1', role: 'group', 'aria-label': 'Device' });
    this.tiles = el('div', { class: 'tiles device-tiles' });
    this.identity = area();
    this.services = area();
    this.evidence = area();
    this.presence = area();
    this.history = area();
    this.note = createNote(this.id, (note) => this.apply(saveEdit(this.context, this.id, { note })));
  }

  mount() {
    this.root.append(loading('Reading the stored device'));
    this.listen();
    this.flight.request();
  }

  build() {
    this.identitySection = focusableSection(identityHeading, 'Identity, and where each fact comes from', this.identity);
    this.root.replaceChildren(el('div', { class: 'stack device-view' },
      this.problem, this.header, this.tiles,
      el('div', { class: 'columns' },
        el('div', { class: 'wide stack' },
          this.identitySection, section('Services', this.services), section('Raw evidence', this.evidence)),
        el('aside', { class: 'side stack' },
          sidePanel('Presence', this.presence), sidePanel('History', this.history), this.note.node))));
  }

  // --- Data ---

  listen() {
    const { on, every } = this.context;
    const reload = () => this.flight.request();
    const ifMine = (action) => ({ deviceId, device, change }) => {
      if ((deviceId ?? device?.id ?? change?.deviceId) === this.id) action();
    };
    // The events have neither presence, evidence nor history, so fetch those too.
    on(DEVICE_CHANGED, ifMine(reload));
    on(CHANGE_RECORDED, ifMine(reload));
    on(DEVICE_REMOVED, ifMine(() => this.showGone('This device was removed or merged')));
    on(SCAN_PROGRESS, ({ scan }) => scan.status !== 'running' && reload());
    on(RESYNC, reload);
    every(agesTick, () => this.render());
  }

  async fetchDetail() {
    const { edits } = this;
    try {
      const detail = await api.device(this.id, this.context.signal);
      if (this.gone) return;
      if (edits === this.edits) this.show(detail); // else an edit was answered meanwhile, with newer facts
    } catch (error) {
      if (this.gone || error.name === 'AbortError') return;
      if (error.status === notFound) this.showGone('Device not found');
      else this.showProblem(error);
    }
  }

  show(detail) {
    if (this.context.signal.aborted) return;
    if (!this.detail) this.build();
    this.detail = detail;
    this.context.setNetwork(detail.network);
    this.context.setTitle(displayName(detail.device));
    this.problem.replaceChildren();
    this.note.update(detail.device.note);
    this.render();
  }

  showProblem(error) {
    const box = failure('Device unavailable', error, () => this.flight.request());
    if (this.detail) this.problem.replaceChildren(box);
    else this.root.replaceChildren(el('div', { class: 'stack' }, el('h1', null, 'Device'), box));
  }

  showGone(title) {
    if (this.gone) return;
    this.flight.stop();
    this.detail = null;
    this.gone = true;
    // A merge removes a device too, so what was typed is kept on screen.
    this.root.replaceChildren(el('div', { class: 'stack' }, el('h1', null, 'Device'),
      empty(title, 'It may have been forgotten, or merged into another device. If it is on the network, it is stored again when it is next seen.'),
      this.note.kept(),
      el('div', null, el('a', { class: 'btn on', href: '#/devices' }, 'All devices'))));
  }

  // --- Edits ---

  /** Takes over the answer to an edit. Resolves with whether there was one. */
  async apply(edit) {
    const response = await edit;
    if (!response || this.gone) return false;
    this.edits += 1;
    this.flight.changed();
    this.show(response);
    return true;
  }

  async addTag() {
    let known = [];
    try {
      known = (await api.devices(this.context.signal)).devices;
    } catch {
      // Without the list no tags are offered; one can still be typed.
    }
    if (this.context.signal.aborted || this.gone) return;
    await this.apply(addTags(this.context, this.detail.device, known));
  }

  async decide(factId, action) {
    if (this.deciding) return;
    this.deciding = true;
    // The buttons go with the suggestion. Without this, focus would land on
    // those of the next one, which a second key press would then decide.
    this.identitySection.focus({ preventScroll: true });
    const decided = await this.apply(decide(this.context, this.id, factId, action));
    this.deciding = false;
    if (!decided) this.flight.request(); // it may have been replaced by another
  }

  async forget() {
    const forgotten = await forget(this.context, this.detail.device);
    if (!forgotten) return;
    this.note.discard(); // only the user's own forget throws the note away
    if (!this.context.signal.aborted) location.hash = '#/devices';
  }

  // One at a time: each sends the whole list, so two would undo each other.
  async removeTag(tag) {
    if (this.removingTag) return;
    this.removingTag = true;
    // Otherwise the focus would land on the button that removes the next tag.
    this.header.focus({ preventScroll: true });
    await this.apply(removeTag(this.context, this.detail.device, tag));
    this.removingTag = false;
    // A click that was ignored focused a button, and the redraw moved that on.
    if (this.header.contains(document.activeElement)) this.header.focus({ preventScroll: true });
  }

  // --- Drawing ---

  render() {
    if (!this.detail) return;
    const { device, evidence, history } = this.detail;
    redraw(this.header, header(device, {
      onRename: () => this.apply(renameDevice(this.context, this.detail.device)),
      onTag: () => this.addTag(),
      onRemoveTag: (tag) => this.removeTag(tag),
      onType: () => this.apply(setType(this.context, this.detail.device)),
      onKnown: () => this.apply(saveEdit(this.context, this.id, { known: true })),
      onForget: () => this.forget(),
      onAnalyse: () => analyse(this.context, this.id), // the events show how it goes
    }));
    redraw(this.tiles, tiles(device));
    this.renderIdentity(device);
    redraw(this.services, sections.services(device));
    redraw(this.evidence, sections.evidence(evidence, this.source, (source) => {
      this.source = source;
      this.render();
    }));
    redraw(this.presence, sections.presence(device));
    redraw(this.history, sections.history(history, this.allHistory, () => {
      this.allHistory = true;
      this.render();
    }));
  }

  // redraw restores the focus by position, which here could be the button of
  // another suggestion. Put it back on the same one, or else on the section.
  renderIdentity(device) {
    const active = document.activeElement;
    const action = this.identity.contains(active) && active.getAttribute(actionAttribute);
    const factId = action && active.closest(`[${factAttribute}]`).getAttribute(factAttribute);
    redraw(this.identity, sections.identity(device, (id, choice) => this.decide(id, choice)));
    if (!action) return;
    const row = [...this.identity.querySelectorAll(`[${factAttribute}]`)].find((node) => node.getAttribute(factAttribute) === factId);
    const same = row && [...row.querySelectorAll('button')].find((node) => node.getAttribute(actionAttribute) === action);
    (same ?? this.identitySection).focus({ preventScroll: true });
  }

  leave() {
    this.flight.stop();
    this.note.leave();
  }
}

export default {
  title: 'Device',
  mount(root, context) {
    const view = new DeviceView(root, context);
    view.mount();
    return () => view.leave();
  },
};
