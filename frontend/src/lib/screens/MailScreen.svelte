<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<script lang="ts">
  import TerminalView from '../components/mail/TerminalView.svelte';
  import { fade, fly } from 'svelte/transition';
  import { untrack } from 'svelte';
  import Search from '@lucide/svelte/icons/search';
  import Menu from '@lucide/svelte/icons/menu';
  import Command from '@lucide/svelte/icons/command';
  import Sun from '@lucide/svelte/icons/sun';
  import Moon from '@lucide/svelte/icons/moon';
  import WifiOff from '@lucide/svelte/icons/wifi-off';
  import X from '@lucide/svelte/icons/x';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import { app, prefs, search } from '../state';
  import { t } from '../i18n/index.svelte';
  import { phone } from '../phone.svelte';
  import Sidebar from '../components/Sidebar.svelte';
  import MessageList from '../components/mail/MessageList.svelte';
  import ReadingPane from '../components/mail/ReadingPane.svelte';
  import ChatWorkspace from '../components/chat/ChatWorkspace.svelte';
  import PaneSplitter from '../components/common/PaneSplitter.svelte';
  import HybridList from '../components/mail/HybridList.svelte';
  import Conversation from '../components/chat/Conversation.svelte';
  import OriginalMailDialog from '../components/chat/OriginalMailDialog.svelte';
  import ForwardDialog from '../components/chat/ForwardDialog.svelte';
  import ChatDialogs from '../components/chat/ChatDialogs.svelte';
  import Pin from '@lucide/svelte/icons/pin';
  import ViewSwitcher from '../components/ViewSwitcher.svelte';
  import SyncIndicator from '../components/SyncIndicator.svelte';
  import { desktopWindow } from '../native/window.svelte';

  // The field is the source of truth while it is used: the app never writes into it while it has the
  // focus (Android keyboards compose words in the field; a value set from outside meanwhile breaks the
  // input or closes the keyboard). searchText mirrors it for the clear button.
  let searchText = $state(app.search);
  let field = $state<HTMLInputElement>();
  let timer: ReturnType<typeof setTimeout> | null = null;
  function onSearchInput(e: Event) {
    searchText = (e.currentTarget as HTMLInputElement).value;
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      void app.setSearch(searchText.trim());
    }, 250);
  }
  function openAdvanced() {
    search.text = searchText.trim();
    search.mode = 'simple';
    app.navigate('search');
    if (search.text) void search.run();
  }
  function clearSearch() {
    if (timer) clearTimeout(timer);
    timer = null;
    searchText = '';
    if (field) field.value = '';
    void app.setSearch('');
  }
  // The search can also be changed elsewhere (terminal view "/", folder switch):
  // the field always shows the search that filters the list, so it can be
  // edited or cleared here. Not while a typed change is still pending, and
  // only when the active search changes: reacting to the field itself reset it
  // after the first typed letter (before its debounce timer was set), which
  // swallowed that letter.
  $effect(() => {
    const active = app.search;
    untrack(() => {
      if (!field || timer != null || document.activeElement === field || active === field.value.trim()) return;
      field.value = active;
      searchText = active;
    });
  });

  // Android: when the first results replace the list, the field lost the focus (the keyboard closed)
  // although nobody touched anything; reported on a phone, not reproducible in a desktop browser.
  // A blur without a touch or click shortly before and right after the list changed is undone.
  let lastPointer = 0;
  let lastListChange = 0;
  $effect(() => {
    void app.messages;
    void app.conversations;
    void app.serverHits;
    lastListChange = performance.now();
  });
  $effect(() => {
    const onPointer = () => (lastPointer = performance.now());
    window.addEventListener('pointerdown', onPointer, true);
    return () => window.removeEventListener('pointerdown', onPointer, true);
  });
  function onSearchBlur(e: FocusEvent) {
    const now = performance.now();
    if (e.relatedTarget || !searchText || now - lastPointer < 600 || now - lastListChange > 1500) return;
    requestAnimationFrame(() => {
      const a = document.activeElement;
      if (field && (!a || a === document.body) && field.isConnected) field.focus({ preventScroll: true });
    });
  }

  const hybrid = $derived(prefs.viewMode === 'hybrid');
  const hasSelection = $derived(hybrid ? app.selectedConversationId != null : app.selectedMessageId != null);
  const isDefault = $derived(app.folderDefaultView === prefs.viewMode);

  const scopeTitle = $derived.by(() => {
    const s = app.sel;
    if (s.kind === 'unified') return s.role === 'inbox' ? t('mail.folder.unifiedInbox') : s.role === 'flagged' ? t('mail.folder.flagged') : t('mail.folder.unread');
    if (s.kind === 'folder') return app.folderPath(s.folderId);
    if (s.kind === 'tag') return app.tag(s.tagId)?.path ?? '';
    if (s.kind === 'searchFolder') return app.searchFolder(s.searchFolderId)?.name ?? '';
    return '';
  });
  const scopeSub = $derived.by(() => {
    const s = app.sel;
    if (s.kind === 'folder') return app.account(s.accountId)?.displayName ?? '';
    if (s.kind === 'tag') return t('organize.tags.label');
    if (s.kind === 'searchFolder') return t('organize.searchFolder.label');
    return t('mail.sidebar.allAccounts');
  });

  function toggleTheme() {
    prefs.theme = prefs.effectiveTheme === 'dark' ? 'light' : 'dark';
    prefs.save();
  }
</script>

{#if prefs.viewMode === 'chat'}
<ChatWorkspace />
{:else}
<div class="mail">
  <div class="sidebar-inline" style:--dragged={prefs.paneWidth('sidebar')}>
    <Sidebar />
    <PaneSplitter pane="sidebar" label={t('mail.pane.resizeSidebar')} min={180} max={480} room={610} />
  </div>
  {#if app.sidebarOpen}
    <div class="drawer-backdrop" transition:fade={{ duration: 120 }} onclick={() => (app.sidebarOpen = false)} role="presentation"></div>
    <div class="drawer" transition:fly={{ x: -280, duration: 180 }}><Sidebar /></div>
  {/if}

  <div class="main" class:reading={hasSelection}>
    <header class="topbar">
      <button class="icon-btn menu" aria-label={t('mail.sidebar.open')} aria-expanded={app.sidebarOpen} onclick={() => (app.sidebarOpen = !app.sidebarOpen)}><Menu size={19} /></button>
      <div class="search" role="search">
        <Search size={16} aria-hidden="true" />
        <input
          type="search"
          bind:this={field}
          oninput={onSearchInput}
          onblur={onSearchBlur}
          enterkeyhint="search"
          onkeydown={(e) => {
            if (e.key === 'Escape') {
              clearSearch();
              (e.currentTarget as HTMLInputElement).blur();
            }
          }}
          placeholder={t('search.bar.placeholderMail')}
          aria-label={t('search.bar.label')}
          data-search
        />
        <button class="clear" aria-label={t('search.bar.advanced')} title={t('search.bar.advanced')} onclick={openAdvanced}><SlidersHorizontal size={14} /></button>
        <!-- Both stay in the DOM (only hidden): nothing next to the field is inserted or removed while typing. -->
        <button class="clear" hidden={!searchText} aria-label={t('search.bar.clear')} onclick={clearSearch}><X size={14} /></button>
        <button class="kbd palette-hint" hidden={!!searchText} onclick={() => (app.paletteOpen = true)} title={t('common.palette.title')}>Ctrl K</button>
      </div>
      <div class="grow"></div>
      {#if app.connection !== 'online'}
        <span class="conn" role="status"><WifiOff size={15} /> {t(`common.conn.${app.connection}`)}</span>
      {/if}
      {#if !desktopWindow.custom}<SyncIndicator compact={phone.current} />{/if}
      <ViewSwitcher />
      <button
        class="icon-btn hide-xs"
        aria-pressed={isDefault}
        aria-label={isDefault ? t('mail.view.unsetDefault') : t('mail.view.setDefault', { view: t(`mail.view.${prefs.viewMode}`) })}
        title={isDefault ? t('mail.view.unsetDefault') : t('mail.view.setDefault', { view: t(`mail.view.${prefs.viewMode}`) })}
        onclick={() => app.setFolderDefaultView(!isDefault)}><Pin size={15} /></button
      >
      <button class="icon-btn hide-xs" aria-label={t('common.palette.title')} title={t('common.palette.title') + ' (Ctrl+K)'} onclick={() => (app.paletteOpen = true)}><Command size={17} /></button>
      <button class="icon-btn" aria-label={t('settings.theme')} title={t('settings.theme')} onclick={toggleTheme}>
        {#if prefs.effectiveTheme === 'dark'}<Sun size={17} />{:else}<Moon size={17} />{/if}
      </button>
    </header>

    <div class="panes" class:has-selection={hasSelection} data-mode={prefs.viewMode} style:--list-w={prefs.paneWidth(hybrid ? 'hybrid' : 'list')}>
      {#if prefs.viewMode === 'terminal' && !phone.current}
        <TerminalView />
      {:else if hybrid}
        <div class="pane-list"><HybridList title={scopeTitle} subtitle={scopeSub} /><PaneSplitter pane="hybrid" label={t('mail.pane.resizeList')} min={280} room={300} /></div>
        <div class="pane-detail"><Conversation hybrid /></div>
      {:else}
        <div class="pane-list"><MessageList /><PaneSplitter pane="list" label={t('mail.pane.resizeList')} min={300} room={300} /></div>
        <div class="pane-detail"><ReadingPane /></div>
      {/if}
    </div>
  </div>
</div>
{#if hybrid}
  {#if app.originalMessage}
    <OriginalMailDialog message={app.originalMessage} />
  {/if}
  <ChatDialogs />
  {#if app.forwarding}
    <ForwardDialog item={app.forwarding} />
  {/if}
{/if}
{/if}


<style>
  .search > button[hidden] {
    display: none;
  }
  .mail {
    display: flex;
    flex: 1;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
  }
  .sidebar-inline {
    position: relative;
    display: flex;
    flex: none;
    /* Activity bar, list and mail keep their room when the window gets smaller. */
    --tm-sidebar-w: min(var(--dragged, 264px), calc(100vw - 680px));
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .topbar {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 54px;
    padding: 0 12px;
    border-bottom: 1px solid var(--tm-line);
    background: var(--tm-surface);
    flex: none;
  }
  .menu {
    display: none;
  }
  .search {
    display: flex;
    align-items: center;
    gap: 8px;
    flex: 0 1 520px;
    min-width: 0;
    height: 36px;
    padding: 0 6px 0 12px;
    border-radius: 10px;
    background: var(--tm-surface-2);
    border: 1px solid transparent;
    color: var(--tm-muted);
    transition:
      border-color var(--tm-dur),
      background var(--tm-dur);
  }
  .search:focus-within {
    border-color: var(--tm-accent);
    background: var(--tm-surface);
  }
  .search input {
    flex: 1;
    min-width: 0;
    border: none;
    background: transparent;
    color: var(--tm-fg);
    font: inherit;
    outline: none;
  }
  .search input::-webkit-search-cancel-button {
    display: none;
  }
  .clear {
    display: inline-flex;
    border: none;
    background: transparent;
    color: var(--tm-muted);
    padding: 4px;
    border-radius: 6px;
  }
  .palette-hint {
    cursor: pointer;
  }
  .grow {
    flex: 1;
  }
  .conn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--tm-warn);
  }
  .panes {
    flex: 1;
    min-height: 0;
    display: grid;
    /* A dragged width shrinks again when the window leaves no room for it. */
    grid-template-columns: minmax(300px, var(--list-w, 400px)) minmax(300px, 1fr);
    grid-template-rows: minmax(0, 1fr);
  }
  /* The terminal view is a single child (list and reader live inside it) and takes the whole width. */
  .panes[data-mode='terminal'] {
    grid-template-columns: minmax(0, 1fr);
  }
  .panes[data-mode='hybrid'] {
    grid-template-columns: minmax(280px, var(--list-w, 340px)) minmax(300px, 1fr);
  }
  .pane-list,
  .pane-detail {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  .pane-list > :global(*),
  .pane-detail > :global(*) {
    flex: 1;
  }
  .pane-list {
    position: relative;
    border-right: 1px solid var(--tm-line);
  }
  .drawer-backdrop {
    position: fixed;
    inset: 0;
    z-index: 40;
    background: rgb(10 14 22 / 0.4);
  }
  .drawer {
    position: fixed;
    top: 0;
    bottom: 0;
    left: 0;
    z-index: 41;
    display: flex;
    /* Keep the content clear of the status bar and the navigation buttons (the panel colour runs behind them). */
    padding: var(--tm-safe-top) 0 var(--tm-safe-bottom) var(--tm-safe-left);
    box-sizing: border-box;
    background: var(--tm-sidebar);
    box-shadow: var(--tm-shadow-lg);
  }

  @media (max-width: 1023px) {
    .sidebar-inline {
      display: none;
    }
    .menu {
      display: inline-flex;
    }
  }
  @media (max-width: 899px) {
    .panes,
    .panes[data-mode='hybrid'] {
      grid-template-columns: 1fr;
    }
    .pane-list {
      border-right: none;
    }
    .pane-list > :global(.splitter) {
      display: none;
    }
    .panes.has-selection .pane-list,
    .panes:not(.has-selection) .pane-detail {
      display: none;
    }
  }
  @media (max-width: 639px), (pointer: coarse) and (max-height: 500px) {
    .hide-xs {
      display: none;
    }
    .topbar {
      padding: 0 8px;
      gap: 4px;
    }
    .palette-hint {
      display: none;
    }
    .search {
      flex: 1 1 auto;
      min-width: 112px;
      height: 44px;
      padding: 0 4px 0 10px;
    }
    .grow {
      display: none;
    }
    /* Reading a mail or a conversation (hybrid): its own bar has "back"; the search bar would only take room. */
    .main.reading .topbar {
      display: none;
    }
  }
</style>
