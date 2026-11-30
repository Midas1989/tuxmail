<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<script lang="ts">
  import { connection, needsOnline, needsOnlineToMove } from '../../state/connection.svelte';
  import { t as tOffline } from '../../i18n/index.svelte';
  const notOffline = () => tOffline('connection.notAvailableOffline');
  import TeamPanel from '../team/TeamPanel.svelte';
  import { team } from '../../state';
  import Reply from '@lucide/svelte/icons/reply';
  import ReplyAll from '@lucide/svelte/icons/reply-all';
  import Forward from '@lucide/svelte/icons/forward';
  import Archive from '@lucide/svelte/icons/archive';
  import Trash from '@lucide/svelte/icons/trash';
  import Star from '@lucide/svelte/icons/star';
  import Mail from '@lucide/svelte/icons/mail';
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import MessagesSquare from '@lucide/svelte/icons/messages-square';
  import ImageOff from '@lucide/svelte/icons/image-off';
  import CloudOff from '@lucide/svelte/icons/cloud-off';
  import MailOpen from '@lucide/svelte/icons/mail-open';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import Tags from '@lucide/svelte/icons/tags';
  import FolderKanban from '@lucide/svelte/icons/folder-kanban';
  import TagChips from '../common/TagChips.svelte';
  import { app, comfort, prefs } from '../../state';
  import { CATEGORIES, type CategoryId } from '../../api/comfort';
  import { FLAG_FLAGGED, type Address } from '../../types';
  import { formatFullDate, formatListDate, t } from '../../i18n/index.svelte';
  import Avatar from '../common/Avatar.svelte';
  import AttachmentCard from '../common/AttachmentCard.svelte';
  import MailFrame from './MailFrame.svelte';
  import MoveMenu from './MoveMenu.svelte';
  import MessageInvitations from '../calendar/MessageInvitations.svelte';
  import MessageComfort from '../comfort/MessageComfort.svelte'; // spam, S/MIME, newsletter, e-invoice
  import ComfortToolbar from '../comfort/ComfortToolbar.svelte';
  import Ellipsis from '@lucide/svelte/icons/ellipsis';
  import { phone } from '../../phone.svelte';

  let allowRemote = $state(false);
  let showAllRecipients = $state(false);
  /** Phones: the rarely used actions are in a second row behind "⋯". */
  let moreActions = $state(false);
  /** HTML with remote images routed through the image proxy (after "Bilder laden"). */
  let remoteHtml = $state<string | null>(null);
  let remoteBusy = $state(false);

  $effect(() => {
    void app.message?.id;
    allowRemote = !!app.message?.remoteLoaded;
    remoteHtml = null;
    showAllRecipients = false;
    moreActions = false;
  });

  const m = $derived(app.message);
  const senderEmail = $derived(m?.from[0]?.email ?? '');

  async function loadRemote(always?: 'sender' | 'domain') {
    if (!m) return;
    const id = m.id;
    remoteBusy = true;
    try {
      if (always && senderEmail) {
        await app.api.allowRemoteContent(always, always === 'sender' ? senderEmail : (senderEmail.split('@')[1] ?? ''));
      }
      const r = await app.api.loadRemoteContent(id);
      if (app.message?.id === id) remoteHtml = r.html;
    } catch {
      // Without the proxy (e.g. older server) fall back to the CSP-only mode.
    } finally {
      remoteBusy = false;
      if (app.message?.id === id) allowRemote = true;
    }
  }
  const flagged = $derived(!!m?.flags.includes(FLAG_FLAGGED));
  const acc = $derived(m ? app.account(m.accountId) : undefined);

  function fmt(list: Address[]): string {
    return list.map((a) => (a.name ? `${a.name} <${a.email}>` : a.email)).join(', ');
  }
  const rcptCount = $derived(m ? m.to.length + m.cc.length : 0);
</script>

<section class="pane" aria-label={t('mail.reader.label')}>
  {#if m}
    <div class="toolbar" role="toolbar" aria-label={t('mail.reader.actions')}>
      <button class="icon-btn back" aria-label={t('common.action.back')} onclick={() => app.selectMessage(null)}><ArrowLeft size={18} /></button>
      <button class="btn btn-ghost" onclick={() => app.replyTo('reply')} title="R" aria-label={t('common.action.reply')}><Reply size={16} /> <span class="hide-sm">{t('common.action.reply')}</span></button>
      <button class="btn btn-ghost" onclick={() => app.replyTo('replyAll')} title="Shift+R" aria-label={t('common.action.replyAll')}><ReplyAll size={16} /> <span class="hide-sm">{t('common.action.replyAll')}</span></button>
      <button class="btn btn-ghost" onclick={() => app.replyTo('forward')} title="F" aria-label={t('common.action.forward')}><Forward size={16} /> <span class="hide-sm">{t('common.action.forward')}</span></button>
      <span class="sep"></span>
      <button use:needsOnlineToMove={notOffline} class="icon-btn" title={t('common.action.archive')} aria-label={t('common.action.archive')} onclick={() => app.moveToRole(m.id, 'archive')}><Archive size={17} /></button>
      <button use:needsOnlineToMove={notOffline} class="icon-btn" title={t('common.action.delete')} aria-label={t('common.action.delete')} onclick={() => app.moveToRole(m.id, 'trash')}><Trash size={17} /></button>
      <MoveMenu messageId={m.id} accountId={m.accountId} currentFolderIds={m.folderIds} />
      <button class="icon-btn more-btn" title={t('nav.more')} aria-label={t('nav.more')} aria-expanded={moreActions} onclick={() => (moreActions = !moreActions)} data-testid="reader-more"><Ellipsis size={18} /></button>
      <div class="secondary" class:open={moreActions} data-testid="reader-secondary">
      <button class="icon-btn" title={t('common.action.flag')} aria-label={t('common.action.flag')} aria-pressed={flagged} onclick={() => app.toggleFlag(m.id)}><Star size={17} class={flagged ? 'starred' : ''} /></button>
      <button class="icon-btn" title={t('common.action.markUnread')} aria-label={t('common.action.markUnread')} onclick={() => app.toggleRead(m.id)}><Mail size={17} /></button>
      <button use:needsOnline={notOffline} class="icon-btn" title={t('organize.tags.menu') + ' (T)'} aria-label={t('organize.tags.menu')} onclick={() => app.openTagPicker([{ kind: 'message', id: m.id }], m.tagIds ?? [])}><Tags size={17} /></button>
      <button use:needsOnline={notOffline} class="icon-btn" title={t('organize.project.menu')} aria-label={t('organize.project.menu')} onclick={() => app.openProjectPicker([{ kind: 'message', id: m.id }])}><FolderKanban size={17} /></button>
      <ComfortToolbar messageId={m.id} conversationId={m.conversationId} />
      {#if phone.current && comfort.insights[m.id]?.category && (comfort.settings?.categories.enabled ?? true)}
        <select
          class="input cat-select"
          aria-label={t('comfort.category.label')}
          value={comfort.insights[m.id]?.category}
          onchange={(e) => void comfort.changeCategory([m.id], (e.currentTarget as HTMLSelectElement).value as CategoryId)}
          data-testid="reader-category"
        >
          {#each CATEGORIES as c (c)}<option value={c}>{t(`comfort.category.${c}`)}</option>{/each}
        </select>
      {/if}
      <span class="grow"></span>
      <button class="btn btn-ghost conv" onclick={() => app.setViewMode('chat')} title={t('mail.view.showAsConversation') + ' (Ctrl+Shift+V)'}>
        <MessagesSquare size={16} /> <span class="hide-sm">{t('mail.view.showAsConversation')}</span>
      </button>
      </div>
    </div>
    {#if team.activeId != null}<TeamPanel messageId={m.id} />{/if}

    <div class="scroll">
      <header class="head">
        <h2 class="subject">{m.subject || t('mail.list.noSubject')}</h2>
        {#if m.tagIds?.length || m.projectIds?.length}
          <div class="org">
            <TagChips ids={m.tagIds} max={6} onclick={(id) => app.select({ kind: 'tag', tagId: id })} />
            {#each m.projectIds ?? [] as pid (pid)}
              {@const p = app.project(pid)}
              {#if p}<button class="proj" data-touch-compact style:--c={p.color} onclick={() => app.openProject(pid)}><FolderKanban size={11} aria-hidden="true" /> {p.name}</button>{/if}
            {/each}
          </div>
        {/if}
        <div class="sender">
          <Avatar name={m.from[0]?.name || m.from[0]?.email || '?'} seed={m.from[0]?.email} size={phone.current ? 32 : 40} />
          <div class="who">
            <div class="l1">
              <span class="name" title={m.from[0]?.email}>{m.from[0]?.name || m.from[0]?.email}</span>
              <span class="email">&lt;{m.from[0]?.email}&gt;</span>
            </div>
            <div class="l2">
              {#if phone.current}<time datetime={m.date} title={formatFullDate(m.date)}>{formatListDate(m.date)}</time> · {/if}
              {#if showAllRecipients || rcptCount <= 2}
                <span>{t('mail.reader.to')}: {fmt(m.to)}</span>
                {#if m.cc.length}<span> · {t('mail.reader.cc')}: {fmt(m.cc)}</span>{/if}
              {:else}
                <button class="linkish" onclick={() => (showAllRecipients = true)}>{t('mail.reader.toMany', { name: m.to[0]?.name || m.to[0]?.email || '', count: rcptCount - 1 })}</button>
              {/if}
            </div>
          </div>
          <div class="meta" class:hidden-phone={phone.current}>
            <time datetime={m.date}>{formatFullDate(m.date)}</time>
            {#if acc}<span class="acc"><span class="dot" style:background={acc.color}></span>{acc.displayName}</span>{/if}
          </div>
        </div>
      </header>

      {#if app.contentLoadingId === m.id}
        <div class="notice info" role="status" aria-live="polite" data-testid="content-loading">
          <LoaderCircle size={16} class="spin" aria-hidden="true" />
          <span>{t('mail.reader.contentLoading')}</span>
        </div>
      {:else if m.contentUnavailable}
        <div class="notice" role="status" data-testid="content-offline">
          <CloudOff size={16} aria-hidden="true" />
          <span><strong>{t('mail.reader.contentOffline')}</strong> – {t('mail.reader.contentOfflineHint')}</span>
          <button class="btn" disabled={connection.offline} onclick={() => app.reloadMessage()}>{t('mail.reader.retry')}</button>
        </div>
      {/if}

      {#if m.hasRemoteContent && !allowRemote}
        <div class="notice" role="note">
          <ImageOff size={16} aria-hidden="true" />
          <span>{t('mail.reader.remoteBlocked')}</span>
          <button class="btn" disabled={remoteBusy || connection.offline} onclick={() => loadRemote()}>{t('mail.reader.loadRemote')}</button>
          {#if senderEmail}
            <button class="btn btn-ghost" disabled={remoteBusy} onclick={() => loadRemote('sender')} title={senderEmail}>{t('mail.reader.loadRemoteSender')}</button>
            <button class="btn btn-ghost hide-sm" disabled={remoteBusy} onclick={() => loadRemote('domain')}>{t('mail.reader.loadRemoteDomain', { domain: senderEmail.split('@')[1] ?? '' })}</button>
          {/if}
        </div>
      {/if}

      {#key m.id}<MessageInvitations messageId={m.id} />{/key}
      <MessageComfort messageId={m.id} />

      {#if m.attachments.length}
        <div class="atts" aria-label={t('mail.reader.attachments', { count: m.attachments.length })}>
          {#each m.attachments as a (a.id)}
            <AttachmentCard attachment={a} compact={phone.current} />
          {/each}
        </div>
      {/if}

      {#if m.offlineHeadersOnly}
        <!-- Android app offline: only the header lines of this mail are on the device. -->
        <div class="notice" role="note" data-testid="headers-only">
          <CloudOff size={16} aria-hidden="true" />
          <span>{t('mail.reader.contentOnlyOnline')}</span>
        </div>
        {#if m.preview}<p class="preview-only">{m.preview}</p>{/if}
      {:else}
        <div class="body" class:html={!!m.html}>
          <MailFrame html={remoteHtml ?? m.html} text={m.text} {allowRemote} dark={prefs.effectiveTheme === 'dark'} title={t('mail.reader.bodyTitle', { subject: m.subject })} autoHeight={phone.current} maxHeight={200000} />
        </div>
      {/if}
    </div>
  {:else}
    <div class="empty">
      <MailOpen size={44} strokeWidth={1.2} aria-hidden="true" />
      <p class="e1">{t('mail.reader.empty')}</p>
      <p class="e2"><span class="kbd">J</span> / <span class="kbd">K</span> {t('mail.reader.emptyHint')}</p>
    </div>
  {/if}
</section>

<style>
  .preview-only {
    margin: 12px 20px;
    color: var(--tm-muted);
    font-size: 14px;
    line-height: 1.5;
  }
  .pane {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    background: var(--tm-surface);
  }
  .toolbar {
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 8px 12px;
    border-bottom: 1px solid var(--tm-line);
    min-height: 52px;
    box-sizing: border-box;
  }
  .toolbar .btn {
    height: 32px;
    padding: 0 10px;
  }
  .sep {
    width: 1px;
    height: 20px;
    background: var(--tm-line);
    margin: 0 6px;
  }
  .grow {
    flex: 1;
  }
  .conv {
    color: var(--tm-accent-text);
  }
  .back,
  .more-btn {
    display: none;
  }
  .secondary {
    display: contents;
  }
  :global(.starred) {
    color: #f59e0b;
    fill: #f59e0b;
  }
  .scroll {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .head {
    padding: 18px 24px 12px;
  }
  .subject {
    margin: 0 0 14px;
    font-size: 20px;
    font-weight: 650;
    letter-spacing: -0.015em;
    line-height: 1.3;
  }
  .sender {
    display: flex;
    gap: 12px;
    align-items: flex-start;
  }
  .who {
    flex: 1;
    min-width: 0;
  }
  .l1 {
    display: flex;
    gap: 6px;
    align-items: baseline;
    flex-wrap: wrap;
  }
  .name {
    font-weight: 600;
  }
  .email {
    font-size: 12.5px;
    color: var(--tm-muted);
  }
  .l2 {
    font-size: 12.5px;
    color: var(--tm-muted);
    margin-top: 2px;
  }
  .linkish {
    border: none;
    background: none;
    padding: 0;
    color: var(--tm-muted);
    font: inherit;
    text-decoration: underline dotted;
  }
  .meta {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 4px;
    font-size: 12px;
    color: var(--tm-muted);
    white-space: nowrap;
  }
  .acc {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 9px;
  }
  .notice {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 0 24px 10px;
    padding: 8px 8px 8px 12px;
    border-radius: 10px;
    background: color-mix(in srgb, var(--tm-warn) 12%, var(--tm-surface));
    color: var(--tm-fg);
    font-size: 13px;
  }
  .notice span {
    flex: 1;
  }
  .notice.info {
    background: color-mix(in srgb, var(--tm-accent) 10%, var(--tm-surface));
  }
  .notice :global(.spin) {
    animation: tm-spin 1s linear infinite;
  }
  @keyframes tm-spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .notice :global(.spin) {
      animation: none;
    }
  }
  .notice .btn {
    height: 28px;
  }
  .atts {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    padding: 0 24px 12px;
  }
  .body {
    flex: 1;
    min-height: 240px;
    margin: 0 12px 12px;
    border-top: 1px solid var(--tm-line);
  }
  .body.html {
    border: 1px solid var(--tm-line);
    border-radius: var(--tm-radius);
    overflow: hidden;
    background: #fff;
  }
  .empty {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    color: var(--tm-faint);
    text-align: center;
    padding: 24px;
  }
  .e1 {
    margin: 12px 0 4px;
    font-weight: 600;
    color: var(--tm-muted);
  }
  .e2 {
    margin: 0;
    font-size: 13px;
  }
  /* Labels only where the whole bar fits; icons never shrink. */
  @media (max-width: 1679px) {
    .hide-sm {
      display: none;
    }
  }
  .toolbar .icon-btn,
  .toolbar :global(.icon-btn) {
    flex-shrink: 0;
  }
  @media (max-width: 899px) {
    .back {
      display: inline-flex;
    }
    .head {
      padding: 14px 16px 10px;
    }
  }
  .org {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    margin: -4px 0 10px;
  }
  .proj {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 8px;
    border: 1px solid color-mix(in srgb, var(--c) 40%, transparent);
    border-radius: 6px;
    background: transparent;
    color: color-mix(in srgb, var(--c) 70%, var(--tm-fg));
    font: inherit;
    font-size: 11px;
    font-weight: 600;
    line-height: 16px;
    cursor: pointer;
  }

  /* Phones (also with a large system font): one row of the main actions, the rest behind "⋯";
     a compact header, so that the mail itself fills most of the screen. */
  @media (max-width: 639px), (pointer: coarse) and (max-height: 500px) {
    .toolbar {
      flex-wrap: wrap;
      row-gap: 2px;
      gap: 0;
      padding: 4px 6px;
      min-height: 0;
      justify-content: space-between;
    }
    .toolbar .btn {
      padding: 0 8px;
    }
    .more-btn {
      display: inline-flex;
    }
    .secondary {
      display: none;
    }
    .secondary.open {
      display: flex;
      flex: 1 1 100%;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      border-top: 1px solid var(--tm-line);
      padding-top: 2px;
    }
    .secondary .grow {
      display: none;
    }
    .cat-select {
      flex: 1 1 100%;
      width: 100%;
      margin: 2px 0 4px;
    }
    .sep {
      display: none;
    }
    .head {
      padding: 10px 14px 6px;
    }
    .subject {
      margin: 0 0 8px;
      font-size: 17px;
      line-height: 1.25;
    }
    .sender {
      gap: 8px;
      row-gap: 2px;
    }
    .email,
    .hidden-phone {
      display: none;
    }
    .l2 {
      margin-top: 0;
    }
    .l2 {
      white-space: nowrap;
      overflow: hidden;
      text-overflow: ellipsis;
    }
    .notice {
      margin: 0 12px 8px;
    }
    .atts {
      flex-wrap: nowrap;
      overflow-x: auto;
      padding: 0 12px 8px;
      gap: 6px;
      scrollbar-width: none;
    }
    .atts > :global(*) {
      flex: 0 0 auto;
      max-width: 75%;
    }
    /* The whole mail scrolls (header, then text), like other mail apps; the frame is as tall as the mail. */
    .scroll {
      overflow-y: auto;
      overscroll-behavior: contain;
    }
    .scroll > :global(*) {
      flex-shrink: 0;
    }
    .body {
      flex: none;
      min-height: 0;
      margin: 0 4px 4px;
    }
    .org {
      margin: -2px 0 8px;
    }
    .sender {
      flex-wrap: wrap;
    }
    .who {
      flex: 1 1 calc(100% - 60px);
    }
    .meta {
      flex: 1 1 100%;
      flex-direction: row;
      justify-content: space-between;
      flex-wrap: wrap;
      white-space: normal;
      font-size: 11.5px;
      padding-left: 40px;
    }
    .l1 {
      overflow-wrap: anywhere;
    }
  }
</style>
