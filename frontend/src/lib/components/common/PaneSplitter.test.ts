// SPDX-License-Identifier: AGPL-3.0-or-later
// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushSync } from 'svelte';
import { cleanup, render } from '../security/mountUtil';
import { prefs } from '../../state/prefs.svelte';
import PaneSplitter from './PaneSplitter.svelte';

const stored = () => JSON.parse(localStorage.getItem('tuxmail.prefs.v2') ?? '{}').paneWidths;

function setup(side: 'left' | 'right' = 'right') {
  const root = render(PaneSplitter, { pane: 'list', label: 'Resize', min: 240, room: 300, side });
  // The pane is 400 px wide, its container 1000 px.
  root.getBoundingClientRect = () => ({ width: prefs.paneWidths.list ?? 400 }) as DOMRect;
  Object.defineProperty(document.body, 'clientWidth', { value: 1000, configurable: true });
  return root.querySelector<HTMLElement>('[role="separator"]')!;
}
const pointer = (el: HTMLElement, type: string, x: number) => {
  el.dispatchEvent(new MouseEvent(type, { clientX: x, button: 0, bubbles: true, cancelable: true }));
  flushSync();
};
const key = (el: HTMLElement, k: string) => {
  el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
  flushSync();
};

beforeEach(() => {
  Element.prototype.setPointerCapture = vi.fn();
  prefs.paneWidths = {};
});
afterEach(cleanup);

describe('PaneSplitter', () => {
  it('drags within the limits and stores the width', () => {
    const el = setup();
    pointer(el, 'pointerdown', 400);
    pointer(el, 'pointermove', 460);
    expect(prefs.paneWidths.list).toBe(460);
    pointer(el, 'pointermove', 0);
    expect(prefs.paneWidths.list).toBe(240);
    pointer(el, 'pointermove', 2000);
    expect(prefs.paneWidths.list).toBe(700); // the neighbour keeps 300 px
    pointer(el, 'pointerup', 2000);
    expect(stored()).toEqual({ list: 700 });
    pointer(el, 'pointermove', 500);
    expect(prefs.paneWidths.list).toBe(700);
  });

  it('a click without a move keeps the default width', () => {
    const el = setup();
    pointer(el, 'pointerdown', 400);
    pointer(el, 'pointerup', 400);
    expect(prefs.paneWidths.list).toBeUndefined();
  });

  it('a handle on the left edge grows to the left', () => {
    const el = setup('left');
    pointer(el, 'pointerdown', 600);
    pointer(el, 'pointermove', 550);
    expect(prefs.paneWidths.list).toBe(450);
  });

  it('arrow keys move it, Home and double click restore the default', () => {
    const el = setup();
    key(el, 'ArrowRight');
    expect(prefs.paneWidths.list).toBe(416);
    key(el, 'Home');
    expect(prefs.paneWidths.list).toBeUndefined();
    key(el, 'ArrowLeft');
    expect(prefs.paneWidths.list).toBe(384);
    el.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
    expect(stored()).toEqual({});
  });
});
