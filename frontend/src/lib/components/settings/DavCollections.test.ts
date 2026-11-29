// SPDX-License-Identifier: AGPL-3.0-or-later
// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { button, cleanup, click, render, text, until } from '../security/mountUtil';
import en from '$locales/en.json';

const m = vi.hoisted(() => ({ toast: vi.fn(), load: vi.fn(async () => {}), cloudAccounts: [] as unknown[], accounts: [] as unknown[] }));
vi.mock('../../state', async () => {
  const { MockTransport } = await import('../../api/mock');
  return {
    app: {
      api: new MockTransport({ latencyMs: 0 }),
      toast: m.toast,
      get accounts() {
        return m.accounts;
      },
    },
    cloud: {
      load: m.load,
      ensureLoaded: async () => {},
      get accounts() {
        return m.cloudAccounts;
      },
    },
  };
});

import { app } from '../../state';
import type { MockTransport } from '../../api/mock';
import type { CloudAccount } from '../../types';
import CloudDavSetup from '../cloud/CloudDavSetup.svelte';
import CloudConnectForm from '../cloud/CloudConnectForm.svelte';
import DavAccountCollections from './DavAccountCollections.svelte';
import DavServerAccounts from './DavServerAccounts.svelte';

const mock = () => app.api as unknown as MockTransport;
const s = en.cloud.connect.davSetup;
const c = en.settings.davCollections;

const nextcloud = (over: Partial<CloudAccount> = {}): CloudAccount => ({
  id: 901,
  provider: 'nextcloud',
  displayName: 'Nextcloud (cloud.example.org)',
  server: 'https://cloud.becker-familie.de',
  capabilities: { files: true, share: true, send: false },
  dav: { caldav: 'https://cloud.becker-familie.de/remote.php/dav/calendars/lena/', carddav: 'https://cloud.becker-familie.de/remote.php/dav/addressbooks/users/lena/' },
  ...over,
});
const boxes = (root: ParentNode) => [...root.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')];
const box = (root: ParentNode, name: string) => root.querySelector<HTMLInputElement>(`input[aria-label="${en.settings.davCollections.pick.replace('{name}', name)}"]`)!;

beforeEach(() => {
  vi.clearAllMocks();
  m.cloudAccounts = [];
  m.accounts = [];
});
afterEach(cleanup);

describe('CloudDavSetup (second dialog)', () => {
  it('lists the discovered collections, preselected, marks read-only ones and creates the account for the subset', async () => {
    const setup = vi.spyOn(mock(), 'setupCloudDav');
    const ondone = vi.fn();
    const root = render(CloudDavSetup, { account: nextcloud(), ondone });
    await until(() => expect(boxes(root).length).toBe(5));
    expect(boxes(root).every((b) => b.checked)).toBe(true);
    expect(text(root)).toContain('Feiertage');
    expect(text(root)).toContain(c.readOnly);
    await click(box(root, 'Feiertage'));
    await click(box(root, 'Familie')); // the first "Familie" is the calendar
    await click(button(root, s.confirm));
    await until(() => expect(ondone).toHaveBeenCalledWith(true));
    const arg = setup.mock.calls[0][0];
    expect(arg.cloudAccountId).toBe(901);
    expect(arg.calendars).toHaveLength(1);
    expect(arg.addressBooks).toHaveLength(2);
    // The credentials are never part of the request.
    expect(JSON.stringify(arg)).not.toMatch(/password|secret|token/i);
  });

  it('asks for at least one collection', async () => {
    const root = render(CloudDavSetup, { account: nextcloud(), ondone: vi.fn() });
    await until(() => expect(boxes(root).length).toBe(5));
    for (const b of boxes(root)) await click(b);
    await click(button(root, s.confirm));
    await until(() => expect(root.querySelector('[role="alert"]')?.textContent).toContain(s.none));
  });

  it('cancel creates nothing', async () => {
    const setup = vi.spyOn(mock(), 'setupCloudDav');
    const ondone = vi.fn();
    const root = render(CloudDavSetup, { account: nextcloud(), ondone });
    await until(() => expect(boxes(root).length).toBe(5));
    await click(button(root, en.common.action.cancel));
    expect(ondone).toHaveBeenCalledWith(false);
    expect(setup).not.toHaveBeenCalled();
  });
});

describe('CloudConnectForm offer after connecting Nextcloud', () => {
  const connect = (acc: CloudAccount) => {
    vi.spyOn(mock(), 'startCloudLogin').mockResolvedValue({ id: 'cl_1', provider: acc.provider, status: 'done', account: acc });
    const ondone = vi.fn();
    const root = render(CloudConnectForm, { provider: acc.provider, ondone, oncancel: vi.fn() });
    return { root, ondone };
  };
  const signIn = async (root: HTMLElement) => {
    (root.querySelector('input[required]') as HTMLInputElement).value = 'cloud.example.org';
    (root.querySelector('input[required]') as HTMLInputElement).dispatchEvent(new Event('input', { bubbles: true }));
    await click(button(root, en.cloud.connect.signInBrowser));
  };

  it('"Nein" falls back to the manual hint card', async () => {
    const { root, ondone } = connect(nextcloud());
    await signIn(root);
    await until(() => expect(text(root)).toContain(s.ask));
    expect(text(root)).not.toContain(en.files.dav.hint);
    await click(button(root, s.no));
    await until(() => expect(text(root)).toContain(en.files.dav.hint));
    await click(button(root, en.cloud.connect.finish));
    expect(ondone).toHaveBeenCalled();
  });

  it('"Ja" opens the selection', async () => {
    const { root } = connect(nextcloud());
    await signIn(root);
    await until(() => expect(text(root)).toContain(s.ask));
    await click(button(root, s.yes));
    await until(() => expect(boxes(root).length).toBe(5));
  });

  it('no offer for other providers or when the DAV account exists', async () => {
    const { root } = connect(nextcloud({ dav: { caldav: 'x', carddav: 'y', accountId: 5 } }));
    await signIn(root);
    await until(() => expect(text(root)).toContain(en.files.dav.hint));
    expect(text(root)).not.toContain(s.ask);
  });
});

describe('DavAccountCollections (account edit / settings)', () => {
  it('shows the server collections and saves the selection', async () => {
    const set = vi.spyOn(mock(), 'setAccountDavCollections');
    const root = render(DavAccountCollections, { accountId: 77 });
    await until(() => expect(boxes(root).length).toBe(5));
    await click(box(root, 'Persönlich'));
    await click(button(root, c.save));
    await until(() => expect(set).toHaveBeenCalled());
    expect(set.mock.calls[0][0]).toBe(77);
    expect(set.mock.calls[0][1].calendars).toHaveLength(2);
    expect(set.mock.calls[0][1].addressBooks).toHaveLength(2);
    await until(() => expect(text(root)).toContain(c.saved));
    expect(box(root, 'Persönlich').checked).toBe(false);
  });
});

describe('DavServerAccounts (Settings > Kalender & Kontakte)', () => {
  it('lists DAV accounts and offers the Nextcloud setup only without a DAV account', async () => {
    m.accounts = [{ id: 77, kind: 'caldav', displayName: 'Nextcloud DAV', enabled: true, sortOrder: 0 }];
    m.cloudAccounts = [nextcloud(), nextcloud({ id: 902, displayName: 'Zweit-Cloud', dav: { caldav: 'a', carddav: 'b', accountId: 77 } })];
    const root = render(DavServerAccounts, {});
    await until(() => expect(boxes(root).length).toBe(5));
    expect(text(root)).toContain('Nextcloud DAV');
    expect(root.querySelectorAll('button').length).toBeGreaterThan(1);
    await click(button(root, en.cloud.connect.davSetup.button));
    await until(() => expect(text(root)).toContain(s.title));
    expect([...root.querySelectorAll('.sub')].map((e) => e.textContent)).toEqual(['Nextcloud (cloud.example.org)']);
  });
});
