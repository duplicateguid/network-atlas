// What the user changed in a form of settings but has not saved. No DOM here.

const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

/**
 * read(section) turns a section of model.Settings into the values of the fields,
 * and compose(values) does the reverse. A field the user changed keeps its value
 * when other settings arrive; the others follow what is stored.
 */
export function createDraft({ read, compose }) {
  let stored = {}; // the values of the stored section
  let edits = {};
  let outdated = false;

  const values = () => ({ ...stored, ...edits });

  /** The keys of the section that differ from the stored one, as a PATCH takes them. */
  function patch() {
    const before = compose(stored);
    return Object.fromEntries(Object.entries(compose(values())).filter(([name, value]) => !same(value, before[name])));
  }
  const dirty = () => Object.keys(patch()).length > 0;

  function set(name, value) {
    if (value === stored[name]) delete edits[name];
    else edits[name] = value;
  }

  /** own tells that the section is the answer to a save from here. */
  function update(section, own = false) {
    const before = stored;
    stored = read(section);
    if (own) outdated = false;
    for (const [name, value] of Object.entries(edits)) {
      if (value === stored[name]) delete edits[name];
      else if (!own && before[name] !== undefined && before[name] !== stored[name]) outdated = true;
    }
    if (!dirty()) outdated = false;
  }

  function discard() {
    edits = {};
    outdated = false;
  }

  return {
    values, patch, dirty, set, update, discard,
    stored: () => stored,
    /** Whether a setting changed elsewhere while it was being edited here. */
    outdated: () => outdated && dirty(),
  };
}
