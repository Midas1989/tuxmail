<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Settings -> Administration -> Update: the newest release on GitHub against the running version, and "update
  now" after a fresh confirmation. The server only hands the version number to a root helper (see
  internal/server/api_admin_update.go); this screen shows the helper's progress. The server restarts during
  the update, so failed polls are expected: they are waited out, and the page reloads once the new version
  answers. Installations without the helper (Docker, no tuxmail-update.path) only get the command to run.
-->
<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import StepUpDialog from './StepUpDialog.svelte';
  import { t, fmt, type MessageKey } from '../../i18n/index.svelte';
  import type { UpdateRun, UpdateStatus } from '../../api/admin';
  import type { Reauth } from '../../api/security';
  import type { AdminPanelProps } from '../../admin/panel';
  import { adminErrorMessage } from '../../admin/errors';

  interface Props extends AdminPanelProps {
    /** Polling interval while an update runs. */
    pollMs?: number;
    /** Reloads the page once the new version answers (tests replace it). */
    reload?: () => void;
  }
  let { client, me, notify, pollMs = 3000, reload = () => location.reload() }: Props = $props();

  let status = $state<UpdateStatus | null>(null);
  let loadError = $state('');
  let checking = $state(false);
  let confirming = $state(false);
  /** This screen started or joined a run: when the new version answers, the page reloads. */
  let watching = $state(false);
  /** The server did not answer the last poll (it is restarting). */
  let unreachable = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let destroyed = false;

  const run = $derived(status?.run ?? null);
  const active = $derived(!!run && (run.state === 'queued' || run.state === 'running') && !run.stalled);
  const canUpdate = $derived(!!status?.available && status.selfUpdate && !active);

  const dockerCommand = $derived(`docker pull ghcr.io/midas1989/tuxmail:${status?.latest ?? ''}`);
  // Setting the helper up without an update available: the playbook with the running version.
  const playbookVersion = $derived(status?.available ? (status.latest ?? '') : (status?.current ?? ''));
  const ansibleCommand = $derived(`ansible-playbook site.yml -e tuxmail_version=${playbookVersion} --tags tuxmail`);
  /** The server says why there is no button (from 1.3.3 on). */
  const helperProblem = $derived(!!status?.enabled && !status.selfUpdate && (status.setup === 'missing' || status.setup === 'not_enabled'));

  async function load(refresh = false) {
    try {
      status = await client.updateStatus(refresh);
      loadError = '';
      unreachable = false;
      return true;
    } catch (err) {
      if (watching) unreachable = true;
      else loadError = adminErrorMessage(err, t);
      return false;
    }
  }

  async function check() {
    checking = true;
    await load(true);
    checking = false;
  }

  function schedule() {
    clearTimeout(timer);
    if (destroyed) return;
    timer = setTimeout(poll, pollMs);
  }

  async function poll() {
    const ok = await load();
    const r = status?.run;
    if (ok && watching && r) {
      if (r.state === 'ok' && status && status.current === r.version) {
        // The new version answers: load its frontend.
        reload();
        return;
      }
      if (r.state === 'failed' || r.state === 'rolled_back' || r.stalled) {
        watching = false;
        return;
      }
    }
    if (watching) schedule();
  }

  onMount(async () => {
    await load();
    if (active) {
      watching = true;
      schedule();
    }
  });
  onDestroy(() => {
    destroyed = true;
    clearTimeout(timer);
  });

  async function start(reauth: Reauth) {
    if (!status?.latest) return;
    await client.requestUpdate(status.latest, reauth);
    confirming = false;
    notify(t('admin.update.requested'));
    watching = true;
    await load();
    schedule();
  }

  const STEPS = {
    prepare: 'admin.update.step.prepare',
    download: 'admin.update.step.download',
    verify: 'admin.update.step.verify',
    extract: 'admin.update.step.extract',
    backup: 'admin.update.step.backup',
    switch: 'admin.update.step.switch',
    restart: 'admin.update.step.restart',
    cleanup: 'admin.update.step.cleanup',
  } as const satisfies Record<string, MessageKey>;
  const stepText = (r: UpdateRun) => t(r.step && r.step in STEPS ? STEPS[r.step as keyof typeof STEPS] : STEPS.prepare);
  const runDate = (r: UpdateRun) => fmt().dateTime(r.updatedAt);
</script>

<div class="update">
  <p class="what">{t('admin.update.what')}</p>

  {#if loadError}
    <p class="alert" role="alert">{loadError}</p>
  {:else if !status}
    <p class="what">{t('admin.loading')}</p>
  {:else}
    <dl class="facts">
      <dt>{t('admin.update.current')}</dt>
      <dd data-testid="update-current">{status.current}</dd>
      {#if status.enabled && status.latest}
        <dt>{t('admin.update.latest')}</dt>
        <dd data-testid="update-latest">
          {status.latest}
          {#if status.releaseUrl}
            <a href={status.releaseUrl} target="_blank" rel="noopener noreferrer" data-testid="update-notes">{t('admin.update.notes')} <ExternalLink size={13} aria-hidden="true" /></a>
          {/if}
        </dd>
      {/if}
    </dl>

    {#if !status.enabled}
      <p class="what" data-testid="update-disabled">{t('admin.update.disabled')}</p>
    {:else if status.devBuild}
      <p class="what" data-testid="update-dev">{t('admin.update.devBuild')}</p>
    {:else if status.checkFailed && !status.latest}
      <p class="alert" role="alert" data-testid="update-checkfailed"><TriangleAlert size={16} aria-hidden="true" /> {t('admin.update.checkFailed')}</p>
    {:else if status.available}
      <p class="avail" data-testid="update-available">{t('admin.update.available', { version: status.latest ?? '' })}</p>
    {:else}
      <p class="what" data-testid="update-uptodate">{t('admin.update.upToDate')}</p>
    {/if}

    {#if helperProblem && status.setup}
      <div class="manual" data-testid="update-setup" data-setup={status.setup}>
        <p class="what">{status.setup === 'missing' ? t('admin.update.setupMissing') : t('admin.update.setupNotEnabled')}</p>
        <pre class="mono">{ansibleCommand}</pre>
        <p class="what">{t('admin.update.inventory', { version: playbookVersion })}</p>
      </div>
    {:else if status.available && !status.selfUpdate && status.setup === 'container'}
      <div class="manual" data-testid="update-manual">
        <p class="what">{t('admin.update.manualContainer')}</p>
        <pre class="mono">{dockerCommand}</pre>
      </div>
    {:else if status.available && !status.selfUpdate}
      <div class="manual" data-testid="update-manual">
        <p class="what">{t('admin.update.manual')}</p>
        <p class="what">{t('admin.update.manualDocker')}</p>
        <pre class="mono">{dockerCommand}</pre>
        <p class="what">{t('admin.update.manualAnsible')}</p>
        <pre class="mono">{ansibleCommand}</pre>
      </div>
    {/if}

    {#if run}
      <div class="run" class:bad={run.state === 'failed' || run.state === 'rolled_back' || run.stalled} role="status" aria-live="polite" data-testid="update-run">
        {#if run.stalled}
          <p><TriangleAlert size={16} aria-hidden="true" /> {t('admin.update.stalled')}</p>
        {:else if run.state === 'queued'}
          <p><LoaderCircle class="spin" size={16} aria-hidden="true" /> {t('admin.update.queued', { version: run.version })}</p>
        {:else if run.state === 'running'}
          <p><LoaderCircle class="spin" size={16} aria-hidden="true" /> {t('admin.update.running', { version: run.version })} {stepText(run)}</p>
        {:else if run.state === 'ok'}
          <p data-testid="update-ok">{t('admin.update.done', { version: run.version, date: runDate(run) })}</p>
        {:else if run.state === 'rolled_back'}
          <p data-testid="update-rolledback"><TriangleAlert size={16} aria-hidden="true" /> {t('admin.update.rolledBack', { version: run.version, from: run.from ?? '' })}</p>
        {:else}
          <p data-testid="update-failed"><TriangleAlert size={16} aria-hidden="true" /> {t('admin.update.failed', { version: run.version })}</p>
        {/if}
        {#if run.message && (run.state === 'failed' || run.state === 'rolled_back')}<p class="msg">{run.message}</p>{/if}
        {#if unreachable}<p class="msg" data-testid="update-unreachable">{t('admin.update.unreachable')}</p>{/if}
      </div>
    {/if}

    <div class="actions">
      {#if canUpdate}
        <button class="btn btn-primary" onclick={() => (confirming = true)} data-testid="update-start">{t('admin.update.start')}</button>
      {/if}
      {#if status.enabled}
        <button class="btn btn-ghost" disabled={checking || active} onclick={() => void check()} data-testid="update-check">{t('admin.update.check')}</button>
      {/if}
    </div>
    {#if canUpdate}<p class="hint">{t('admin.update.hint')}</p>{/if}
  {/if}
</div>

{#if confirming && status?.latest}
  <StepUpDialog {me} title={t('admin.update.confirm', { version: status.latest })} run={start} onclose={() => (confirming = false)} />
{/if}

<style>
  .update {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .what {
    margin: 0;
    font-size: 14px;
  }
  .avail {
    margin: 0;
    font-size: 14px;
    font-weight: 600;
    color: var(--tm-accent-text);
  }
  .alert {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    margin: 0;
    padding: 10px 12px;
    border-radius: var(--tm-radius-sm);
    background: color-mix(in srgb, var(--tm-danger) 12%, transparent);
    font-size: 14px;
    font-weight: 500;
  }
  .alert :global(svg) {
    flex: none;
    margin-top: 2px;
    color: var(--tm-danger);
  }
  .facts {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin: 0;
  }
  dt {
    font-size: 12px;
    color: var(--tm-muted);
  }
  dd {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px;
    margin: 0 0 6px;
    font-size: 14px;
  }
  dd a {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 13px;
    color: var(--tm-accent-text);
  }
  .manual {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .mono {
    margin: 0;
    padding: 8px 10px;
    border-radius: var(--tm-radius-sm);
    background: var(--tm-surface-2, color-mix(in srgb, var(--tm-fg) 6%, transparent));
    font-family: var(--tm-mono);
    font-size: 13px;
    overflow-x: auto;
    user-select: all;
  }
  .run {
    padding: 10px 12px;
    border-radius: var(--tm-radius-sm);
    background: color-mix(in srgb, var(--tm-accent) 10%, transparent);
    font-size: 14px;
  }
  .run.bad {
    background: color-mix(in srgb, var(--tm-danger) 12%, transparent);
  }
  .run p {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
  }
  .run .msg {
    margin-top: 6px;
    font-size: 13px;
    color: var(--tm-muted);
  }
  .run :global(.spin) {
    animation: update-spin 1s linear infinite;
  }
  @keyframes update-spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .run :global(.spin) {
      animation: none;
    }
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .hint {
    margin: 0;
    font-size: 12px;
    color: var(--tm-faint);
  }
</style>
