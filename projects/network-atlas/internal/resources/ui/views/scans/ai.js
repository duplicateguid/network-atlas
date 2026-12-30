// AI enrichment: its settings, what is sent, and the standing of requests.

import { chip, el, facts, panel, redraw, running } from '../../components.js';
import { number, plural } from '../../format.js';
import { redrawKeyed } from '../changes/focus.js';
import { action, checkbox, createForm, field, setBusy } from './form.js';
import { createModels } from './models.js';
import { cliIds, cliLabel, lastCheckText, modelsText, moment, previewText } from './text.js';

const wholeNumber = /^\d{1,9}$/;
const staleText = 'Shown with the saved settings. Save to update it.';

export const readAI = ({ enabled, cli, model, dailyLimit, send }) => ({
  enabled, cli, model, limit: String(dailyLimit), names: send.names, services: send.services,
});
export const composeAI = ({ enabled, cli, model, limit, names, services }) => ({
  enabled, cli, model, dailyLimit: wholeNumber.test(limit) ? Number(limit) : null, send: { names, services },
});
export function checkAI({ model, limit }) {
  if (!wholeNumber.test(limit)) return 'The daily limit must be a whole number, 0 or more';
  return model ? '' : 'Choose a model';
}

const option = (id, label) => el('option', { value: id }, label);

/** The models of a CLI as options. One that is stored but not listed is kept. */
export function modelOptions(models, chosen) {
  const options = models.map(({ id, name }) => ({ id, label: name || id }));
  if (chosen && !models.some(({ id }) => id === chosen)) options.push({ id: chosen, label: `${chosen} (not in the list)` });
  if (!chosen) options.unshift({ id: '', label: 'Choose a model' });
  return options;
}

/** Why the CLI cannot be tested or its models refreshed, or ''. */
export function testHint(stored, draft) {
  if (!stored.enabled) return 'While AI is off, nothing starts the CLI. Turn it on and save to test it or refresh its models.';
  if (stored.cli !== draft.cli || stored.model !== draft.model) return 'A test uses the saved settings. Save first to test this choice.';
  return 'A test sends one short prompt without any device. It does not count towards the daily limit.';
}

function whereFound(info, cli) {
  if (info?.cli !== cli) return `${cliLabel(cli)} · looked for once saved`;
  return info.found ? `${info.path} · found` : `${cliLabel(cli)} was not found on this machine`;
}

const figure = (value, label, tone) => el('div', null,
  el('div', { class: `readout tone-${tone}` }, number(value)), el('div', { class: 'dim' }, label));

function figures(ai) {
  const last = ai.lastRunAt ? `${moment(ai.lastRunAt)} · ${plural(ai.lastRunDevices, 'device')}` : 'none yet';
  return [
    el('div', { class: 'ai-readouts' },
      figure(ai.enriched, 'devices enriched', 'aqua'), figure(ai.suggestionsWaiting, 'suggestions waiting for you', 'amber')),
    ai.suggestionsWaiting > 0 && el('a', { class: 'textlink', href: '#/devices', 'data-key': 'review' }, 'Review devices'),
    facts([
      ['Now', ai.analysing && `Analysing ${plural(ai.analysing.deviceIds.length, 'device')}, sent ${moment(ai.analysing.sentAt)}`],
      ['Calls today', `${number(ai.callsToday)} of ${number(ai.dailyLimit)}`],
      ['Devices waiting', number(ai.waiting)], ['Last request', last], ['Last error', ai.lastError || 'none'],
    ], 'ai-figures'),
  ];
}

/**
 * actions: { onSave(patch), onTest(), onRun(), onClear() }. onSave is that of
 * createForm, and onTest resolves when the test is over.
 *
 * Returns { node, updateSettings(settings, savedSection), updateStatus(ai) }.
 */
export function createAI(signal, actions) {
  let status = null; // the last model.AIStatus
  let testing = false;

  const inputs = {
    enabled: el('input', { type: 'checkbox' }),
    cli: el('select', { class: 'field' }),
    model: el('select', { class: 'field' }),
    limit: el('input', { class: 'field limit', type: 'number', min: 0, step: 1, inputmode: 'numeric' }),
    names: el('input', { type: 'checkbox' }),
    services: el('input', { type: 'checkbox' }),
  };
  const found = el('div', { class: 'mono dim wrap' });
  const modelNote = el('div', { class: 'dim', role: 'status' });
  const models = createModels(signal, (cli) => cli === form.draft.values().cli && showModels());

  const form = createForm({
    section: 'ai', label: 'AI enrichment', read: readAI, compose: composeAI, check: checkAI, controls: inputs,
    onSave: actions.onSave,
    onEdit: (name, draft) => {
      // The models of one CLI mean nothing to the other.
      if (name === 'cli') draft.set('model', inputs.cli.value === draft.stored().cli ? draft.stored().model : '');
      showModels();
    },
    body: [
      checkbox('Suggest details for new and changed devices', inputs.enabled),
      field('Agent CLI', inputs.cli), found,
      field('Model', inputs.model), modelNote,
      field('Daily call limit', inputs.limit),
      el('div', { class: 'label' }, 'What is sent'),
      checkbox('Vendor, hostnames, advertised and proposed names', inputs.names),
      checkbox('Services and probe results', inputs.services),
      el('div', { class: 'dim' }, 'Never sent: full MAC addresses, raw captures, your username on this machine, your notes and tags.'),
      el('div', { class: 'dim' }, 'Only that username is redacted, so device names may contain people’s names. Whether a device uses a private MAC address is sent whatever is ticked.'),
    ],
  });

  const test = action('Test the CLI', () => runTest());
  const refresh = action('Refresh models', () => models.load(form.draft.values().cli, true));
  const enrich = action('Enrich now', () => actions.onRun());
  const clear = action('Clear suggestions', () => actions.onClear(), { kind: 'danger' });
  const hint = el('p', { class: 'dim small flush' });
  const checked = el('dd', { class: 'wrap' });
  const progress = el('div', { hidden: true }, running('Testing the CLI'));

  const state = el('span');
  const previewTitle = el('div', { class: 'label' });
  const preview = el('pre', { class: 'raw preview', tabindex: '0', 'aria-label': 'The next request' });
  const previewStale = el('div', { class: 'dim small', role: 'status' });
  const previewPlace = el('div', { class: 'stack tight' }, previewTitle, previewStale, preview);
  const standing = el('div', { class: 'stack tight', tabindex: '-1' });

  function showModels() {
    const values = form.draft.values();
    models.ensure(values.cli);
    const { list, error, loading } = models.get(values.cli);
    const offered = list?.models ?? [];
    if (!values.model && offered.length) form.draft.set('model', offered[0].id);
    const chosen = form.draft.values().model;
    redraw(inputs.model, modelOptions(offered, chosen).map(({ id, label }) => option(id, label)));
    redrawKeyed(modelNote, [
      el('span', null, modelsText({ list, error, loading })),
      error && el('span', null, ' ', el('button', { type: 'button', class: 'textlink', 'data-key': 'models', onclick: () => models.load(values.cli) }, 'Try again')),
    ], inputs.model);
    form.show();
    showActions();
  }

  /** The buttons say what they can do with the settings that are saved. */
  function showActions() {
    const stored = form.draft.stored();
    const values = form.draft.values();
    test.disabled = !stored.enabled;
    refresh.disabled = !stored.enabled;
    setBusy(test, testing || stored.cli !== values.cli || stored.model !== values.model);
    setBusy(refresh, Boolean(models.get(values.cli).loading));
    enrich.disabled = !stored.enabled;
    setBusy(enrich, !status || Boolean(status.analysing) || status.callsToday >= status.dailyLimit);
    setBusy(clear, !status?.suggestionsWaiting);
    progress.hidden = !testing;
    const text = testHint(stored, values);
    if (hint.textContent !== text) hint.textContent = text;
    const stale = stored.names !== values.names || stored.services !== values.services ? staleText : '';
    if (previewStale.textContent !== stale) previewStale.textContent = stale;
    const place = whereFound(status?.cli, values.cli);
    if (found.textContent !== place) found.textContent = place;
  }

  async function runTest() {
    testing = true;
    showActions();
    await actions.onTest();
    testing = false;
    showActions();
  }

  function updateSettings(settings, savedSection) {
    const { cli, enabled } = settings.ai;
    const before = form.draft.stored();
    redraw(inputs.cli, [...new Set([...cliIds, cli])].map((id) => option(id, cliLabel(id))));
    form.update(settings, savedSection);
    redraw(state, [chip(enabled ? 'On' : 'Off', enabled ? 'aqua' : 'dim')]);
    // Once AI is on, the server may read a list it could not read before.
    if (enabled && before.enabled === false) models.load(cli);
    showModels();
  }

  function updateStatus(ai) {
    status = ai;
    const text = lastCheckText(ai.cli);
    if (checked.textContent !== text) checked.textContent = text;
    const devices = ai.preview?.devices ?? [];
    previewTitle.textContent = devices.length ? `Next request · ${plural(devices.length, 'device')}` : 'Next request';
    const shown = previewText(ai.preview) || 'No device is waiting to be sent.';
    // Replacing equal text would lose what the user scrolled to or selected.
    if (preview.textContent !== shown) preview.textContent = shown;
    redrawKeyed(standing, figures(ai), standing);
    showActions();
  }

  const node = el('section', { class: 'stack tight', 'aria-label': 'AI enrichment' },
    el('div', { class: 'tier-head' }, el('h2', null, 'AI enrichment'), state),
    panel({ class: 'ai-panel' },
      el('div', { class: 'stack' }, form.node,
        el('div', { class: 'stack tight' },
          el('div', { class: 'row' }, test, refresh, enrich, clear), hint, progress,
          el('dl', { class: 'facts' }, el('dt', null, 'Last test'), checked))),
      el('div', { class: 'stack' }, previewPlace, standing)),
    el('p', { class: 'dim flush' },
      'Network Atlas keeps no key: the CLI uses its own sign-in, or a key or token from the environment. Waiting devices go in one request after a scan. A request holds at most 20 devices and the rest wait. An answered device is sent again only when what is known about it changes; one without a usable answer is tried again. Answers are suggestions for you to accept or dismiss.'));

  return { node, updateSettings, updateStatus };
}
