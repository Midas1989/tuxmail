// SPDX-License-Identifier: AGPL-3.0-or-later
// @vitest-environment jsdom
// One address field for calendars: the probe decides between a subscription
// (ICS/webcal) and a CalDAV login, the user does not pick a protocol.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { button, cleanup, click, render, text, type, until } from '../security/mountUtil';
import { i18n } from '../../i18n/index.svelte';

const h = vi.hoisted(() => ({
  probe: vi.fn(),
  saveCalendar: vi.fn(async (_input: Record<string, unknown>) => ({ id: 9 })),
  addDavAccount: vi.fn(async (_input: Record<string, unknown>) => ({ id: 3 })),
}));

vi.mock('../../state', () => ({
  app: {
    api: { probeCalendarUrl: h.probe, saveCalendar: h.saveCalendar, addDavAccount: h.addDavAccount, syncCalendars: async () => {} },
    toast: vi.fn(),
  },
}));

import CalendarSidebar from './CalendarSidebar.svelte';

async function openAndProbe(address: string): Promise<HTMLElement> {
  const root = render(CalendarSidebar, { calendars: [], onchanged: () => {} });
  await click(button(document.body, /Adresse hinzufügen/));
  type(document.body.querySelector<HTMLInputElement>('input[inputmode="url"]')!, address);
  await click(button(document.body, 'Weiter'));
  return root;
}

beforeEach(async () => {
  await i18n.use('de');
  h.probe.mockReset();
  h.saveCalendar.mockClear();
  h.addDavAccount.mockClear();
});
afterEach(cleanup);

describe('calendar by address', () => {
  it('a feed becomes a subscription with the address that answered', async () => {
    h.probe.mockResolvedValue({ kind: 'ics', url: 'http://schule.example/ferien.ics', name: 'Schulferien' });
    await openAndProbe('webcal://schule.example/ferien.ics');
    await until(() => expect(text(document.body)).toContain('Erkannt: Kalender-Abo'));
    expect(h.probe).toHaveBeenCalledWith('webcal://schule.example/ferien.ics');
    await click(button(document.body, 'Abonnieren'));
    await until(() => expect(h.saveCalendar).toHaveBeenCalled());
    expect(h.saveCalendar.mock.calls[0][0]).toMatchObject({ kind: 'subscription', url: 'http://schule.example/ferien.ics', name: 'Schulferien' });
  });

  it('a server asks for the login and connects as CalDAV', async () => {
    h.probe.mockResolvedValue({ kind: 'caldav', url: 'https://cloud.example.org/' });
    await openAndProbe('cloud.example.org');
    await until(() => expect(text(document.body)).toContain('Erkannt: Kalenderserver'));
    type(document.body.querySelector<HTMLInputElement>('input[autocomplete="username"]')!, 'anna');
    type(document.body.querySelector<HTMLInputElement>('input[type="password"]')!, 'geheim');
    await click(button(document.body, 'Verbinden'));
    await until(() => expect(h.addDavAccount).toHaveBeenCalled());
    expect(h.addDavAccount.mock.calls[0][0]).toMatchObject({ url: 'https://cloud.example.org/', username: 'anna', password: 'geheim', displayName: 'cloud.example.org' });
  });

  it('neither: says so and stays on the address', async () => {
    h.probe.mockResolvedValue({ kind: 'unknown', url: 'https://example.org/' });
    await openAndProbe('example.org');
    await until(() => expect(text(document.body)).toContain('weder ein Kalender-Abo noch ein CalDAV-Server'));
    expect(h.saveCalendar).not.toHaveBeenCalled();
    expect(h.addDavAccount).not.toHaveBeenCalled();
  });
});
