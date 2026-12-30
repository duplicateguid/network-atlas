// The Esc key.

const fields = new Set(['input', 'textarea', 'select']);

const isForSomeoneElse = (event) =>
  event.key !== 'Escape' || event.repeat || event.isComposing || event.defaultPrevented
  || Boolean(document.querySelector('dialog[open]'));

/**
 * Calls action on Esc. Returns the function that stops it. In a field Esc only
 * leaves the field, and an open dialog keeps the key for itself.
 */
export function onEscape(action) {
  const listen = (event) => {
    if (isForSomeoneElse(event)) return;
    if (!fields.has(event.target?.localName)) {
      action(event);
      return;
    }
    event.preventDefault(); // or a search field would be emptied
    event.target.blur();
    document.querySelector('main')?.focus({ preventScroll: true });
  };
  document.addEventListener('keydown', listen);
  return () => document.removeEventListener('keydown', listen);
}
