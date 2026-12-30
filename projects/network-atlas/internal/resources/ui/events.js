// Live updates from GET /api/events. EventSource reconnects by itself after a
// dropped connection, but gives up when the server answers with an error, so
// that case is retried here with a growing delay.

export const DEVICE_CHANGED = 'device-changed';
export const DEVICE_REMOVED = 'device-removed';
export const CHANGE_RECORDED = 'change-recorded';
export const SCAN_PROGRESS = 'scan-progress';
export const AI_STATUS = 'ai-status';
/** Events may have been missed: fetch again. Sent by this module, not the server. */
export const RESYNC = 'resync';
/** The connection changed. The event is { live: boolean }. Sent by this module. */
export const LINK = 'link';

const serverEvents = [DEVICE_CHANGED, DEVICE_REMOVED, CHANGE_RECORDED, SCAN_PROGRESS, AI_STATUS];
const firstRetry = 5_000;
const longestRetry = 60_000;

const handlers = new Map();
let source = null;
let retry = firstRetry;
// Events may have been missed since the last fetch. True from the start: what a
// view fetched before the stream first opened may already be out of date.
let missed = true;
let live = false;

export const isLive = () => live;

/** Calls handler for each event of a type. Returns a function that stops it. */
export function on(type, handler) {
  if (!handlers.has(type)) handlers.set(type, new Set());
  handlers.get(type).add(handler);
  return () => handlers.get(type).delete(handler);
}

function emit(type, event) {
  for (const handler of [...(handlers.get(type) ?? [])]) {
    try {
      handler(event);
    } catch (error) {
      console.error(`Handling a ${type} event failed`, error);
    }
  }
}

function setLive(value) {
  if (live === value) return;
  live = value;
  emit(LINK, { live });
}

function receive(type, message) {
  let event;
  try {
    event = JSON.parse(message.data);
  } catch {
    console.error(`Ignored a ${type} event that is not JSON`);
    return;
  }
  emit(type, event);
}

export function connect(url = '/api/events') {
  source?.close();
  source = new EventSource(url);
  source.onopen = () => {
    retry = firstRetry;
    setLive(true);
    if (missed) emit(RESYNC, {});
    missed = false;
  };
  source.onerror = () => {
    missed = true;
    setLive(false);
    if (source.readyState !== EventSource.CLOSED) return;
    setTimeout(() => connect(url), retry);
    retry = Math.min(retry * 2, longestRetry);
  };
  for (const type of serverEvents) {
    source.addEventListener(type, (message) => receive(type, message));
  }
}
