<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!-- "Neuer Ordner": name of a new mail folder, at the top level of an account or inside a folder. -->
<script lang="ts">
  import { app } from '../../state';
  import { t } from '../../i18n/index.svelte';
  import Modal from '../common/Modal.svelte';
  import type { Folder } from '../../types';

  interface Props {
    accountId: number;
    /** The folder it is created in; none: top level. */
    parent?: Folder;
    onclose: () => void;
    oncreated?: (f: Folder) => void;
  }
  let { accountId, parent, onclose, oncreated }: Props = $props();

  let name = $state('');
  let busy = $state(false);

  async function submit() {
    if (!name.trim() || busy) return;
    busy = true;
    const f = await app.createFolder(accountId, name, parent?.id);
    busy = false;
    if (f) {
      oncreated?.(f);
      onclose();
    }
  }
</script>

<Modal title={parent ? t('mail.folder.newSubfolderTitle', { folder: parent.name }) : t('mail.folder.newTitle')} {onclose} width="400px">
  <form
    class="form"
    onsubmit={(e) => {
      e.preventDefault();
      void submit();
    }}
  >
    <p class="hint">{t('mail.folder.newHint', { account: app.account(accountId)?.displayName ?? '' })}</p>
    <label><span class="label">{t('mail.folder.name')}</span><input class="input" bind:value={name} maxlength="200" data-autofocus required data-testid="new-folder-name" /></label>
    <button type="submit" hidden aria-hidden="true"></button>
  </form>
  {#snippet footer()}
    <span class="sp"></span>
    <button class="btn" onclick={onclose}>{t('common.action.cancel')}</button>
    <button class="btn btn-primary" disabled={busy || !name.trim()} onclick={submit} data-testid="new-folder-create">{t('mail.folder.create')}</button>
  {/snippet}
</Modal>

<style>
  .form {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .hint {
    margin: 0;
    color: var(--tm-muted);
    font-size: 13px;
  }
  .sp {
    flex: 1;
  }
</style>
