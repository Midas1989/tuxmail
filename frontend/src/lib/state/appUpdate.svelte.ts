// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Update notice of the device apps.
//
//  - Desktop (Wails): the Go core (internal/app/appupdate.go) asks GitHub at start
//    and daily, downloads the package of this platform, verifies its SHA-256 against
//    checksums.txt and starts the installer. This store only shows the notice and
//    calls the bindings.
//  - Android (Capacitor, F-Droid/sideload flavour): the notice is built here from the
//    GitHub API (connect-src allows api.github.com in the native CSP, csp.ts); the
//    button opens the APK download in the system browser. No installer, no permission.
//  - Web/PWA: nothing; it updates with the server (updateWatch.svelte.ts).

import type { Api } from '../api/api';
import type { AppUpdateInfo, AppUpdateResult } from '../types';
import { isWails, openExternal } from '../platform';

export const REPO = 'Midas1989/tuxmail';
export const GITHUB_API = 'https://api.github.com';
const DOWNLOAD_PREFIX = `https://github.com/${REPO}/releases/download/`;
export const SNOOZE_KEY = 'tuxmail.appUpdate.snooze';
export const FIRST_CHECK_MS = 15 * 1000;
export const DAILY_MS = 24 * 60 * 60 * 1000;

export interface Ver {
  major: number;
  minor: number;
  patch: number;
  pre: string;
}

const VERSION_RE = /^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$/;

export function parseVersion(s: string): Ver | null {
  const m = VERSION_RE.exec(s.trim());
  return m ? { major: +m[1], minor: +m[2], patch: +m[3], pre: m[4] ?? '' } : null;
}

/** Same rule as internal/update Newer: a development build (pre-release, "dev") is never offered an update. */
export function isNewer(current: string, latest: string): boolean {
  const c = parseVersion(current);
  const l = parseVersion(latest);
  if (!c || c.pre || !l || l.pre) return false;
  const d = [l.major - c.major, l.minor - c.minor, l.patch - c.patch].find((x) => x !== 0);
  return d !== undefined && d > 0;
}

/** Android: the installed version ("1.2.1", "1.2.1-debug", "1.2.1 (10201)") as a comparable release version. */
export function androidVersion(raw: string): string {
  return raw.replace(/\s*\(.*\)\s*$/, '').replace(/-debug$/, '');
}

export interface NativeUpdateDeps {
  /** Installed version (App.getInfo). */
  version(): Promise<string>;
  /** Only the F-Droid/sideload flavour gets the notice (the Play build is updated by Play). */
  selfUpdates(): Promise<boolean>;
  /** Opens a URL in the system browser. */
  open(url: string): void;
}

export interface AppUpdateDeps {
  api?: () => Api | undefined;
  desktop?: boolean;
  storage?: Pick<Storage, 'getItem' | 'setItem'>;
  fetchImpl?: typeof fetch;
  open?: (url: string) => void;
  quit?: () => void;
  copy?: (text: string) => Promise<void>;
  firstCheckMs?: number;
  intervalMs?: number;
}

interface NativeFound {
  latest: string;
  apkUrl: string;
  releaseUrl: string;
}

function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export class AppUpdate {
  /** Desktop: answer of the core. */
  info = $state<AppUpdateInfo | null>(null);
  /** Android: what the GitHub check found. */
  found = $state<NativeFound | null>(null);
  checking = $state(false);
  busy = $state(false);
  result = $state<AppUpdateResult | null>(null);
  error = $state('');
  /** Version the user pressed "Später" for. */
  snoozed = $state('');
  /** Android: the app version is known, a check ran or is planned. */
  native = $state(false);

  private readonly deps: AppUpdateDeps;
  private nativeDeps: NativeUpdateDeps | null = null;
  private installed = '';
  private bound: Api | undefined;

  constructor(deps: AppUpdateDeps = {}) {
    this.deps = deps;
    try {
      this.snoozed = this.storage()?.getItem(SNOOZE_KEY) ?? '';
    } catch {
      /* private mode */
    }
  }

  private storage(): Pick<Storage, 'getItem' | 'setItem'> | undefined {
    return this.deps.storage ?? (typeof localStorage !== 'undefined' ? localStorage : undefined);
  }
  private get desktop(): boolean {
    return this.deps.desktop ?? isWails();
  }
  private api(): Api | undefined {
    return this.deps.api?.() ?? this.bound;
  }
  /** The transport of the desktop app (the local core, also when the app talks to a server). */
  use(api: Api): void {
    this.bound = api;
  }

  /** The version offered, whichever platform. Empty when there is none. */
  get version(): string {
    if (this.native) return this.found?.latest ?? '';
    return this.info?.supported && this.info.available ? this.info.latest : '';
  }
  /** The platform this notice belongs to. */
  get kind(): 'desktop' | 'native' | 'none' {
    return this.native ? 'native' : this.desktop ? 'desktop' : 'none';
  }
  /** "Aktualisieren" notice: a newer version, not snoozed. */
  get offered(): boolean {
    return !!this.version && this.version !== this.snoozed && !this.result;
  }
  /** Version number installed, for the settings page. */
  get current(): string {
    return this.native ? this.installed : (this.info?.current ?? '');
  }

  /** Start the periodic check of the desktop app (at start and daily). Returns the stop function. */
  start(api?: Api): () => void {
    if (api) this.use(api);
    if (!this.desktop) return () => {};
    const run = () => void this.check(false);
    const first = setTimeout(run, this.deps.firstCheckMs ?? FIRST_CHECK_MS);
    const timer = setInterval(run, this.deps.intervalMs ?? DAILY_MS);
    return () => {
      clearTimeout(first);
      clearInterval(timer);
    };
  }

  /** Android: called once by the native bridge; checks soon and then daily. */
  startNative(deps: NativeUpdateDeps): () => void {
    this.nativeDeps = deps;
    this.native = true;
    const run = () => void this.check(false);
    const first = setTimeout(run, this.deps.firstCheckMs ?? FIRST_CHECK_MS);
    const timer = setInterval(run, this.deps.intervalMs ?? DAILY_MS);
    return () => {
      clearTimeout(first);
      clearInterval(timer);
    };
  }

  /**
   * Look for a newer version. refresh: the user asked ("Jetzt suchen"). Without it the
   * desktop core asks nothing while the automatic check is off.
   */
  async check(refresh: boolean): Promise<void> {
    if (this.checking) return;
    this.checking = true;
    this.error = '';
    try {
      if (this.native) await this.checkNative();
      else {
        const api = this.api();
        if (this.desktop && api) this.info = await api.appUpdateStatus(refresh);
      }
    } catch (err) {
      this.error = messageOf(err);
    } finally {
      this.checking = false;
    }
  }

  private async checkNative(): Promise<void> {
    const d = this.nativeDeps;
    if (!d) return;
    const [raw, foss] = await Promise.all([d.version(), d.selfUpdates()]);
    this.installed = androidVersion(raw);
    if (!foss) return;
    const doFetch = this.deps.fetchImpl ?? fetch;
    const res = await doFetch(`${GITHUB_API}/repos/${REPO}/releases/latest`, { headers: { Accept: 'application/vnd.github+json' }, credentials: 'omit', cache: 'no-store' });
    if (!res.ok) throw new Error(`GitHub: ${res.status}`);
    const rel = (await res.json()) as { tag_name?: unknown; draft?: unknown; prerelease?: unknown; assets?: { name?: unknown; browser_download_url?: unknown }[] };
    const tag = typeof rel.tag_name === 'string' ? rel.tag_name : '';
    const v = parseVersion(tag);
    if (rel.draft || rel.prerelease || !v || v.pre || !tag.startsWith('v')) return;
    const latest = `${v.major}.${v.minor}.${v.patch}`;
    if (!isNewer(this.installed, latest)) {
      this.found = null;
      return;
    }
    const names = [`TuxMail-${latest}-foss.apk`, `TuxMail-${latest}-foss-debug.apk`];
    const prefix = `${DOWNLOAD_PREFIX}v${latest}/`;
    const assets = Array.isArray(rel.assets) ? rel.assets : [];
    for (const name of names) {
      const a = assets.find((x) => x.name === name);
      // Only the fixed repository's download path is ever opened, whatever the answer says.
      if (a && typeof a.browser_download_url === 'string' && a.browser_download_url === prefix + name) {
        this.found = { latest, apkUrl: a.browser_download_url, releaseUrl: `https://github.com/${REPO}/releases/tag/v${latest}` };
        return;
      }
    }
    this.found = null;
  }

  /** "Aktualisieren" / "Herunterladen". */
  async install(): Promise<void> {
    if (this.busy) return;
    this.error = '';
    if (this.native) {
      if (this.found) (this.deps.open ?? this.nativeDeps?.open ?? openExternal)(this.found.apkUrl);
      return;
    }
    const api = this.api();
    if (!api) return;
    this.busy = true;
    try {
      const r = await api.appUpdateInstall();
      this.result = r;
      if (r.action === 'browser') (this.deps.open ?? openExternal)(r.releaseUrl);
    } catch (err) {
      this.error = messageOf(err);
    } finally {
      this.busy = false;
    }
  }

  /** "Später": the notice stays away until a newer version than this one exists. */
  later(): void {
    this.snoozed = this.version;
    try {
      this.storage()?.setItem(SNOOZE_KEY, this.snoozed);
    } catch {
      /* private mode */
    }
  }

  /** Closes the result/error message of the last action. */
  dismiss(): void {
    this.result = null;
    this.error = '';
  }

  /** After "restart": starts the replaced AppImage, then quits this instance. */
  async restart(): Promise<void> {
    const api = this.api();
    if (!api) return;
    try {
      await api.appUpdateRestart();
      (this.deps.quit ?? defaultQuit)();
    } catch (err) {
      this.error = messageOf(err);
    }
  }

  async copyCommand(): Promise<boolean> {
    const text = this.result?.command;
    if (!text) return false;
    try {
      await (this.deps.copy ?? ((s: string) => navigator.clipboard.writeText(s)))(text);
      return true;
    } catch {
      return false;
    }
  }

  async setAuto(on: boolean): Promise<void> {
    const api = this.api();
    if (!api) return;
    await api.setAppUpdateAuto(on);
    if (this.info) this.info = { ...this.info, autoCheck: on };
  }
}

function defaultQuit(): void {
  (globalThis as unknown as { runtime?: { Quit?: () => void } }).runtime?.Quit?.();
}

export const appUpdate = new AppUpdate();
