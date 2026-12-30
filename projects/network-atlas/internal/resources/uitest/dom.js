// Just enough of the DOM to run a view under node --test.

const focusable = new Set(['a', 'button', 'input', 'textarea', 'select']);
let focused = null;

const attributeSelector = /^\[([\w-]+)\]$/;
function matches(node, selector) {
  const attribute = attributeSelector.exec(selector);
  return attribute ? node.attributes.has(attribute[1]) : node.localName === selector;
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

class Element {
  constructor(localName) {
    this.localName = localName;
    this.attributes = new Map();
    this.listeners = new Map();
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

  addEventListener(type, listener) {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
  }

  dispatch(type) {
    for (const listener of this.listeners.get(type) ?? []) listener({ preventDefault() {} });
  }

  click() {
    if (!this.attributes.has('disabled') && !this.disabled) this.dispatch('click');
  }

  showModal() {}

  close() {
    this.dispatch('close');
  }
}

/** Installs a fresh document and returns it. */
export function installDom() {
  const body = new Element('body');
  focused = null;
  globalThis.document = {
    body,
    createElement: (tag) => new Element(tag),
    createElementNS: (space, tag) => new Element(tag),
    get activeElement() {
      return focused && body.contains(focused) ? focused : body;
    },
  };
  globalThis.location = { hash: '' };
  return globalThis.document;
}
