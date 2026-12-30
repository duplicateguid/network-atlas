import { readFileSync } from 'node:fs';

const fixtureFile = new URL('../../model/testdata/api-fixture.json', import.meta.url);

/** A fresh copy of the API fixture that internal/model checks. */
export const fixture = () => JSON.parse(readFileSync(fixtureFile, 'utf8'));
export const serverTime = '2026-12-29T13:32:00Z';
