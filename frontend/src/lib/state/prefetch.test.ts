// SPDX-License-Identifier: AGPL-3.0-or-later
// Menu preloading: every screen's code, then the data calendar and contacts open
// with; a screen opened meanwhile joins the running fetch instead of asking again.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { clearWarm, warmFetch, warmValue } from './warm';
import { CONTACTS_ALL, CONTACTS_META, prefetchMenus } from './prefetch';

for (const s of ['Calendar', 'Contacts', 'Search', 'Files', 'Projects', 'Settings']) {
  vi.doMock(`../screens/${s}Screen.svelte`, () => ({ default: s }));
}

function fakeApi() {
  return {
    listCalendars: vi.fn(async () => [{ id: 1 }]),
    listEvents: vi.fn(async () => [{ id: 'e1' }]),
    listAddressBooks: vi.fn(async () => [{ id: 1 }]),
    listContactGroups: vi.fn(async () => []),
    listContacts: vi.fn(async () => [{ id: 7 }]),
  };
}

afterEach(() => clearWarm());

describe('warmFetch', () => {
  it('shares a running fetch and keeps the result', async () => {
    let calls = 0;
    const load = () => new Promise<number>((r) => setTimeout(() => r(++calls), 5));
    const [a, b] = await Promise.all([warmFetch('k', load), warmFetch('k', load)]);
    expect([a, b, calls]).toEqual([1, 1, 1]);
    expect(warmValue('k')).toBe(1);
    expect(await warmFetch('k', load)).toBe(2); // finished: the next call asks again
  });
});

describe('prefetchMenus', () => {
  it('loads every screen, then calendar, contacts and more', async () => {
    const api = fakeApi();
    const onScreen = vi.fn();
    const more = vi.fn(async () => {});
    await prefetchMenus({ api: api as never, onScreen, more });
    expect(onScreen.mock.calls.map((c) => c[0]).sort()).toEqual(['calendar', 'contacts', 'files', 'projects', 'search', 'settings']);
    expect(api.listEvents).toHaveBeenCalledOnce();
    expect(warmValue('calendars')).toEqual([{ id: 1 }]);
    expect(warmValue(CONTACTS_ALL)).toEqual([{ id: 7 }]);
    expect(warmValue(CONTACTS_META)).toEqual([[{ id: 1 }], []]);
    expect(more).toHaveBeenCalledOnce();
  });

  it('loads only code in data-saver mode', async () => {
    const api = fakeApi();
    vi.stubGlobal('navigator', { ...navigator, connection: { saveData: true } });
    try {
      await prefetchMenus({ api: api as never, onScreen: () => {} });
    } finally {
      vi.unstubAllGlobals();
    }
    expect(api.listCalendars).not.toHaveBeenCalled();
    expect(api.listContacts).not.toHaveBeenCalled();
  });
});
