// SPDX-License-Identifier: AGPL-3.0-or-later
// A failing save or delete of a chat folder is shown, not swallowed (the menu
// and the dialog did nothing visible before).
import { describe, expect, it, vi } from 'vitest';
import { AppState } from './app.svelte';
import { MockTransport } from '../api/mock';

describe('chat folder errors', () => {
  it('delete: shows the error and reports failure', async () => {
    const api = new MockTransport({ latencyMs: 0 });
    vi.spyOn(api, 'deleteChatFolder').mockRejectedValue(new Error('Server nicht erreichbar'));
    const app = new AppState(api);
    const toast = vi.spyOn(app, 'toast');
    expect(await app.deleteChatFolder('cf_1')).toBe(false);
    expect(toast).toHaveBeenCalledWith('Server nicht erreichbar', undefined, 'error');
  });
  it('save: shows the error and reports failure', async () => {
    const api = new MockTransport({ latencyMs: 0 });
    vi.spyOn(api, 'saveChatFolder').mockRejectedValue(new Error('kaputt'));
    const app = new AppState(api);
    const toast = vi.spyOn(app, 'toast');
    const ok = await app.saveChatFolder({ id: '', name: 'X', emoji: '', order: 0, rules: { channels: [], accountIds: [], includeConversationIds: [], excludeConversationIds: [], groups: 'all', unreadOnly: false, excludeMuted: false, excludeArchived: false } } as never);
    expect(ok).toBe(false);
    expect(toast).toHaveBeenCalledWith('kaputt', undefined, 'error');
  });
});
