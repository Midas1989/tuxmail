<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Settings > Kalender & Kontakte: per CalDAV/CardDAV account the calendars and
  address books on the server with checkboxes, and the offer to set up
  calendars and contacts for connected Nextcloud accounts that have no
  CalDAV/CardDAV account yet.
-->
<script lang="ts">
  import { app, cloud } from '../../state';
  import { t } from '../../i18n/index.svelte';
  import type { CloudAccount } from '../../types';
  import CloudDavSetupDialog from '../cloud/CloudDavSetupDialog.svelte';
  import DavAccountCollections from './DavAccountCollections.svelte';

  const davAccounts = $derived(app.accounts.filter((a) => a.kind === 'caldav' || a.kind === 'carddav'));
  const offers = $derived(cloud.accounts.filter((a) => a.provider === 'nextcloud' && a.dav && !a.dav.accountId));
  let setup = $state<CloudAccount | null>(null);

  $effect(() => {
    void cloud.ensureLoaded();
  });

  async function setupDone(created: boolean) {
    setup = null;
    if (created) {
      await cloud.load();
    }
  }
</script>

{#if davAccounts.length || offers.length}
  <section class="card" id="set-dav-collections" aria-labelledby="set-dav-collections-h">
    <h2 id="set-dav-collections-h">{t('settings.accountEdit.tab.collections')}</h2>
    {#each davAccounts as acc (acc.id)}
      <div class="acc">
        <h3>{t('settings.davCollections.accountHeading', { name: acc.displayName })}</h3>
        <DavAccountCollections accountId={acc.id} />
      </div>
    {/each}
    {#each offers as o (o.id)}
      <div class="acc">
        <button class="btn" onclick={() => (setup = o)}>{t('cloud.connect.davSetup.button')}</button>
        <span class="sub">{o.displayName}</span>
      </div>
    {/each}
  </section>
{/if}
{#if setup}
  <CloudDavSetupDialog account={setup} onclose={setupDone} />
{/if}

<style>
  .acc {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-top: 12px;
  }
  .acc h3 {
    margin: 0;
    font-size: 14px;
  }
  .sub {
    font-size: 12.5px;
    color: var(--tm-muted);
  }
</style>
