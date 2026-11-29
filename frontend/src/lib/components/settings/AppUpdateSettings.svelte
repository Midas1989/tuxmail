<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Settings → Allgemein → Updates (desktop app only): version, "Automatisch nach
  Updates suchen" and "Jetzt suchen". The notice itself is AppUpdateBar.svelte.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import { app } from '../../state';
  import { appUpdate } from '../../state/appUpdate.svelte';
  import { t } from '../../i18n/index.svelte';

  const info = $derived(appUpdate.info);
  let looked = $state(false);

  onMount(() => {
    appUpdate.use(app.api);
    void app.api.appUpdateStatus(false).then((i) => (appUpdate.info = i));
  });

  async function toggle(e: Event) {
    const on = (e.currentTarget as HTMLInputElement).checked;
    try {
      await appUpdate.setAuto(on);
    } catch (err) {
      app.toast(String(err instanceof Error ? err.message : err), undefined, 'error');
      (e.currentTarget as HTMLInputElement).checked = !on;
    }
  }

  async function checkNow() {
    looked = false;
    await appUpdate.check(true);
    looked = true;
  }

  const methodKey = $derived(
    ({ installer: 'methodInstaller', dmg: 'methodDmg', appimage: 'methodAppimage', package: 'methodPackage', browser: 'methodBrowser' } as const)[info?.method ?? 'browser'],
  );
</script>

{#if info?.supported}
  <section class="card" id="set-update" aria-labelledby="set-update-h">
    <h2 id="set-update-h">{t('settings.pages.general.sections.update')}</h2>
    <p class="muted" data-testid="update-version">{t('appUpdate.settings.version', { version: info.current || '-' })}</p>
    <label class="check">
      <input type="checkbox" checked={info.autoCheck} onchange={toggle} />
      <span>
        {t('appUpdate.settings.auto')}
        <small class="muted">{t('appUpdate.settings.autoHint')}</small>
      </span>
    </label>
    <div class="row">
      <button class="btn" disabled={appUpdate.checking} onclick={() => void checkNow()}>{appUpdate.checking ? t('appUpdate.settings.checking') : t('appUpdate.settings.checkNow')}</button>
      <span class="state" role="status" data-testid="update-state">
        {#if info.devBuild}
          {t('appUpdate.settings.devBuild')}
        {:else if info.error}
          {t(info.error === 'no_release' ? 'appUpdate.settings.noRelease' : 'appUpdate.settings.unreachable')}
        {:else if info.available}
          {t('appUpdate.settings.available', { version: info.latest })}
        {:else if looked && info.latest}
          {t('appUpdate.settings.upToDate')}
        {/if}
      </span>
    </div>
    {#if info.available}
      <div class="row">
        <button class="btn btn-primary" disabled={appUpdate.busy} onclick={() => void appUpdate.install()}>{appUpdate.busy ? t('appUpdate.working') : t('appUpdate.update')}</button>
        <span class="muted">{t(`appUpdate.settings.${methodKey}`)}</span>
      </div>
    {/if}
  </section>
{/if}

<style>
  .check {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    font-size: 13px;
    margin: 8px 0;
  }
  .check small {
    display: block;
  }
  .muted {
    color: var(--tm-muted);
    font-size: 12.5px;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
    margin-top: 8px;
  }
  .state {
    font-size: 13px;
  }
</style>
