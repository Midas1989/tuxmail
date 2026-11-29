// SPDX-License-Identifier: AGPL-3.0-or-later
// Several checked mails move into a chosen folder in one call; undo sends each
// back to the folder it came from.
import { describe, expect, it, vi } from 'vitest';
import { AppState } from './app.svelte';
import { MockTransport } from '../api/mock';
import type { Folder, MessageSummary } from '../types';

describe('bulkMove', () => {
  it('moves the checked mails of one account and offers undo', async () => {
    const api = new MockTransport({ latencyMs: 0 });
    const move = vi.spyOn(api, 'move').mockResolvedValue(undefined as never);
    const app = new AppState(api);
    const folders = [
      { id: 10, accountId: 1, name: 'Posteingang', role: 'inbox' },
      { id: 11, accountId: 1, name: 'Rechnungen', role: null },
      { id: 20, accountId: 2, name: 'Posteingang', role: 'inbox' },
    ] as unknown as Folder[];
    vi.spyOn(app, 'folder').mockImplementation((id: number) =>
      folders.find((f) => f.id === id),
    );
    vi.spyOn(app, 'folderPath').mockReturnValue('Rechnungen');
    app.messages = [
      { id: 1, accountId: 1, folderIds: [10] },
      { id: 2, accountId: 1, folderIds: [10] },
      { id: 3, accountId: 2, folderIds: [20] },
    ] as unknown as MessageSummary[];
    app.checked = [1, 2, 3];
    const toast = vi.spyOn(app, 'toast');

    await app.bulkMove(11);

    expect(move).toHaveBeenCalledWith([1, 2], 11); // the mail of the other account stays
    expect(app.checked).toEqual([]);
    const [msg, undo] = toast.mock.calls[0];
    expect(msg).toContain('Rechnungen');
    move.mockClear();
    undo!.run();
    expect(move).toHaveBeenCalledWith([1, 2], 10);
  });
});
