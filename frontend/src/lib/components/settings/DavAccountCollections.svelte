<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Which calendars and address books of a CalDAV/CardDAV account are
  synchronized (account edit dialog, Settings > Kalender & Kontakte). The
  server lists all collections; unchecked ones are not synced and are removed
  from this device (the server keeps them).
-->
<script lang="ts">
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import { app } from '../../state';
  import { t } from '../../i18n/index.svelte';
  import type { DavCollections } from '../../types';
  import DavCollectionPicker from './DavCollectionPicker.svelte';

  interface Props {
    accountId: number;
  }
  let { accountId }: Props = $props();

  let cols = $state<DavCollections | null>(null);
  let error = $state<string | null>(null);
  let busy = $state(false);
  let saved = $state(false);

  async function load() {
    error = null;
    try {
      cols = await app.api.listAccountDavCollections(accountId);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    }
  }
  $effect(() => {
    void accountId;
    void load();
  });

  async function save() {
    if (!cols) return;
    busy = true;
    saved = false;
    error = null;
    try {
      cols = await app.api.setAccountDavCollections(accountId, {
        calendars: cols.calendars.filter((c) => c.enabled).map((c) => c.url),
        addressBooks: cols.addressBooks.filter((c) => c.enabled).map((c) => c.url),
      });
      saved = true;
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }
</script>

<div class="dav-collections">
  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}
  {#if !cols}
    {#if !error}<p class="hint"><LoaderCircle size={15} class="spin" /> {t('settings.davCollections.loading')}</p>{/if}
  {:else}
    <DavCollectionPicker collections={cols} disabled={busy} />
    <p class="hint">{t('settings.davCollections.hint')}</p>
    <div class="row-actions">
      {#if saved}<span class="ok" role="status">{t('settings.davCollections.saved')}</span>{/if}
      <button class="btn btn-primary" disabled={busy} onclick={save}>
        {#if busy}<LoaderCircle size={14} class="spin" />{/if}
        {t('settings.davCollections.save')}
      </button>
    </div>
  {/if}
</div>

<style>
  .dav-collections {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .hint {
    margin: 0;
    font-size: 12.5px;
    color: var(--tm-muted);
  }
  .error {
    margin: 0;
    color: var(--tm-danger);
    font-size: 13px;
  }
  .ok {
    color: var(--tm-success);
    font-size: 13px;
    align-self: center;
  }
  .row-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
</style>
