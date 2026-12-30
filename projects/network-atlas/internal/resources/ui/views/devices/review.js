// The review of AI suggestions: a row for each device that has some, ticked for
// those to accept. Ticks and focus survive live updates; a suggestion that
// changed has a new key and starts again from its default.

import { button, chip, el, panel } from '../../components.js';
import { replacesSentence } from '../../suggestions.js';

const violet = 'violet';
const explanation = 'Low-confidence guesses, and any that would replace what you typed, start unticked.';
const confidenceMarks = { high: ['High', 'aqua'], medium: ['Medium', 'blue'], low: ['Low', 'amber'] };

/** What the device is called now, next to what is proposed. */
function nowText({ name, currentName, unnamed }) {
  if (!name || name === currentName) return 'name unchanged';
  return unnamed ? 'now unnamed' : `now ${currentName}`;
}

function replacesText(item) {
  return item.replaces.length > 0 && el('div', { class: 'tone-amber' }, replacesSentence(item));
}

function buildRow(item, onTick) {
  const id = `review-${item.deviceId}`;
  const detailId = `${id}-detail`;
  const input = el('input', { id, type: 'checkbox', 'aria-describedby': detailId, onchange: () => onTick(item.key, input.checked) });
  const [label, tone] = confidenceMarks[item.confidence];
  const node = el('div', { class: 'review-row' }, input,
    el('label', { for: id, class: 'wrap' }, el('strong', null, item.name || item.currentName),
      el('span', { class: 'now' }, nowText(item), item.address && ', ', el('span', { class: 'mono' }, item.address))),
    el('div', { id: detailId, class: 'review-detail wrap' },
      item.details.length > 0 && el('div', null, item.details.join(' · ')),
      item.tags.length > 0 && el('div', { class: 'mono' }, item.tags.map((tag) => `+ ${tag}`).join(' ')),
      item.rationale && el('div', { class: 'dim' }, item.rationale),
      replacesText(item)),
    chip(label, tone));
  return { node, input };
}

const signatureOf = (item) => JSON.stringify([item.key, item.name, item.currentName, item.unnamed, item.address,
  item.details, item.tags, item.rationale, item.confidence, item.replaces]);

/**
 * Returns { node, update(items, busy), reset(), focus() }. items are those of
 * reviewItem, with unnamed and address added; onAccept gets the ticked ones.
 */
export function createReview({ onAccept, onCancel }) {
  let items = [];
  let busy = false;
  let rows = new Map(); // by device id
  const ticks = new Map(); // by item key: what the user chose

  const isTicked = (item) => ticks.get(item.key) ?? item.ticked;
  const list = el('div');
  const accept = button('Accept ticked', () => onAccept(items.filter(isTicked)), { kind: violet });

  const enable = () => { accept.disabled = busy || !items.some(isTicked); };
  const onTick = (key, checked) => {
    ticks.set(key, checked);
    enable();
  };

  function rowFor(item) {
    const signature = signatureOf(item);
    const known = rows.get(item.deviceId);
    const row = known?.signature === signature ? known : { signature, ...buildRow(item, onTick) };
    row.input.checked = isTicked(item);
    return row;
  }

  function draw() {
    const focused = [...rows].find(([, { node }]) => node.contains(document.activeElement))?.[0];
    const next = new Map(items.map((item) => [item.deviceId, rowFor(item)]));
    const wanted = [...next.values()].map(({ node }) => node);
    const same = wanted.length === list.childNodes.length && wanted.every((node, index) => node === list.childNodes[index]);
    rows = next;
    if (same) return;
    list.replaceChildren(...wanted);
    if (focused) next.get(focused)?.input.focus({ preventScroll: true });
  }

  function update(nextItems, nextBusy) {
    items = nextItems;
    busy = nextBusy;
    const keys = new Set(items.map(({ key }) => key));
    for (const key of ticks.keys()) {
      if (!keys.has(key)) ticks.delete(key);
    }
    draw();
    enable();
  }

  const node = panel({ tone: violet, class: 'review', role: 'group', 'aria-label': 'Accept AI suggestions', hidden: true },
    el('h2', null, 'Accept AI suggestions'),
    el('p', null, explanation),
    list,
    el('div', { class: 'row review-actions' }, accept, button('Cancel', onCancel)));

  return {
    node,
    update,
    reset: () => ticks.clear(),
    focus: () => rows.values().next().value?.input.focus(),
  };
}
