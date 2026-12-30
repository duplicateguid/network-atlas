// The frame around the views: masthead, routing, live link and notices.

import * as api from './api.js';
import { button, el, failure, loading, panel, redraw } from './components.js';
import * as events from './events.js';
import { ago, clock, now, pad2, setServerTime } from './format.js';
import { matchRoute, tabs } from './routes.js';

const appName = 'Network Atlas';
const noticeTime = 8_000;
const clockTick = 15_000;
const running = 'running';

const byId = (id) => document.getElementById(id);
const main = byId('main');

let network = null; // the last model.NetworkStatus
let current = null; // the view on screen: { tab, stop }

// --- Notices -----------------------------------------------------------------

/** Says something at the corner of the page for a while. tone as for panel. */
function notify(message, tone) {
  const note = panel({ tone, class: 'row' }, el('span', { class: 'grow wrap' }, message),
    button('Close', () => note.remove()));
  byId('notices').append(note);
  setTimeout(() => note.remove(), noticeTime);
}

/**
 * Runs an action of the user and says so when it fails, unless it was aborted
 * because the view was left. Resolves with its result, or undefined.
 */
async function attempt(action) {
  try {
    return await action();
  } catch (error) {
    if (error.name !== 'AbortError') notify(error.message, 'red');
    return undefined;
  }
}

// --- Masthead ----------------------------------------------------------------

function linkText() {
  if (!events.isLive()) return network ? 'Not live · reconnecting' : 'Connecting';
  const scan = network?.current;
  if (scan) {
    const { done, total } = scan.progress ?? {};
    return total ? `${scan.tier} running · ${done} of ${total}` : `${scan.tier} running`;
  }
  const parts = ['Live'];
  if (network?.lastSweepAt) parts.push(`swept ${ago(network.lastSweepAt)}`);
  if (Date.parse(network?.nextSweepAt) > now()) parts.push(`next ${clock(network.nextSweepAt)}`);
  return parts.join(' · ');
}

function renderTabs() {
  const count = network?.recentChanges;
  redraw(byId('tabs'), tabs.map((tab) => el('a', {
    class: 'tab', href: tab.href, 'aria-current': tab.id === current?.tab ? 'page' : undefined,
  }, tab.id === 'changes' && count ? `${tab.label} ${pad2(count)}` : tab.label)));
}

function renderStatus() {
  const link = byId('link');
  link.classList.toggle('live', events.isLive());
  link.classList.toggle('lost', !events.isLive());
  byId('link-text').textContent = linkText();
  byId('scan-now').disabled = Boolean(network?.current);
  if (!network) return;
  const { hostname, interface: device } = network.host;
  byId('host').textContent = [hostname, ...network.subnets, device].filter(Boolean).join(' // ');
}

/** Every response that has a network field goes through here. */
function setNetwork(status) {
  network = status;
  setServerTime(status.generatedAt);
  renderStatus();
  renderTabs();
}

function followScan({ scan }) {
  if (!network || !scan) return;
  network.current = scan.status === running ? scan : undefined;
  if (scan.tier === 'sweep' && scan.status === 'ok') network.lastSweepAt = scan.finishedAt;
  renderStatus();
}

function countChange({ change }) {
  if (!network || change?.kind === 'edited') return;
  network.recentChanges += 1;
  renderTabs();
}

async function scanNow() {
  const run = await attempt(() => api.scanNow());
  if (run) followScan({ scan: run });
}

// --- Routing -----------------------------------------------------------------

/**
 * What a view gets. Everything registered through it ends when the view is left.
 *
 *   params, query   from the address: ctx.params.id, ctx.query.get('range')
 *   signal          aborted when the view is left; pass it to api calls
 *   on(type, fn)    listen to an event of events.js
 *   every(ms, fn)   setInterval
 *   setNetwork      give it the network field of each response
 *   notify(text, tone), attempt(action)   tell the user about something
 *   setTitle(text)  when the title depends on what was fetched
 */
function createContext(match) {
  const controller = new AbortController();
  const cleanups = [];
  const context = {
    params: match.params,
    query: match.query,
    signal: controller.signal,
    setNetwork,
    notify,
    attempt,
    setTitle: (title) => { document.title = `${title} · ${appName}`; },
    on: (type, handler) => cleanups.push(events.on(type, handler)),
    every: (ms, action) => {
      const timer = setInterval(action, ms);
      cleanups.push(() => clearInterval(timer));
    },
  };
  const stop = () => {
    controller.abort();
    for (const cleanup of cleanups) cleanup();
  };
  return { context, stop, cleanups };
}

async function show() {
  const match = matchRoute(location.hash);
  const first = current === null;
  current?.stop();
  const { context, stop, cleanups } = createContext(match);
  const shown = { tab: match.route.tab, stop };
  current = shown;
  renderTabs();
  const root = el('div', { class: 'view' }, loading('Loading'));
  main.replaceChildren(root);
  try {
    const { default: view } = await match.route.load();
    if (current !== shown) return; // the user went on while it loaded
    root.replaceChildren();
    context.setTitle(view.title);
    const leave = view.mount(root, context);
    if (typeof leave === 'function') cleanups.push(leave);
  } catch (error) {
    if (current !== shown) return;
    console.error(error);
    root.replaceChildren(failure('View failed', error, show));
  }
  if (!first) {
    scrollTo(0, 0);
    main.focus({ preventScroll: true });
  }
}

// --- Start -------------------------------------------------------------------

byId('scan-now').addEventListener('click', scanNow);
// The skip link points at an element, which the router would take for a view.
document.querySelector('.skip').addEventListener('click', (event) => {
  event.preventDefault();
  main.focus();
});
events.on(events.LINK, renderStatus);
events.on(events.SCAN_PROGRESS, followScan);
events.on(events.CHANGE_RECORDED, countChange);
setInterval(renderStatus, clockTick);
addEventListener('hashchange', show);
renderStatus();
events.connect();
show();
