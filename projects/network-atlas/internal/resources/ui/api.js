// The HTTP API. Every function returns the parsed JSON or throws an ApiError.
// The shapes are those of internal/model; testdata/api-fixture.json there holds
// an example of each.

export class ApiError extends Error {
  constructor(message, status) {
    super(message);
    this.name = 'ApiError';
    this.status = status; // 0 when no answer came
  }
}

const base = '/api';
const settingsPath = '/settings';
const devicePath = (id) => `/devices/${encodeURIComponent(id)}`;

async function errorFrom(response) {
  let message = `The server answered ${response.status}`;
  try {
    const body = await response.json();
    if (typeof body.error === 'string' && body.error) message = body.error;
  } catch {
    // Not JSON: the status is all there is to say.
  }
  return new ApiError(message, response.status);
}

async function request(method, path, body, signal, headers) {
  const options = { method, signal, cache: 'no-store', headers: { Accept: 'application/json', ...headers } };
  if (body !== undefined) {
    options.headers['Content-Type'] = 'application/json';
    options.body = JSON.stringify(body);
  }
  let response;
  try {
    response = await fetch(base + path, options);
  } catch (error) {
    if (error.name === 'AbortError') throw error;
    throw new ApiError('Network Atlas is not answering', 0);
  }
  if (!response.ok) throw await errorFrom(response);
  if (response.status === 204) return null;
  return response.json();
}

const get = (path, signal, headers) => request('GET', path, undefined, signal, headers);

function query(values) {
  const parameters = new URLSearchParams();
  for (const [name, value] of Object.entries(values)) {
    if (value) parameters.set(name, String(value));
  }
  const text = parameters.toString();
  return text ? `?${text}` : '';
}

export const devices = (signal) => get('/devices', signal);
export const device = (id, signal) => get(devicePath(id), signal);
export const changes = (range, signal) => get(`/changes${query({ range })}`, signal);
export const scans = (signal) => get('/scans', signal);
export const collectors = (signal) => get('/collectors', signal);
export const settings = (signal) => get(settingsPath, signal);
/** refresh has the server ask the CLI again, which it only does for a client that names itself. */
export const models = ({ cli, refresh } = {}, signal) =>
  get(`/ai/models${query({ cli, refresh })}`, signal, refresh ? { 'X-Network-Atlas': '1' } : undefined);

export const editDevice = (id, edit) => request('PATCH', devicePath(id), edit);
export const forgetDevice = (id) => request('DELETE', devicePath(id));
/** action is "accept" or "dismiss". */
export const decideSuggestion = (id, factId, action) =>
  request('POST', `${devicePath(id)}/suggestions/${encodeURIComponent(factId)}`, { action });
export const scanNow = (tier = 'sweep') => request('POST', '/scans', { tier });
export const approveSubnet = (cidr) => request('POST', '/subnets', { cidr });
export const saveSettings = (patch) => request('PATCH', settingsPath, patch);
/** action is "run" or "test". deviceId has a run ask about that one device, also when it was answered before. */
export const enrich = (action, deviceId) => request('POST', '/enrich', { action, deviceId });
export const clearSuggestions = () => request('DELETE', '/suggestions');
