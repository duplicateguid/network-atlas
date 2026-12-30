// The views, by the path after "#/". A ":name" segment becomes ctx.params.name.
// tab names the masthead tab to light. A view is loaded when it is first shown.
//
// A view module's default export is { title, mount(root, ctx) }. mount fills the
// empty root and may return a function to run when the view is left. See
// createContext in shell.js for ctx.

export const routes = [
  { path: 'devices', tab: 'devices', load: () => import('./views/devices.js') },
  { path: 'devices/:id', tab: 'devices', load: () => import('./views/device.js') },
  { path: 'changes', tab: 'changes', load: () => import('./views/changes.js') },
  { path: 'scans', tab: 'scans', load: () => import('./views/scans.js') },
];

export const tabs = [
  { id: 'devices', label: 'Devices', href: '#/devices' },
  { id: 'changes', label: 'Changes', href: '#/changes' },
  { id: 'scans', label: 'Scans', href: '#/scans' },
];

export const deviceHref = (id) => `#/devices/${encodeURIComponent(id)}`;

function matchPath(pattern, segments) {
  const names = pattern.split('/');
  if (names.length !== segments.length) return null;
  const params = {};
  for (const [index, name] of names.entries()) {
    if (name.startsWith(':')) params[name.slice(1)] = segments[index];
    else if (name !== segments[index]) return null;
  }
  return params;
}

function decode(segment) {
  try {
    return decodeURIComponent(segment);
  } catch {
    return segment;
  }
}

/** Finds the route for a location hash. Anything unknown shows the devices. */
export function matchRoute(hash) {
  const [path, search = ''] = hash.replace(/^#\/?/, '').split('?', 2);
  const segments = path.split('/').filter(Boolean).map(decode);
  const query = new URLSearchParams(search);
  for (const route of routes) {
    const params = matchPath(route.path, segments);
    if (params) return { route, params, query };
  }
  return { route: routes[0], params: {}, query };
}
