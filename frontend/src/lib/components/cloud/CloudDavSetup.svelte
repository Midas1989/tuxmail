<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Second step after connecting a Nextcloud account: the calendars and address
  books found on the server (all preselected). Confirming creates the
  CalDAV/CardDAV account with the same login on the server side; the
  credentials never reach the UI.
-->
<script lang="ts">
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import { app } from '../../state';
  import { t } from '../../i18n/index.svelte';
  import type { CloudAccount, DavCollections } from '../../types';
  import DavCollectionPicker from '../settings/DavCollectionPicker.svelte';

  interface Props {
    account: CloudAccount;
    /** Called after the account was created (or the user chose to skip). */
    ondone: (created: boolean) => void;
  }
  let { account, ondone }: Props = $props();

  let cols = $state<DavCollections | null>(null);
  let error = $state<string | null>(null);
  let busy = $state(false);

  $effect(() => {
    const id = account.id;
    cols = null;
    error = null;
    app.api
      .discoverCloudDav(id)
      .then((c) => (cols = c))
      .catch((err) => (error = err instanceof Error ? err.message : String(err)));
  });

  const selected = $derived(cols ? cols.calendars.filter((c) => c.enabled).length + cols.addressBooks.filter((c) => c.enabled).length : 0);
  const nothing = $derived(cols !== null && cols.calendars.length + cols.addressBooks.length === 0);

  async function confirm() {
    if (!cols) return;
    if (selected === 0) {
      error = t('cloud.connect.davSetup.none');
      return;
    }
    busy = true;
    error = null;
    try {
      await app.api.setupCloudDav({
        cloudAccountId: account.id,
        calendars: cols.calendars.filter((c) => c.enabled).map((c) => c.url),
        addressBooks: cols.addressBooks.filter((c) => c.enabled).map((c) => c.url),
      });
      app.toast(t('cloud.connect.davSetup.done', { name: account.displayName }));
      ondone(true);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
      busy = false;
    }
  }
</script>

<div class="setup">
  {#if !cols && !error}
    <p class="hint"><LoaderCircle size={15} class="spin" /> {t('cloud.connect.davSetup.loading')}</p>
  {/if}
  {#if cols}
    {#if nothing}
      <p class="hint">{t('cloud.connect.davSetup.empty')}</p>
    {:else}
      <DavCollectionPicker collections={cols} disabled={busy} />
    {/if}
  {/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  <div class="row-actions">
    <button class="btn btn-ghost" disabled={busy} onclick={() => ondone(false)}>{t('common.action.cancel')}</button>
    <button class="btn btn-primary" disabled={busy || !cols || nothing} onclick={confirm}>
      {#if busy}<LoaderCircle size={15} class="spin" />{/if}
      {t('cloud.connect.davSetup.confirm')}
    </button>
  </div>
</div>

<style>
  .setup {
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
  .row-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
</style>
