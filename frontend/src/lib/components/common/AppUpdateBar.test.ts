// SPDX-License-Identifier: AGPL-3.0-or-later
// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { button, cleanup, click, render, until } from '../security/mountUtil';
import en from '$locales/en.json';

const toast = vi.hoisted(() => vi.fn());
vi.mock('../../state', async () => {
  const { MockTransport } = await import('../../api/mock');
  return { app: { api: new MockTransport({ latencyMs: 0 }), toast } };
});

import { app } from '../../state';
import type { MockTransport } from '../../api/mock';
import { appUpdate } from '../../state/appUpdate.svelte';
import AppUpdateBar from './AppUpdateBar.svelte';
import AppUpdateSettings from '../settings/AppUpdateSettings.svelte';

const mock = () => app.api as unknown as MockTransport;

beforeEach(() => {
  const m = mock();
  m.appUpdate = { supported: true, autoCheck: true, current: '1.2.0', latest: '', available: false, devBuild: false, method: 'appimage', releaseUrl: '' };
  m.appUpdateLatest = '1.3.0';
  m.appUpdateCalls = [];
  appUpdate.use(app.api);
  Object.assign(appUpdate, { info: null, result: null, error: '', snoozed: '', busy: false, checking: false, native: false });
  Object.defineProperty(appUpdate, 'deps', { value: { desktop: true, storage: { getItem: () => null, setItem: () => {} }, quit: vi.fn() }, configurable: true });
});
afterEach(() => {
  cleanup();
  toast.mockClear();
});

describe('AppUpdateBar', () => {
  it('shows nothing without a newer version', () => {
    expect(render(AppUpdateBar, {}).querySelector('[data-testid="app-update-bar"]')).toBeNull();
  });

  it('offers the update; "Später" hides it', async () => {
    await appUpdate.check(false);
    const root = render(AppUpdateBar, {});
    expect(root.textContent).toContain('TuxMail 1.3.0 is available.');
    click(button(root, en.appUpdate.later));
    await until(() => expect(root.querySelector('[data-testid="app-update-bar"]')).toBeNull());
  });

  it('"Aktualisieren" downloads and tells about the AppImage, then offers the restart', async () => {
    mock().appUpdateResult = { action: 'restart', version: '1.3.0', releaseUrl: 'u' };
    await appUpdate.check(false);
    const root = render(AppUpdateBar, {});
    click(button(root, en.appUpdate.update));
    await until(() => expect(root.textContent).toContain('Restart to use the new version'));
    click(button(root, en.appUpdate.restartNow));
    await until(() => expect(mock().appUpdateCalls).toContain('restart'));
  });

  it('a package shows the command to run', async () => {
    mock().appUpdateResult = { action: 'command', version: '1.3.0', command: "sudo apt install '/home/u/Downloads/tuxmail_1.3.0-1_amd64.deb'", path: '/home/u/Downloads/tuxmail_1.3.0-1_amd64.deb', releaseUrl: 'u' };
    await appUpdate.check(false);
    const root = render(AppUpdateBar, {});
    click(button(root, en.appUpdate.update));
    await until(() => expect(root.querySelector('[data-testid="app-update-command"]')?.textContent).toBe("sudo apt install '/home/u/Downloads/tuxmail_1.3.0-1_amd64.deb'"));
  });

  it('shows a failed update with its reason', async () => {
    mock().appUpdateInstall = () => Promise.reject(new Error('checksum mismatch'));
    await appUpdate.check(false);
    const root = render(AppUpdateBar, {});
    click(button(root, en.appUpdate.update));
    await until(() => expect(root.textContent).toContain('The update failed: checksum mismatch'));
  });
});

describe('AppUpdateSettings', () => {
  it('is not rendered where the transport has no self-update (web client)', async () => {
    mock().appUpdate = { ...mock().appUpdate, supported: false };
    const root = render(AppUpdateSettings, {});
    await Promise.resolve();
    expect(root.querySelector('#set-update')).toBeNull();
  });

  it('shows the version, toggles the automatic check and checks now', async () => {
    const root = render(AppUpdateSettings, {});
    await until(() => expect(root.querySelector('#set-update')).toBeTruthy());
    expect(root.querySelector('[data-testid="update-version"]')?.textContent).toContain('1.2.0');
    const box = root.querySelector('input[type="checkbox"]') as HTMLInputElement;
    expect(box.checked).toBe(true);
    box.checked = false;
    box.dispatchEvent(new Event('change', { bubbles: true }));
    await until(() => expect(mock().appUpdateCalls).toContain('auto:false'));
    click(button(root, en.appUpdate.settings.checkNow));
    await until(() => expect(root.querySelector('[data-testid="update-state"]')?.textContent).toContain('Version 1.3.0 is available.'));
    expect(mock().appUpdateCalls).toContain('status:true');
  });
});
