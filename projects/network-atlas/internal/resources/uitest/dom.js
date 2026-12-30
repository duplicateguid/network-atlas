// Just enough of the DOM to run a view under node --test.

const focusable = new Set(['a', 'button', 'input', 'textarea', 'select']);
let focused = null;

// A tag name, an attribute in brackets, or both: 'a', '[open]', 'dialog[open]'.
const simpleSelector = /^([\w-]*)(?:\[([\w-]+)\])?$/;
function matches(node, selector) {
  const [, localName, attribute] = simpleSelector.exec(selector) ?? [null, selector];
  return (!localName || node.localName === localName) && (!attribute || node.attributes.has(attribute));
}

const nonBubbling = new Set(['blur', 'close', 'focus']);
const windowHeight = 800;

/** Fills in what a real event has and the given one lacks. */
function completeEvent(event, type, target) {
  const defaults = {
    type, target, button: 0, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false,
    repeat: false, isComposing: false, defaultPrevented: false, propagationStopped: false,
  };
  for (const [name, value] of Object.entries(defaults)) event[name] ??= value;
  event.preventDefault ??= () => { event.defaultPrevented = true; };
  event.stopPropagation ??= () => { event.propagationStopped = true; };
  return event;
}

class Listeners {
  constructor() {
    this.listeners = new Map();
  }

  addEventListener(type, listener) {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
  }

  removeEventListener(type, listener) {
    this.listeners.set(type, (this.listeners.get(type) ?? []).filter((known) => known !== listener));
  }

  deliver(event) {
    event.currentTarget = this;
    for (const listener of this.listeners.get(event.type) ?? []) listener(event);
  }
}

class Text {
  constructor(text) {
    this.text = String(text);
    this.parentNode = null;
  }

  get textContent() {
    return this.text;
  }

  isEqualNode(other) {
    return other instanceof Text && other.text === this.text;
  }
}

class Element extends Listeners {
  constructor(localName) {
    super();
    this.localName = localName;
    this.attributes = new Map();
    // What getBoundingClientRect answers: a test moves an element off screen with it.
    this.rect = { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0 };
    this.childNodes = [];
    this.parentNode = null;
    this.value = '';
  }

  setAttribute(name, value) {
    this.attributes.set(name, String(value));
    if (name === 'value') this.value = String(value);
  }

  getAttribute(name) {
    return this.attributes.get(name) ?? null;
  }

  get hidden() {
    return this.attributes.has('hidden');
  }

  set hidden(on) {
    if (on) this.attributes.set('hidden', '');
    else this.attributes.delete('hidden');
  }

  get textContent() {
    return this.childNodes.map((child) => child.textContent).join('');
  }

  set textContent(text) {
    this.replaceChildren(...(text ? [text] : []));
  }

  append(...children) {
    for (const child of children) {
      const node = typeof child === 'object' ? child : new Text(child);
      node.parentNode = this;
      this.childNodes.push(node);
    }
  }

  replaceChildren(...children) {
    for (const child of this.childNodes) child.parentNode = null;
    this.childNodes = [];
    this.append(...children);
  }

  remove() {
    this.parentNode.childNodes = this.parentNode.childNodes.filter((child) => child !== this);
    this.parentNode = null;
  }

  contains(node) {
    for (let at = node; at; at = at.parentNode) {
      if (at === this) return true;
    }
    return false;
  }

  closest(selector) {
    for (let at = this; at; at = at.parentNode) {
      if (matches(at, selector)) return at;
    }
    return null;
  }

  get open() {
    return this.attributes.has('open');
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] ?? null;
  }

  querySelectorAll(selector) {
    return this.childNodes.filter((child) => child instanceof Element)
      .flatMap((child) => [...(matches(child, selector) ? [child] : []), ...child.querySelectorAll(selector)]);
  }

  isEqualNode(other) {
    return other instanceof Element && other.localName === this.localName
      && other.attributes.size === this.attributes.size
      && [...this.attributes].every(([name, value]) => other.attributes.get(name) === value)
      && other.childNodes.length === this.childNodes.length
      && this.childNodes.every((child, index) => child.isEqualNode(other.childNodes[index]));
  }

  focus() {
    if (focusable.has(this.localName) || this.attributes.has('tabindex')) focused = this;
  }

  /** Selects the text of a field. */
  select() {
    this.selected = true;
  }

  blur() {
    if (focused === this) focused = null;
  }

  scrollIntoView(options) {
    document.recorded.scrolledIntoView.push({ node: this, options });
  }

  getBoundingClientRect() {
    return this.rect;
  }

  /** Delivers an event here, then to each ancestor and, from the body, to the document. */
  dispatch(type, event = {}) {
    completeEvent(event, type, this);
    for (let at = this; at; at = at.parentNode) {
      at.deliver(event);
      if (event.propagationStopped || nonBubbling.has(type)) return event;
      if (at === document.body) document.deliver(event);
    }
    return event;
  }

  click() {
    if (!this.attributes.has('disabled') && !this.disabled) this.dispatch('click');
  }

  showModal() {
    this.setAttribute('open', '');
  }

  close() {
    this.attributes.delete('open');
    this.dispatch('close');
  }
}

class Document extends Listeners {
  constructor() {
    super();
    this.body = new Element('body');
    /** What the stand-ins for the window were asked to do. */
    this.recorded = { scrolls: [], scrolledIntoView: [], frames: [], mediaQueries: [], replaced: [] };
    /** The media queries that matchMedia answers yes to. */
    this.matchingMedia = new Set();
    /** What getSelection gives as text: set it to act as if text were selected. */
    this.selectedText = '';
  }

  get activeElement() {
    return focused && this.body.contains(focused) ? focused : this.body;
  }

  createElement(tag) {
    return new Element(tag);
  }

  createElementNS(space, tag) {
    return new Element(tag);
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] ?? null;
  }

  querySelectorAll(selector) {
    return [...(matches(this.body, selector) ? [this.body] : []), ...this.body.querySelectorAll(selector)];
  }
}

/** The parts of window that the views use. */
function installWindow(document) {
  const { recorded } = document;
  globalThis.location = {
    hash: '',
    replace(url) {
      recorded.replaced.push(url);
      this.hash = url;
    },
  };
  globalThis.scrollY = 0;
  globalThis.innerHeight = windowHeight;
  // Takes (x, y) or { top }, as the browser does.
  globalThis.scrollTo = (...args) => {
    recorded.scrolls.push(args);
    const top = typeof args[0] === 'object' ? args[0].top : args[1];
    globalThis.scrollY = top ?? globalThis.scrollY;
  };
  // Runs the callback on a later turn of the event loop.
  globalThis.requestAnimationFrame = (callback) => {
    const frame = setImmediate(callback, 0);
    recorded.frames.push(callback);
    return frame;
  };
  globalThis.cancelAnimationFrame = (frame) => clearImmediate(frame);
  globalThis.matchMedia = (media) => {
    recorded.mediaQueries.push(media);
    return { media, matches: document.matchingMedia.has(media), addEventListener() {}, removeEventListener() {} };
  };
  globalThis.getSelection = () => ({
    isCollapsed: !document.selectedText,
    toString: () => document.selectedText,
  });
}

/** Installs a fresh document and window stand-ins, and returns the document. */
export function installDom() {
  focused = null;
  globalThis.document = new Document();
  installWindow(globalThis.document);
  return globalThis.document;
}
