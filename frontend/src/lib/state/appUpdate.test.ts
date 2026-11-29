// SPDX-License-Identifier: AGPL-3.0-or-later
// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MockTransport } from '../api/mock';
import { AppUpdate, DAILY_MS, FIRST_CHECK_MS, SNOOZE_KEY, androidVersion, isNewer, parseVersion } from './appUpdate.svelte';

afterEach(() => vi.useRealTimers());

const memory = () => {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), m };
};

function desktop(latest = '1.3.0', patch: Partial<MockTransport['appUpdate']> = {}) {
  const api = new MockTransport({ latencyMs: 0 });
  api.appUpdate = { ...api.appUpdate, supported: true, current: '1.2.0', method: 'appimage', ...patch };
  api.appUpdateLatest = latest;
  const storage = memory();
  const open = vi.fn();
  const quit = vi.fn();
  const u = new AppUpdate({ desktop: true, api: () => api, storage, open, quit, firstCheckMs: 10, intervalMs: 100 });
  return { api, u, storage, open, quit };
}

describe('versions (same rules as internal/update)', () => {
  it('parses and compares; development builds are never offered an update', () => {
    expect(parseVersion('v1.2.3')).toEqual({ major: 1, minor: 2, patch: 3, pre: '' });
    expect(parseVersion('dev')).toBeNull();
    expect(isNewer('1.2.0', '1.2.1')).toBe(true);
    expect(isNewer('1.2.1', '1.2.1')).toBe(false);
    expect(isNewer('1.10.0', '1.9.9')).toBe(false);
    expect(isNewer('2.0.0', '1.9.9')).toBe(false);
    expect(isNewer('1.2.0-dev.abc1234', '1.3.0')).toBe(false);
    expect(isNewer('dev', '1.3.0')).toBe(false);
    expect(isNewer('1.2.0', '1.3.0-rc.1')).toBe(false);
    expect(androidVersion('1.2.1-debug')).toBe('1.2.1');
    expect(androidVersion('1.2.1 (10201)')).toBe('1.2.1');
  });
});

describe('desktop', () => {
  it('checks at start and then daily, and shows the notice for a newer version', async () => {
    vi.useFakeTimers();
    const { api, u } = desktop();
    const stop = u.start(api);
    expect(api.appUpdateCalls).toEqual([]);
    await vi.advanceTimersByTimeAsync(10);
    expect(api.appUpdateCalls).toEqual(['status:false']);
    expect(u.offered).toBe(true);
    expect(u.version).toBe('1.3.0');
    await vi.advanceTimersByTimeAsync(100);
    expect(api.appUpdateCalls).toEqual(['status:false', 'status:false']);
    stop();
    await vi.advanceTimersByTimeAsync(1000);
    expect(api.appUpdateCalls).toHaveLength(2);
    expect(FIRST_CHECK_MS).toBeLessThan(DAILY_MS);
  });

  it('does not start where the transport is not the desktop app', async () => {
    const u = new AppUpdate({ desktop: false, firstCheckMs: 1 });
    const stop = u.start();
    await u.check(true);
    expect(u.info).toBeNull();
    expect(u.offered).toBe(false);
    stop();
  });

  it('no notice when up to date, for development builds or while the check is off', async () => {
    const same = desktop('1.2.0');
    await same.u.check(false);
    expect(same.u.offered).toBe(false);
    const dev = desktop('1.3.0', { devBuild: true, current: 'dev' });
    await dev.u.check(true);
    expect(dev.u.offered).toBe(false);
    const off = desktop('1.3.0', { autoCheck: false });
    await off.u.check(false);
    expect(off.u.offered).toBe(false);
    await off.u.check(true); // "Jetzt suchen" works anyway
    expect(off.u.offered).toBe(true);
  });

  it('"Später" hides the version until a newer one appears', async () => {
    const { api, u, storage } = desktop();
    await u.check(false);
    u.later();
    expect(u.offered).toBe(false);
    expect(storage.m.get(SNOOZE_KEY)).toBe('1.3.0');
    // remembered over a restart
    const again = new AppUpdate({ desktop: true, api: () => api, storage });
    await again.check(false);
    expect(again.offered).toBe(false);
    api.appUpdateLatest = '1.3.1';
    await again.check(true);
    expect(again.offered).toBe(true);
    expect(again.version).toBe('1.3.1');
  });

  it('install: runs the core, keeps the result for the notice; browser results open the release page', async () => {
    const { api, u, open } = desktop();
    await u.check(false);
    api.appUpdateResult = { action: 'command', version: '1.3.0', command: "sudo apt install './a.deb'", path: '/x/a.deb', releaseUrl: 'u' };
    await u.install();
    expect(api.appUpdateCalls).toContain('install');
    expect(u.result?.command).toBe("sudo apt install './a.deb'");
    expect(u.offered).toBe(false);
    expect(open).not.toHaveBeenCalled();
    u.dismiss();
    expect(u.result).toBeNull();
    api.appUpdateResult = { action: 'browser', version: '1.3.0', releaseUrl: 'https://github.com/Midas1989/tuxmail/releases/tag/v1.3.0' };
    await u.install();
    expect(open).toHaveBeenCalledWith('https://github.com/Midas1989/tuxmail/releases/tag/v1.3.0');
  });

  it('install error is shown, not thrown', async () => {
    const { api, u } = desktop();
    api.appUpdateInstall = () => Promise.reject(new Error('checksum mismatch'));
    await u.check(false);
    await u.install();
    expect(u.error).toBe('checksum mismatch');
    expect(u.busy).toBe(false);
    expect(u.result).toBeNull();
  });

  it('restart calls the core and then quits', async () => {
    const { api, u, quit } = desktop();
    await u.restart();
    expect(api.appUpdateCalls).toEqual(['restart']);
    expect(quit).toHaveBeenCalled();
  });

  it('copies the command', async () => {
    const { u } = desktop();
    const copy = vi.fn(async () => {});
    const c = new AppUpdate({ desktop: true, copy });
    c.result = { action: 'command', version: '1', command: 'sudo dnf install x', releaseUrl: '' };
    expect(await c.copyCommand()).toBe(true);
    expect(copy).toHaveBeenCalledWith('sudo dnf install x');
    expect(await u.copyCommand()).toBe(false);
  });

  it('the switch is passed to the core', async () => {
    const { api, u } = desktop();
    await u.check(false);
    await u.setAuto(false);
    expect(api.appUpdateCalls).toContain('auto:false');
    expect(u.info?.autoCheck).toBe(false);
  });
});

describe('Android', () => {
  const release = (tag: string, urls?: Record<string, string>) => ({
    tag_name: tag,
    draft: false,
    prerelease: false,
    assets: Object.entries(urls ?? {}).map(([name, browser_download_url]) => ({ name, browser_download_url })),
  });
  const base = 'https://github.com/Midas1989/tuxmail/releases/download/v1.3.0/';

  function native(body: unknown, opts: { version?: string; foss?: boolean; status?: number } = {}) {
    const fetchImpl = vi.fn(async () => new Response(JSON.stringify(body), { status: opts.status ?? 200 })) as unknown as typeof fetch;
    const open = vi.fn();
    const u = new AppUpdate({ desktop: false, storage: memory(), fetchImpl, firstCheckMs: 5 });
    const stop = u.startNative({ version: async () => opts.version ?? '1.2.0', selfUpdates: async () => opts.foss ?? true, open });
    return { u, fetchImpl, open, stop };
  }

  it('asks the fixed repository and opens the APK download in the browser', async () => {
    const { u, fetchImpl, open, stop } = native(release('v1.3.0', { 'TuxMail-1.3.0-foss.apk': base + 'TuxMail-1.3.0-foss.apk', 'TuxMail-1.3.0-play.apk': 'x' }));
    await u.check(false);
    expect((fetchImpl as unknown as ReturnType<typeof vi.fn>).mock.calls[0][0]).toBe('https://api.github.com/repos/Midas1989/tuxmail/releases/latest');
    expect(u.kind).toBe('native');
    expect(u.offered).toBe(true);
    expect(u.version).toBe('1.3.0');
    await u.install();
    expect(open).toHaveBeenCalledWith(base + 'TuxMail-1.3.0-foss.apk');
    stop();
  });

  it('falls back to the debug APK when only that one was released', async () => {
    const { u, open } = native(release('v1.3.0', { 'TuxMail-1.3.0-foss-debug.apk': base + 'TuxMail-1.3.0-foss-debug.apk' }), { version: '1.2.0-debug' });
    await u.check(false);
    await u.install();
    expect(open).toHaveBeenCalledWith(base + 'TuxMail-1.3.0-foss-debug.apk');
  });

  it('never opens a URL outside the fixed repository', async () => {
    const { u } = native(release('v1.3.0', { 'TuxMail-1.3.0-foss.apk': 'https://evil.example/TuxMail-1.3.0-foss.apk' }));
    await u.check(false);
    expect(u.offered).toBe(false);
  });

  it('no notice for the Play build, an up-to-date app, pre-releases, drafts or errors', async () => {
    const apk = { 'TuxMail-1.3.0-foss.apk': base + 'TuxMail-1.3.0-foss.apk' };
    const cases = [
      native(release('v1.3.0', apk), { foss: false }),
      native(release('v1.3.0', apk), { version: '1.3.0' }),
      native(release('v1.3.0', apk), { version: '1.2.0-dev.abc' }),
      native({ ...release('v1.3.0', apk), prerelease: true }),
      native({ ...release('v1.3.0', apk), draft: true }),
      native(release('v1.3.0-rc.1', apk)),
      native(release('v1.3.0', apk), { status: 403 }),
    ];
    for (const c of cases) {
      await c.u.check(false);
      expect(c.u.offered).toBe(false);
    }
    expect(cases[6].u.error).toContain('403');
  });
});
