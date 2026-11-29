// SPDX-License-Identifier: AGPL-3.0-or-later
// @vitest-environment jsdom
// Quick search, second step: header-only mails found on the mail servers.
import { describe, expect, it, vi } from 'vitest';
import { AppState } from './app.svelte';
import { MockTransport } from '../api/mock';
import type { MessageSummary } from '../types';

function hit(id: number): MessageSummary {
  return { id, subject: 's' + id, from: [], to: [], cc: [], flags: [], headersOnly: true, preview: '' } as unknown as MessageSummary;
}
function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

async function setup() {
  const api = new MockTransport({ latencyMs: 0 });
  const app = new AppState(api);
  await app.init();
  return { app, srv: vi.spyOn(api, 'searchServerHits') };
}

describe('server hits of the quick search', () => {
  it('asks only for 3 or more characters', async () => {
    const { app, srv } = await setup();
    await app.setSearch('ab');
    expect(srv).not.toHaveBeenCalled();
    srv.mockResolvedValue([hit(9001)]);
    await app.setSearch('abc');
    await vi.waitFor(() => expect(app.serverHitsShown.map((m) => m.id)).toEqual([9001]));
    app.destroy();
  });

  it('ignores a stale answer and clears hits when the text is emptied', async () => {
    const { app, srv } = await setup();
    const first = deferred<MessageSummary[]>();
    srv.mockReturnValueOnce(first.promise);
    await app.setSearch('first');
    expect(app.serverSearchingNow).toBe(true);
    srv.mockResolvedValueOnce([hit(2)]);
    await app.setSearch('second');
    await vi.waitFor(() => expect(app.serverHitsShown.map((m) => m.id)).toEqual([2]));
    first.resolve([hit(1)]);
    await Promise.resolve();
    expect(app.serverHitsShown.map((m) => m.id)).toEqual([2]);
    await app.setSearch('');
    expect(app.serverHitsShown).toEqual([]);
    expect(app.serverSearchingNow).toBe(false);
    app.destroy();
  });

  it('does not show hits that are in the local list and survives an error', async () => {
    const { app, srv } = await setup();
    srv.mockImplementationOnce(async () => {
      app.messages = [hit(5)]; // the local result arrived meanwhile
      return [hit(5), hit(777)];
    });
    await app.setSearch('xyz');
    await vi.waitFor(() => expect(app.serverSearching).toBe(false));
    expect(app.serverHitsShown.map((m) => m.id)).toEqual([777]);
    srv.mockRejectedValueOnce(new Error('offline'));
    await app.setSearch('xyzw');
    await vi.waitFor(() => expect(app.serverSearching).toBe(false));
    expect(app.serverHitsShown).toEqual([]);
    app.destroy();
  });
});
