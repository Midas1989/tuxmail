// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Reactive i18n for the UI. Language files live in /locales (repo root),
// imported through the `$locales` Vite alias. English is the reference and
// the fallback: selected -> en -> key. Extra or override languages can be
// delivered by the core at runtime (Api.listLocales/getLocale) and are merged
// on top of the built-in files.
//
// The built-in files are separate chunks: only the active language (and the
// reference language as fallback, in the background) is loaded at start-up
// (see preloadLocale, awaited in main.ts before mounting), the other one when
// the user switches to it.

import type en from '$locales/en.json';
import { flatten, mergeDeep, negotiateLocale, translate, type Dict, type LocaleMeta, type Params } from './core';
import { DEFAULT_REGION, Formatter } from '../format';
import type { RegionSettings } from '../types';

type Leaves<T, P extends string = ''> = {
  [K in keyof T & string]: T[K] extends string ? `${P}${K}` : Leaves<T[K], `${P}${K}.`>;
}[keyof T & string];

/** Every key of the reference file (locales/en.json), e.g. "mail.list.count". */
export type MessageKey = Leaves<Omit<typeof en, 'meta'>>;

export const REFERENCE_LOCALE = 'en';

type Raw = Record<string, unknown>;

const loaders: Record<string, () => Promise<Raw>> = {
  en: () => import('$locales/en.json').then((m) => m.default as Raw),
  de: () => import('$locales/de.json').then((m) => m.default as Raw),
};

/** Language list of the built-in files, known without loading them (checked against the files in i18n.test.ts). */
export const BUILTIN_METAS: Record<string, LocaleMeta> = {
  en: { code: 'en', name: 'English', nativeName: 'English', direction: 'ltr' },
  de: { code: 'de', name: 'German', nativeName: 'Deutsch', direction: 'ltr' },
};

const builtinRaw: Record<string, Raw> = {};
const inflight: Record<string, Promise<void>> = {};

function metaOf(raw: Raw): LocaleMeta {
  return raw.meta as LocaleMeta;
}

const state = $state<{
  locale: string;
  dicts: Record<string, Dict>;
  metas: Record<string, LocaleMeta>;
  region: RegionSettings;
}>({
  locale: REFERENCE_LOCALE,
  dicts: {},
  metas: { ...BUILTIN_METAS },
  region: { ...DEFAULT_REGION },
});

/** Register a built-in file; extra overrides delivered by the core are re-merged on top. */
function setBuiltin(code: string, raw: Raw) {
  builtinRaw[code] = raw;
  const extra = extras[code];
  const merged = extra ? mergeDeep(raw, extra) : raw;
  state.dicts[code] = flatten(merged);
  state.metas[code] = extraMetas[code] ?? metaOf(merged) ?? BUILTIN_METAS[code];
}

const extras: Record<string, Raw> = {};
const extraMetas: Record<string, LocaleMeta> = {};

function loadBuiltin(code: string): Promise<void> {
  const load = loaders[code];
  if (!load || builtinRaw[code]) return Promise.resolve();
  return (inflight[code] ??= load().then(
    (raw) => setBuiltin(code, raw),
    (e) => {
      delete inflight[code];
      throw e;
    },
  ));
}

let useToken = 0;

const reportedMissing = new Set<string>();
function onMissing(key: string, locale: string) {
  if (!import.meta.env.DEV || locale === REFERENCE_LOCALE) return;
  const id = `${locale}:${key}`;
  if (reportedMissing.has(id)) return;
  reportedMissing.add(id);
  console.warn(`[i18n] missing key "${key}" in locale "${locale}"`);
}

export const i18n = {
  get locale(): string {
    return state.locale;
  },
  set locale(code: string) {
    state.locale = state.dicts[code] ? code : state.dicts[REFERENCE_LOCALE] ? REFERENCE_LOCALE : code;
    if (typeof document !== 'undefined') {
      document.documentElement.lang = state.locale;
      document.documentElement.dir = state.metas[state.locale]?.direction ?? 'ltr';
    }
  },
  get region(): RegionSettings {
    return state.region;
  },
  set region(r: RegionSettings) {
    state.region = { ...DEFAULT_REGION, ...r };
  },
  /** Available languages (built-in + delivered by the core). */
  get locales(): LocaleMeta[] {
    return Object.values(state.metas).sort((a, b) => a.nativeName.localeCompare(b.nativeName));
  },
  /** Merge a language file (nested JSON) on top of the built-in one. */
  register(code: string, raw: Record<string, unknown>, meta?: LocaleMeta) {
    extras[code] = raw;
    if (meta) extraMetas[code] = meta;
    const merged = mergeDeep(builtinRaw[code] ?? {}, raw);
    state.dicts[code] = flatten(merged);
    state.metas[code] = meta ?? (merged.meta as LocaleMeta) ?? { code, name: code, nativeName: code, direction: 'ltr' };
  },
  /** Load a built-in language file (no-op for unknown codes and already loaded ones). */
  load: loadBuiltin,
  /**
   * Resolve a stored preference ("system" or a code), load its file and make it the
   * active language. A newer call wins over an older one still loading. The reference
   * language is loaded in the background as the fallback for missing keys.
   */
  async use(pref: string): Promise<void> {
    const token = ++useToken;
    const code = this.resolve(pref);
    try {
      await loadBuiltin(code);
    } catch {
      if (!state.dicts[code]) {
        if (token !== useToken) return;
        await loadBuiltin(REFERENCE_LOCALE).catch(() => {});
      }
    }
    if (token !== useToken) return;
    this.locale = code;
    if (code !== REFERENCE_LOCALE) void loadBuiltin(REFERENCE_LOCALE).catch(() => {});
  },
  /** Flattened dictionaries of all built-in languages (settings search across languages). */
  async allDicts(): Promise<Dict[]> {
    await Promise.all(Object.keys(loaders).map((c) => loadBuiltin(c).catch(() => {})));
    return Object.keys(loaders).map((c) => state.dicts[c]).filter(Boolean);
  },
  /** Does the reference language define this key? (dynamic keys such as diagnostic codes) */
  has(key: string): boolean {
    return key in (state.dicts[REFERENCE_LOCALE] ?? state.dicts[state.locale] ?? {});
  },
  /** Resolve "system" or a stored code against navigator.languages. */
  resolve(pref: string, requested: readonly string[] = typeof navigator !== 'undefined' ? (navigator.languages ?? [navigator.language]) : []): string {
    const codes = [...new Set([...Object.keys(state.dicts), ...Object.keys(loaders)])];
    if (pref && pref !== 'system' && codes.includes(pref)) return pref;
    return negotiateLocale(requested, codes, REFERENCE_LOCALE);
  },
};

/** Reactive translation (re-evaluated in templates when the locale changes). */
export function t(key: MessageKey, params?: Params): string {
  return translate(state.dicts[state.locale] ?? {}, state.dicts[REFERENCE_LOCALE], state.locale, key, params, onMissing);
}

// ---------------------------------------------------------------------------
// Formatting: one Formatter per (locale, region settings), see ../format.ts
// ---------------------------------------------------------------------------

let cache: { key: string; f: Formatter } | null = null;

export function fmt(): Formatter {
  const key = state.locale + '|' + JSON.stringify(state.region);
  if (!cache || cache.key !== key) cache = { key, f: new Formatter(state.locale, state.region) };
  return cache.f;
}

export const formatListDate = (iso: string) => fmt().listDate(iso);
export const formatTime = (iso: string) => fmt().time(iso);
export const formatFullDate = (iso: string) => fmt().full(iso);
export const formatDay = (iso: string) => fmt().day(iso);
export const formatSize = (bytes: number) => fmt().size(bytes);
export const formatNumber = (n: number) => fmt().number(n);
