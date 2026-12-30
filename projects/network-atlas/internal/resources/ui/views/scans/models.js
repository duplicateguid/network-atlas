// The models each agent CLI offers, as the server lists them.

import * as api from '../../api.js';

/**
 * Keeps { list, error, loading } for each CLI and calls onChange when one of
 * them changed. An answer after the view was left is ignored.
 */
export function createModels(signal, onChange) {
  const states = new Map();
  const get = (cli) => states.get(cli) ?? {};

  function put(cli, state) {
    states.set(cli, state);
    onChange(cli);
  }

  /** Resolves with whether the models were read. refresh asks the CLI itself. */
  async function load(cli, refresh = false) {
    const { list, loading } = get(cli);
    if (loading) return false;
    put(cli, { list, loading: true });
    try {
      const answer = await api.models({ cli, refresh }, signal);
      if (signal.aborted) return false;
      put(cli, { list: answer });
      return true;
    } catch (error) {
      if (signal.aborted) return false;
      put(cli, { list, error });
      return false;
    }
  }

  /** Reads the models of a CLI unless that was done or is under way. */
  function ensure(cli) {
    if (cli && !states.has(cli)) load(cli);
  }

  return { get, load, ensure };
}
