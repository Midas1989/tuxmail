// SPDX-License-Identifier: AGPL-3.0-or-later
// @vitest-environment jsdom
//
// A search set elsewhere (terminal view "/") must show up in the search field of
// the normal view, so it can be changed or cleared there.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync } from 'svelte';
import { cleanup, render } from '../components/security/mountUtil';
import { app } from '../state';
import MailScreen from './MailScreen.svelte';

vi.hoisted(() => {
  (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  app.search = '';
});

describe('mail search field', () => {
  it('follows a search made in the terminal view and clears it', async () => {
    const set = vi.spyOn(app, 'setSearch').mockImplementation(async (q) => {
      app.search = q;
    });
    vi.spyOn(app, 'reloadList').mockResolvedValue();
    const root = render(MailScreen, {} as never);
    const field = root.querySelector<HTMLInputElement>('input[data-search]')!;
    expect(field.value).toBe('');

    app.search = 'rechnung'; // what the terminal's "/rechnung" does
    flushSync();
    expect(field.value).toBe('rechnung');

    root.querySelector<HTMLButtonElement>('button[aria-label="Clear search"], button[aria-label="Suche leeren"]')?.click();
    flushSync();
    expect(set).toHaveBeenLastCalledWith('');
    expect(field.value).toBe('');
  });

  it('keeps the first typed letter', async () => {
    vi.useFakeTimers();
    try {
      const set = vi.spyOn(app, 'setSearch').mockImplementation(async (q) => {
        app.search = q;
      });
      vi.spyOn(app, 'reloadList').mockResolvedValue();
      const root = render(MailScreen, {} as never);
      const field = root.querySelector<HTMLInputElement>('input[data-search]')!;
      for (const ch of 'Angebot') {
        field.value += ch;
        // In a browser, typing runs the field's own listener (bind:value), then pending effects,
        // then the delegated oninput. jsdom's dispatchEvent runs both without effects in between,
        // so the two steps are separate here: first the field only (no bubbling), effects, then oninput.
        field.dispatchEvent(new Event('input', { bubbles: false }));
        await Promise.resolve();
        flushSync();
        field.dispatchEvent(new Event('input', { bubbles: true }));
        flushSync();
      }
      expect(field.value).toBe('Angebot');
      vi.advanceTimersByTime(300);
      expect(set).toHaveBeenLastCalledWith('Angebot');
    } finally {
      vi.useRealTimers();
    }
  });

  it('never writes into the field while it has the focus', async () => {
    vi.spyOn(app, 'setSearch').mockImplementation(async (q) => {
      app.search = q;
    });
    vi.spyOn(app, 'reloadList').mockResolvedValue();
    const root = render(MailScreen, {} as never);
    const field = root.querySelector<HTMLInputElement>('input[data-search]')!;
    field.focus();
    field.value = 'Ange'; // the keyboard is ahead of the debounced search
    app.search = 'Ang'; // the search for an earlier state arrives
    flushSync();
    expect(field.value).toBe('Ange');
    field.blur();
    app.search = 'rechnung'; // set elsewhere while the field is not in use
    flushSync();
    expect(field.value).toBe('rechnung');
  });

  it('takes the focus back when it is lost right after new results without a touch', async () => {
    vi.spyOn(app, 'setSearch').mockImplementation(async (q) => {
      app.search = q;
    });
    vi.spyOn(app, 'reloadList').mockResolvedValue();
    const root = render(MailScreen, {} as never);
    const field = root.querySelector<HTMLInputElement>('input[data-search]')!;
    field.focus();
    field.value = 'M';
    field.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    app.messages = [...app.messages]; // the results replace the list
    flushSync();
    field.blur(); // focus lost by itself (Android)
    await new Promise((r) => requestAnimationFrame(() => r(null)));
    expect(document.activeElement).toBe(field);

    // A touch elsewhere moves the focus away for good.
    window.dispatchEvent(new Event('pointerdown'));
    field.blur();
    await new Promise((r) => requestAnimationFrame(() => r(null)));
    expect(document.activeElement).not.toBe(field);
  });
});
