// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Preloading for the menu: once the mail list is up and the browser is idle,
// the code of every other screen is loaded, then the data calendar, contacts
// and files open with. Switching to a menu item then shows content at once
// instead of waiting for a download and a server round trip.
import type { Api } from '../api/api';
import { dayKeyIn, rangeOf } from '../calendar/datemath';
import { eventsKey, initialCalendarDays } from '../calendar/initial';
import { fmt } from '../i18n/index.svelte';
import { phone } from '../phone.svelte';
import { warmFetch } from './warm';

export const CONTACTS_META = 'contacts:meta';
export const CONTACTS_ALL = 'contacts:all';

/** Screens other than mail, loaded on first use or by the prefetch. */
export const SCREEN_LOADERS = {
  calendar: () => import('../screens/CalendarScreen.svelte'),
  contacts: () => import('../screens/ContactsScreen.svelte'),
  search: () => import('../screens/SearchScreen.svelte'),
  files: () => import('../screens/FilesScreen.svelte'),
  projects: () => import('../screens/ProjectsScreen.svelte'),
  settings: () => import('../screens/SettingsScreen.svelte'),
} as const;
export type LazyRoute = keyof typeof SCREEN_LOADERS;

/** Runs fn a moment after the start, once the browser has nothing else to do: the mail list comes first. */
export function whenIdle(fn: () => void, delay = 1000, timeout = 3000): () => void {
  const w = globalThis as typeof globalThis & { requestIdleCallback?: (cb: () => void, o?: { timeout: number }) => number; cancelIdleCallback?: (id: number) => void };
  let idle: number | undefined;
  const timer = setTimeout(() => {
    if (w.requestIdleCallback) idle = w.requestIdleCallback(fn, { timeout });
    else fn();
  }, delay);
  return () => {
    clearTimeout(timer);
    if (idle !== undefined) w.cancelIdleCallback?.(idle);
  };
}

/** Data-saver mode on a metered connection: load code only, no data. */
function saveData(): boolean {
  return !!(globalThis.navigator as Navigator & { connection?: { saveData?: boolean } } | undefined)?.connection?.saveData;
}

export interface PrefetchDeps {
  api: Api;
  /** Called with each loaded screen module, so the app can show it without waiting. */
  onScreen: (route: LazyRoute, mod: { default: unknown }) => void;
  /** Extra data loads (e.g. the cloud accounts of the files screen). */
  more?: () => Promise<unknown>;
}

/** Loads all screens one after the other, then the data they open with. Errors are ignored: the screen loads again when opened. */
export async function prefetchMenus({ api, onScreen, more }: PrefetchDeps): Promise<void> {
  for (const [route, load] of Object.entries(SCREEN_LOADERS) as [LazyRoute, () => Promise<{ default: unknown }>][]) {
    try {
      onScreen(route, await load());
    } catch {
      /* offline or a new build: loads again on first use */
    }
  }
  if (saveData()) return;
  const tz = fmt().tz;
  const days = initialCalendarDays(dayKeyIn(new Date(), tz), fmt().weekStart(), phone.current);
  const r = rangeOf(days, tz);
  await Promise.allSettled([
    warmFetch('calendars', () => api.listCalendars()),
    warmFetch(eventsKey(days, tz), () => api.listEvents({ from: r.from.toISOString(), to: r.to.toISOString() })),
    warmFetch(CONTACTS_META, () => Promise.all([api.listAddressBooks(), api.listContactGroups()])),
    warmFetch(CONTACTS_ALL, () => api.listContacts({})),
    more?.(),
  ]);
}
