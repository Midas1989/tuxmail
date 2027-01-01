<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Chat mode: activity bar | chat list | conversation (| info panel).
  No folders, no mail toolbar. On phones: list -> full-screen chat with back button.
-->
<script lang="ts">
  import { app, prefs } from '../../state';
  import { t } from '../../i18n/index.svelte';
  import PaneSplitter from '../common/PaneSplitter.svelte';
  import ChatList from './ChatList.svelte';
  import Conversation from './Conversation.svelte';
  import InfoPanel from './InfoPanel.svelte';
  import OriginalMailDialog from './OriginalMailDialog.svelte';
  import ForwardDialog from './ForwardDialog.svelte';
  import ChatDialogs from './ChatDialogs.svelte';
</script>

<div class="ws" class:has-selection={app.selectedConversationId != null} class:info={app.infoOpen && app.conversation} style:--list-w={prefs.paneWidth('chat')} style:--info-w={prefs.paneWidth('info')}>
  <div class="list"><ChatList /><PaneSplitter pane="chat" label={t('mail.pane.resizeList')} min={260} room={app.infoOpen && app.conversation ? 620 : 340} /></div>
  <div class="conv"><Conversation /></div>
  {#if app.infoOpen && app.conversation}
    <div class="side"><InfoPanel /><PaneSplitter pane="info" side="left" label={t('mail.pane.resizeInfo')} min={260} max={600} room={620} /></div>
  {/if}
</div>

{#if app.originalMessage}
  <OriginalMailDialog message={app.originalMessage} />
{/if}
<ChatDialogs />
{#if app.forwarding}
  <ForwardDialog item={app.forwarding} />
{/if}

<style>
  .ws {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: grid;
    grid-template-columns: minmax(260px, var(--list-w, 380px)) minmax(340px, 1fr);
    grid-template-rows: minmax(0, 1fr);
    overflow: hidden;
  }
  .ws.info {
    grid-template-columns: minmax(260px, var(--list-w, 380px)) minmax(340px, 1fr) minmax(260px, var(--info-w, 340px));
  }
  .list,
  .conv,
  .side {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  .list > :global(*),
  .conv > :global(*),
  .side > :global(*) {
    flex: 1;
  }
  .list,
  .side {
    position: relative;
  }
  .list {
    border-right: 1px solid var(--tm-line);
  }
  @media (max-width: 1199px) {
    .ws.info {
      grid-template-columns: minmax(260px, var(--list-w, 340px)) minmax(340px, 1fr);
    }
    .side {
      position: fixed;
      top: 0;
      right: 0;
      bottom: 0;
      z-index: 40;
      width: min(360px, 100vw);
      padding: var(--tm-safe-top) var(--tm-safe-right) var(--tm-safe-bottom) 0;
      box-sizing: border-box;
      background: var(--tm-bg);
      box-shadow: var(--tm-shadow-lg);
    }
    .side > :global(.splitter) {
      display: none;
    }
  }
  @media (max-width: 899px) {
    .ws,
    .ws.info {
      grid-template-columns: 1fr;
    }
    .list {
      border-right: none;
    }
    .list > :global(.splitter) {
      display: none;
    }
    .ws.has-selection .list,
    .ws:not(.has-selection) .conv {
      display: none;
    }
  }
  @media (max-width: 639px), (pointer: coarse) and (max-height: 500px) {
    .side {
      width: 100vw;
      bottom: 60px;
    }
  }
</style>
