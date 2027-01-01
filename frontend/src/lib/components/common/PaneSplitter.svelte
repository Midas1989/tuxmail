<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->
<!--
  Drag handle on the edge of a pane. It sits inside the pane (position: relative)
  and covers its border. Mouse, touch and pen drag it, the arrow keys move it,
  a double click or Home restores the default width. Widths are per device (prefs).
-->
<script lang="ts">
  import { prefs, type PaneName } from '../../state/prefs.svelte';

  let {
    pane,
    label,
    min,
    max = Infinity,
    room,
    side = 'right',
  }: {
    pane: PaneName;
    label: string;
    min: number;
    max?: number;
    /** Width the neighbours keep: the pane never takes more than its container minus this. */
    room: number;
    /** Edge of the pane that carries the handle. */
    side?: 'left' | 'right';
  } = $props();

  let el = $state<HTMLElement>();
  let dragging = $state(false);
  let width = $state(0);

  const box = () => el!.parentElement!;
  const limit = () => Math.max(min, Math.min(max, (box().parentElement?.clientWidth ?? Infinity) - room));
  const measure = () => (width = Math.round(box().getBoundingClientRect().width));

  function set(w: number) {
    width = Math.round(Math.min(Math.max(w, min), limit()));
    prefs.paneWidths[pane] = width;
  }
  function reset() {
    delete prefs.paneWidths[pane];
    prefs.save(false);
    requestAnimationFrame(() => el && measure());
  }

  function onpointerdown(e: PointerEvent) {
    if (e.button !== 0) return;
    e.preventDefault();
    const startX = e.clientX;
    const startWidth = measure();
    const dir = side === 'right' ? 1 : -1;
    let moved = false;
    dragging = true;
    el!.setPointerCapture(e.pointerId); // also over the mail frame
    const move = (ev: PointerEvent) => {
      if (!moved && Math.abs(ev.clientX - startX) < 2) return;
      moved = true;
      set(startWidth + dir * (ev.clientX - startX));
    };
    const ac = new AbortController();
    const end = () => {
      ac.abort();
      dragging = false;
      if (moved) prefs.save(false);
    };
    el!.addEventListener('pointermove', move, { signal: ac.signal });
    for (const type of ['pointerup', 'pointercancel', 'lostpointercapture']) el!.addEventListener(type, end, { signal: ac.signal });
  }

  function onkeydown(e: KeyboardEvent) {
    const dir = side === 'right' ? 1 : -1;
    if (e.key === 'ArrowLeft') set(measure() - 16 * dir);
    else if (e.key === 'ArrowRight') set(measure() + 16 * dir);
    else if (e.key === 'Home') return e.preventDefault(), reset();
    else return;
    e.preventDefault();
    e.stopPropagation();
    prefs.save(false);
  }

  $effect(() => void measure());
</script>

<!-- A focusable separator is a widget (ARIA "window splitter"). -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  bind:this={el}
  class="splitter"
  class:left={side === 'left'}
  class:dragging
  role="separator"
  aria-orientation="vertical"
  aria-label={label}
  aria-valuenow={width}
  aria-valuemin={min}
  title={label}
  tabindex="0"
  {onpointerdown}
  {onkeydown}
  onfocus={measure}
  ondblclick={reset}
></div>

<style>
  .splitter {
    position: absolute;
    top: 0;
    bottom: 0;
    right: -4px;
    width: 8px;
    z-index: 6;
    cursor: col-resize;
    touch-action: none;
    outline: none;
  }
  .splitter.left {
    right: auto;
    left: -4px;
  }
  .splitter::after {
    content: '';
    position: absolute;
    inset: 0 3px;
    background: var(--tm-accent);
    opacity: 0;
    transition: opacity var(--tm-dur);
  }
  .splitter:hover::after,
  .splitter:focus-visible::after,
  .splitter.dragging::after {
    opacity: 1;
  }
</style>
