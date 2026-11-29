// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Data the menu screens (calendar, contacts) show first: fetched in the
// background after the start, so opening a screen shows the last known state
// at once while it asks for the current one. A running fetch for the same key
// is shared, so a screen opened during the prefetch does not ask twice.

const values = new Map<string, unknown>();
const running = new Map<string, Promise<unknown>>();

/** The last value fetched for the key, if any. */
export function warmValue<T>(key: string): T | undefined {
  return values.get(key) as T | undefined;
}

/** Fetches the key (or joins the fetch already running) and keeps the result. */
export function warmFetch<T>(key: string, load: () => Promise<T>): Promise<T> {
  const busy = running.get(key);
  if (busy) return busy as Promise<T>;
  const p = load()
    .then((v) => {
      values.set(key, v);
      return v;
    })
    .finally(() => running.delete(key));
  running.set(key, p);
  return p;
}

/** Forgets everything (tests; sign-out reloads the page anyway). */
export function clearWarm(): void {
  values.clear();
  running.clear();
}
