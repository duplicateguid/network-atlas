// What is stored, and the export of it.

import { el, facts, panel } from '../../components.js';
import { bytes, number } from '../../format.js';

const snapshotPath = '/network-data/latest.json';

/** storage is a model.StorageStats. There is nothing to export without a device. */
export const data = (storage) => panel({ class: 'stack tight' },
  el('h2', null, 'Data'),
  facts([
    ['Database', bytes(storage.databaseBytes)],
    ['Devices, with your names and tags', number(storage.devices)],
    ['Sightings, kept 90 days', number(storage.sightings)],
    ['Changes, kept for good', number(storage.changes)],
    ['Raw captures, kept 7 days', bytes(storage.rawCaptureBytes)],
  ], 'figures mono-values'),
  storage.devices > 0 && el('div', null, el('a', {
    class: 'btn', href: snapshotPath, download: 'network-atlas-latest.json', 'data-key': 'export',
  }, 'Export snapshot JSON')),
  storage.devices > 0 && el('span', { class: 'dim small' }, 'The file holds the full MAC and IP addresses of your devices.'));
