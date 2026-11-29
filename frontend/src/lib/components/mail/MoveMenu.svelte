<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<script lang="ts">
  import FolderInput from '@lucide/svelte/icons/folder-input';
  import { app } from '../../state';
  import { t } from '../../i18n/index.svelte';
  import { connection } from '../../state/connection.svelte';
  import type { Folder } from '../../types';

  interface Props {
    /** Folders of this account are offered. */
    accountId: number;
    currentFolderIds: number[];
    /** The one message to move (reading pane) … */
    messageId?: number;
    /** … or what to do with the chosen folder instead (several selected mails). */
    onpick?: (folderId: number) => Promise<void>;
    /** Why the menu is switched off, e.g. selected mails from several accounts. */
    disabledReason?: string;
    size?: number;
  }
  let { accountId, currentFolderIds, messageId, onpick, disabledReason, size = 17 }: Props = $props();

  const off = $derived(connection.movesBlocked ? t('connection.notAvailableOffline') : disabledReason);

  let open = $state(false);
  let filter = $state('');
  let menu = $state<HTMLDivElement>();
  let trigger = $state<HTMLButtonElement>();

  function depth(f: Folder, all: Folder[]): number {
    let d = 0;
    let p = f.parentId;
    while (p) {
      d++;
      p = all.find((x) => x.id === p)?.parentId;
    }
    return d;
  }

  const folders = $derived((app.folders[accountId] ?? []).filter((f) => !currentFolderIds.includes(f.id) && f.name.toLowerCase().includes(filter.toLowerCase())));

  // Typing a name that no folder has offers to create it and move there.
  const newName = $derived(filter.trim());
  const canCreate = $derived(
    !!newName && app.canCreateFolders(accountId) && !(app.folders[accountId] ?? []).some((f) => f.name.toLowerCase() === newName.toLowerCase()),
  );

  async function createAndPick() {
    const name = newName;
    open = false;
    trigger?.focus();
    const f = await app.createFolder(accountId, name);
    if (!f) return;
    filter = '';
    if (onpick) await onpick(f.id);
    else if (messageId != null) await app.moveTo(messageId, f.id);
  }

  function label(f: Folder): string {
    return f.role ? t(`mail.folder.role.${f.role}` as 'mail.folder.role.inbox') : f.name;
  }

  async function pick(f: Folder) {
    open = false;
    trigger?.focus();
    if (onpick) await onpick(f.id);
    else if (messageId != null) await app.moveTo(messageId, f.id);
  }

  function onkeydown(e: KeyboardEvent) {
    if (!menu) return;
    const items = [...menu.querySelectorAll<HTMLElement>('[role="menuitem"]')];
    const idx = items.indexOf(document.activeElement as HTMLElement);
    if (e.key === 'Escape') {
      e.stopPropagation();
      open = false;
      trigger?.focus();
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      items[Math.min(items.length - 1, idx + 1)]?.focus();
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (idx <= 0) menu.querySelector<HTMLInputElement>('input')?.focus();
      else items[idx - 1]?.focus();
    }
  }

  $effect(() => {
    if (open) menu?.querySelector<HTMLInputElement>('input')?.focus();
  });
</script>

<div class="wrap">
  <button bind:this={trigger} class="icon-btn" aria-haspopup="menu" aria-expanded={open} disabled={!!off} title={off ?? t('common.action.move')} aria-label={t('common.action.move')} data-testid="move-menu" onclick={() => (open = !open)}>
    <FolderInput {size} />
  </button>
  {#if open && !off}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div class="backdrop" role="presentation" onclick={() => (open = false)}></div>
    <div class="menu" role="menu" tabindex="-1" bind:this={menu} {onkeydown} aria-label={t('common.action.move')}>
      <input
        class="input"
        placeholder={app.canCreateFolders(accountId) ? t('mail.move.filterOrCreate') : t('mail.move.filter')}
        bind:value={filter}
        aria-label={t('mail.move.filter')}
        onkeydown={(e) => {
          if (e.key === 'Enter' && canCreate && !folders.length) {
            e.preventDefault();
            void createAndPick();
          }
        }}
      />
      <div class="items">
        {#each folders as f (f.id)}
          {@const all = app.folders[accountId] ?? []}
          <button role="menuitem" class="item" style:padding-left="{10 + depth(f, all) * 14}px" onclick={() => pick(f)}>{label(f)}</button>
        {:else}
          {#if !canCreate}<div class="none">{t('mail.move.none')}</div>{/if}
        {/each}
        {#if canCreate}
          <button role="menuitem" class="item create" onclick={createAndPick} data-testid="move-create">{t('mail.move.create', { name: newName })}</button>
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .wrap {
    position: relative;
  }
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 19;
  }
  .menu {
    position: absolute;
    right: 0;
    top: 36px;
    z-index: 20;
    width: 240px;
    padding: 6px;
    border-radius: 10px;
    background: var(--tm-surface);
    border: 1px solid var(--tm-line);
    box-shadow: var(--tm-shadow-lg);
  }
  .items {
    max-height: 280px;
    overflow: auto;
    margin-top: 6px;
  }
  .item {
    display: block;
    width: 100%;
    text-align: left;
    border: none;
    background: transparent;
    color: var(--tm-fg);
    height: 30px;
    border-radius: 6px;
    font: inherit;
    font-size: 13px;
  }
  .item:hover,
  .item:focus {
    background: var(--tm-accent-soft);
    outline: none;
  }
  .create {
    color: var(--tm-accent);
    font-weight: 600;
    height: auto;
    min-height: 30px;
    padding: 6px 10px;
  }
  .none {
    padding: 8px;
    color: var(--tm-faint);
    font-size: 12.5px;
  }
</style>
