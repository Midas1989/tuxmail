<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Checkbox lists of the calendars (name, colour, read-only mark) and address
  books found on a CalDAV/CardDAV server. The caller owns the state: the
  `enabled` flags of the collections are edited in place.
-->
<script lang="ts">
  import { t } from '../../i18n/index.svelte';
  import type { DavCollection, DavCollections } from '../../types';

  interface Props {
    collections: DavCollections;
    disabled?: boolean;
  }
  let { collections, disabled = false }: Props = $props();
</script>

{#snippet group(title: string, list: DavCollection[], color: boolean)}
  <fieldset class="grp">
    <legend>{title}</legend>
    {#each list as c (c.url)}
      <label class="row">
        <input type="checkbox" bind:checked={c.enabled} {disabled} aria-label={t('settings.davCollections.pick', { name: c.name })} />
        {#if color}<span class="dot" style:background={c.color || 'var(--tm-muted)'} aria-hidden="true"></span>{/if}
        <span class="nm">{c.name}</span>
        {#if c.readOnly}<span class="ro">{t('settings.davCollections.readOnly')}</span>{/if}
      </label>
    {:else}
      <p class="none">{t('settings.davCollections.none')}</p>
    {/each}
  </fieldset>
{/snippet}

<div class="picker">
  {@render group(t('settings.davCollections.calendars'), collections.calendars, true)}
  {@render group(t('settings.davCollections.addressBooks'), collections.addressBooks, false)}
</div>

<style>
  .picker {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .grp {
    margin: 0;
    padding: 8px 12px;
    border: 1px solid var(--tm-line);
    border-radius: var(--tm-radius);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  legend {
    padding: 0 6px;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--tm-muted);
  }
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 3px 0;
  }
  .dot {
    width: 12px;
    height: 12px;
    border-radius: 50%;
    flex: none;
  }
  .nm {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .ro {
    font-size: 11.5px;
    color: var(--tm-muted);
  }
  .none {
    margin: 0;
    font-size: 12.5px;
    color: var(--tm-muted);
  }
</style>
