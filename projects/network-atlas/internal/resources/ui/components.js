// Building blocks for the views. Names, banners and titles come from devices on
// the network and are not to be trusted, so everything here goes in as text or
// attributes. Never build markup from strings.

const svgSpace = 'http://www.w3.org/2000/svg';

function fill(node, attributes, children) {
  for (const [name, value] of Object.entries(attributes ?? {})) {
    if (value === undefined || value === null || value === false) continue;
    if (name.startsWith('on')) node.addEventListener(name.slice(2), value);
    else if (name === 'style') throw new Error('Use a class: the content security policy blocks style attributes');
    else node.setAttribute(name, value === true ? '' : String(value));
  }
  node.append(...children.flat(Infinity).filter((child) => child !== null && child !== undefined && child !== false));
  return node;
}

/**
 * el('p', { class: 'dim', onclick: handler }, 'text', node). Strings become text.
 * Attributes that are undefined, null or false are left out, and so are such children.
 */
export const el = (tag, attributes, ...children) => fill(document.createElement(tag), attributes, children);
/** The same for SVG elements. */
export const svg = (tag, attributes, ...children) => fill(document.createElementNS(svgSpace, tag), attributes, children);

const classes = (...names) => names.filter(Boolean).join(' ');

/** A notched panel. tone: undefined (aqua), "amber", "violet" or "red". */
export const panel = ({ tone, class: extra, tag = 'div', ...attributes } = {}, ...children) =>
  el(tag, { class: classes('panel', tone, extra), ...attributes }, ...children);

/** [ TEXT ]. tone: "aqua", "amber", "violet", "blue", "red" or "dim". */
export const chip = (text, tone = 'dim') => el('span', { class: `chip tone-${tone}` }, text);
/** A chip that links somewhere. */
export const chipLink = (text, tone, href) => el('a', { class: `chip tone-${tone}`, href }, text);
/** A chip without glow that may wrap, for tags and services. */
export const tag = (text) => el('span', { class: 'chip plain' }, text);

/** kind: undefined, "primary" or "danger". */
export const button = (label, onclick, { kind, ...attributes } = {}) =>
  el('button', { type: 'button', class: classes('btn', kind), onclick, ...attributes }, label);

/** A row of buttons of which one is on. options: [{ id, label }]. */
export const choice = (label, options, selected, onChoose) =>
  el('div', { class: 'row', role: 'group', 'aria-label': label },
    options.map((option) => button(option.label, () => onChoose(option.id), { 'aria-pressed': String(option.id === selected) })));

/** A glowing number over a segmented bar. */
export const readout = (value, label, { tone = 'aqua', panelTone } = {}) =>
  panel({ tone: panelTone, class: `tone-${tone}` },
    el('div', { class: 'readout' }, String(value)), el('div', { class: 'segments' }), el('div', { class: 'label' }, label));

/** Term and value pairs: [['Vendor', 'Google'], ...]. Pairs without a value are left out. */
export const facts = (pairs, extra) =>
  el('dl', { class: classes('facts', extra) },
    pairs.filter(([, value]) => value).map(([term, value]) => [el('dt', null, term), el('dd', null, value)]));

/** A scrolling table. columns: [{ label, class }]. body is the tbody element. */
export const table = (columns, body, attributes) =>
  el('div', { class: 'table-scroll' },
    el('table', { ...attributes, class: classes('table', attributes?.class) },
      el('thead', null, el('tr', null, columns.map((column) => el('th', { scope: 'col', class: column.class }, column.label)))),
      body));

/** The bars of a model.Presence. */
export const presenceBar = (presence) =>
  el('div', { class: 'presence', role: 'img', 'aria-label': `Seen in ${presence.percent}% of the time` },
    [...presence.blocks].map((block) => el('i', { class: block === '1' ? 'seen' : undefined })));

/**
 * Replaces the children of a node, but only when the new ones differ, so that a
 * live update leaves focus, selected text and animations alone. Handlers of
 * equal children stay the old ones: let them look up what they need.
 */
export function redraw(parent, children) {
  const wanted = [...children].filter(Boolean);
  const current = [...parent.childNodes];
  if (wanted.length === current.length && wanted.every((child, index) => child.isEqualNode(current[index]))) return;
  const active = parent.contains(document.activeElement) ? document.activeElement : null;
  const position = active ? [...parent.querySelectorAll(active.localName)].indexOf(active) : -1;
  parent.replaceChildren(...wanted);
  if (active) parent.querySelectorAll(active.localName)[position]?.focus({ preventScroll: true });
}

/** Work of unknown length. */
export const running = (label, tone) =>
  el('div', { class: classes('running', tone), role: 'progressbar', 'aria-label': label });

export const loading = (text) => el('p', { class: 'dim', role: 'status' }, text);
export const empty = (title, text) =>
  panel({}, el('div', { class: 'stack tight' }, el('strong', null, title), el('span', { class: 'dim' }, text)));
export const failure = (title, error, onRetry) =>
  panel({ tone: 'red', role: 'alert' }, el('div', { class: 'row' },
    chip(title, 'red'), el('span', { class: 'grow wrap' }, error.message), onRetry && button('Try again', onRetry)));
