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
import { linkBrowser } from '../../state/linkBrowser.svelte';
import { openExternal, setCustomLinkOpener } from '../../platform';
import LinkBrowserSettings from './LinkBrowserSettings.svelte';

const mock = () => app.api as unknown as MockTransport;

beforeEach(() => {
  const m = mock();
  m.linkBrowserInfo = { supported: true, path: '', name: '' };
  m.chooseLinkBrowserResult = { supported: true, path: '/usr/bin/firefox', name: 'firefox' };
  m.openLinkResult = 'custom';
  m.linkCalls = [];
  linkBrowser.use(app.api);
  linkBrowser.info = { supported: false, path: '', name: '' };
});
afterEach(() => {
  cleanup();
  setCustomLinkOpener(null);
  vi.unstubAllGlobals();
  delete (window as unknown as Record<string, unknown>).go;
  delete (window as unknown as Record<string, unknown>).runtime;
});

describe('LinkBrowserSettings', () => {
  it('is not rendered where the transport has no such setting (web client)', async () => {
    mock().linkBrowserInfo = { supported: false, path: '', name: '' };
    const root = render(LinkBrowserSettings, {});
    await Promise.resolve();
    expect(root.querySelector('#set-link-browser')).toBeNull();
  });

  it('shows the system default, chooses a browser and goes back', async () => {
    const root = render(LinkBrowserSettings, {});
    await until(() => expect(root.querySelector('#set-link-browser')).toBeTruthy());
    expect(root.querySelector('[data-testid="link-browser-current"]')?.textContent).toBe(en.linkBrowser.system);
    expect(root.textContent).not.toContain(en.linkBrowser.reset);
    click(button(root, en.linkBrowser.choose));
    await until(() => expect(root.querySelector('[data-testid="link-browser-current"]')?.textContent).toBe('firefox'));
    click(button(root, en.linkBrowser.reset));
    await until(() => expect(root.querySelector('[data-testid="link-browser-current"]')?.textContent).toBe(en.linkBrowser.system));
    expect(mock().linkCalls).toEqual(['choose', 'reset']);
  });

  it('keeps the setting when the dialog is cancelled', async () => {
    mock().chooseLinkBrowserResult = null;
    const root = render(LinkBrowserSettings, {});
    await until(() => expect(root.querySelector('#set-link-browser')).toBeTruthy());
    click(button(root, en.linkBrowser.choose));
    await until(() => expect(mock().linkCalls).toEqual(['choose']));
    expect(root.querySelector('[data-testid="link-browser-current"]')?.textContent).toBe(en.linkBrowser.system);
  });
});

describe('openExternal routing', () => {
  function desktop() {
    const open = vi.fn();
    Object.assign(window, { go: { app: { Api: {} } }, runtime: { BrowserOpenURL: open } });
    return open;
  }

  it('uses the system browser without a chosen browser', async () => {
    const open = desktop();
    await linkBrowser.start(app.api, true);
    openExternal('https://example.com/');
    expect(open).toHaveBeenCalledWith('https://example.com/');
    expect(mock().linkCalls).toEqual([]);
  });

  it('uses the binding with a chosen browser and does not open twice', async () => {
    const open = desktop();
    mock().linkBrowserInfo = { supported: true, path: '/usr/bin/firefox', name: 'firefox' };
    await linkBrowser.start(app.api, true);
    openExternal('https://example.com/');
    await until(() => expect(mock().linkCalls).toEqual(['open:https://example.com/']));
    await Promise.resolve();
    expect(open).not.toHaveBeenCalled();
  });

  it('falls back to the system browser when the core says so or fails', async () => {
    const open = desktop();
    mock().linkBrowserInfo = { supported: true, path: '/usr/bin/firefox', name: 'firefox' };
    await linkBrowser.start(app.api, true);
    mock().openLinkResult = 'default';
    openExternal('https://example.com/a');
    await until(() => expect(open).toHaveBeenCalledWith('https://example.com/a'));
    mock().openLink = () => Promise.reject(new Error('boom'));
    openExternal('https://example.com/b');
    await until(() => expect(open).toHaveBeenCalledWith('https://example.com/b'));
  });

  it('ignores non-http links', async () => {
    const open = desktop();
    mock().linkBrowserInfo = { supported: true, path: '/usr/bin/firefox', name: 'firefox' };
    await linkBrowser.start(app.api, true);
    openExternal('javascript:alert(1)');
    expect(open).not.toHaveBeenCalled();
    expect(mock().linkCalls).toEqual([]);
  });
});
