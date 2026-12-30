/**
 * Runs one load at a time, so that a burst of events does not cause a burst of
 * fetches and an older answer cannot arrive after a newer one.
 *
 *   request()  load now, or once more after the load that is running
 *   changed()  what is on screen changed: if a load is running its answer may
 *              be older, so load once more after it
 *   stop()     no further load
 */
export function singleFlight(load, delay) {
  let running = false;
  let again = false;
  let stopped = false;
  let timer = 0;

  async function start() {
    timer = 0;
    running = true;
    try {
      await load();
    } finally {
      running = false;
      if (again && !stopped) timer = setTimeout(start, delay);
      again = false;
    }
  }

  return {
    request() {
      if (running) again = true;
      else if (!timer && !stopped) start();
    },
    changed() {
      if (running) again = true;
    },
    stop() {
      stopped = true;
      clearTimeout(timer);
    },
  };
}
