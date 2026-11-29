<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Settings → Allgemein → Browser für Links (desktop app only): "Systemstandard"
  or the program the user picked in the native file dialog.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import { app } from '../../state';
  import { linkBrowser } from '../../state/linkBrowser.svelte';
  import { t } from '../../i18n/index.svelte';

  const info = $derived(linkBrowser.info);

  onMount(() => {
    linkBrowser.use(app.api);
    void linkBrowser.refresh();
  });

  async function run(f: () => Promise<void>) {
    try {
      await f();
    } catch (err) {
      app.toast(String(err instanceof Error ? err.message : err), undefined, 'error');
    }
  }
</script>

{#if info.supported}
  <section class="card" id="set-link-browser" aria-labelledby="set-link-browser-h">
    <h2 id="set-link-browser-h">{t('linkBrowser.title')}</h2>
    <p class="muted">{t('linkBrowser.hint')}</p>
    <p class="current" data-testid="link-browser-current" title={info.path}>{info.path ? info.name : t('linkBrowser.system')}</p>
    <div class="row">
      <button class="btn" disabled={linkBrowser.busy} onclick={() => void run(() => linkBrowser.choose())}>{t('linkBrowser.choose')}</button>
      {#if info.path}
        <button class="btn btn-ghost" disabled={linkBrowser.busy} onclick={() => void run(() => linkBrowser.reset())}>{t('linkBrowser.reset')}</button>
      {/if}
    </div>
  </section>
{/if}

<style>
  .muted {
    color: var(--tm-muted);
    font-size: 12.5px;
  }
  .current {
    font-size: 13.5px;
    font-weight: 600;
    margin: 8px 0;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
  }
</style>
