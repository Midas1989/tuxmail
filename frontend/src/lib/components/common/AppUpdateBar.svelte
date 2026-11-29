<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  "TuxMail X is available" for the device apps (desktop and Android, see
  state/appUpdate.svelte.ts). Not in the browser: the web client updates with its
  server (UpdateBar.svelte). "Später" keeps the notice away until the next version.
  After the click the bar tells what happened: installer started, disk image
  opened, AppImage replaced (restart), or the command for a .deb/.rpm.
-->
<script lang="ts">
  import Download from '@lucide/svelte/icons/download';
  import { app } from '../../state';
  import { appUpdate } from '../../state/appUpdate.svelte';
  import { t } from '../../i18n/index.svelte';

  const r = $derived(appUpdate.result);
  const text = $derived.by(() => {
    if (!r) return '';
    const v = { version: r.version, path: r.path ?? '' };
    switch (r.action) {
      case 'launched':
        return t('appUpdate.launched', v);
      case 'opened':
        return t('appUpdate.opened', v);
      case 'restart':
        return t('appUpdate.restart', v);
      case 'command':
        return t('appUpdate.command', v);
      default:
        return t('appUpdate.browser', v);
    }
  });

  async function copy() {
    if (await appUpdate.copyCommand()) app.toast(t('appUpdate.copied'));
  }
</script>

{#if appUpdate.offered || r || appUpdate.error}
  <div class="bar" role="status" data-testid="app-update-bar">
    <Download size={15} aria-hidden="true" />
    <span class="text">
      {#if appUpdate.error}
        {t('appUpdate.failed', { error: appUpdate.error })}
      {:else if r}
        {text}
        {#if r.action === 'command' && r.command}<code class="cmd" data-testid="app-update-command">{r.command}</code>{/if}
      {:else if appUpdate.busy}
        {t('appUpdate.working')}
      {:else}
        {t('appUpdate.bannerText', { version: appUpdate.version })}
        {#if appUpdate.kind === 'native'}<span class="hint">{t('appUpdate.androidHint')}</span>{/if}
      {/if}
    </span>
    {#if appUpdate.error || r}
      {#if r?.action === 'restart'}
        <button class="btn btn-primary" onclick={() => void appUpdate.restart()}>{t('appUpdate.restartNow')}</button>
      {:else if r?.action === 'command'}
        <button class="btn btn-primary" onclick={() => void copy()}>{t('appUpdate.copy')}</button>
      {/if}
      <button class="btn" onclick={() => appUpdate.dismiss()}>{t('appUpdate.close')}</button>
    {:else}
      <button class="btn btn-primary" disabled={appUpdate.busy} onclick={() => void appUpdate.install()}>{appUpdate.kind === 'native' ? t('appUpdate.download') : t('appUpdate.update')}</button>
      <button class="btn" disabled={appUpdate.busy} onclick={() => appUpdate.later()}>{t('appUpdate.later')}</button>
    {/if}
  </div>
{/if}

<style>
  .bar {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 34px;
    padding: 4px 12px;
    font-size: 13px;
    background: color-mix(in srgb, var(--tm-accent, #2563eb) 14%, var(--tm-surface));
    color: var(--tm-fg);
    border-bottom: 1px solid var(--tm-line);
  }
  .text {
    flex: 1;
    min-width: 0;
    line-height: 1.3;
  }
  .hint {
    color: var(--tm-muted);
    margin-left: 6px;
  }
  .cmd {
    display: block;
    margin-top: 2px;
    font-family: var(--tm-mono);
    font-size: 12px;
    overflow-wrap: anywhere;
    user-select: all;
  }
  .btn {
    height: 26px;
    white-space: nowrap;
  }
  @media (max-width: 639px), (pointer: coarse) and (max-height: 500px) {
    .bar {
      flex-wrap: wrap;
    }
  }
</style>
