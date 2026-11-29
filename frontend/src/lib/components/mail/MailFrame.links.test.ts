// SPDX-License-Identifier: AGPL-3.0-or-later
// @vitest-environment jsdom
//
// Links in a mail: a plain click opens them in the default browser (the
// sandboxed frame cannot open windows itself); with the security option only
// Ctrl/Cmd+click does.
import { describe, expect, it, vi } from 'vitest';
import { handleMailLinkClick, type LinkClickDeps } from './MailFrame.svelte';

function click(html: string, init: MouseEventInit & { type?: string } = {}, needModifier = false) {
  document.body.innerHTML = html;
  const target = document.querySelector('[data-t]') ?? document.querySelector('a')!;
  const deps: LinkClickDeps = { needModifier, open: vi.fn(), compose: vi.fn(), hint: vi.fn() };
  const e = new MouseEvent(init.type ?? 'click', { bubbles: true, cancelable: true, ...init });
  Object.defineProperty(e, 'target', { value: target });
  const handled = handleMailLinkClick(e, deps);
  return { deps, handled, prevented: e.defaultPrevented };
}

describe('mail links', () => {
  it('a plain click opens an https link in the browser', () => {
    const r = click('<a href="https://example.org/x"><span data-t>Text</span></a>');
    expect(r.handled && r.prevented).toBe(true);
    expect(r.deps.open).toHaveBeenCalledWith('https://example.org/x');
  });
  it('mailto opens a new mail', () => {
    const r = click('<a href="mailto:anna@example.org?subject=Hallo%20du">Anna</a>');
    expect(r.deps.compose).toHaveBeenCalledWith('anna@example.org', 'Hallo du');
    expect(r.deps.open).not.toHaveBeenCalled();
  });
  it('other schemes are blocked, anchors inside the mail are left alone', () => {
    expect(click('<a href="javascript:alert(1)">x</a>').deps.open).not.toHaveBeenCalled();
    expect(click('<a href="#teil2">x</a>').handled).toBe(false);
    expect(click('<p data-t>kein Link</p>').handled).toBe(false);
  });
  it('security option: plain click only hints, Ctrl/Cmd+click and middle click open', () => {
    const plain = click('<a href="https://example.org">x</a>', {}, true);
    expect(plain.deps.open).not.toHaveBeenCalled();
    expect(plain.deps.hint).toHaveBeenCalled();
    expect(click('<a href="https://example.org">x</a>', { ctrlKey: true }, true).deps.open).toHaveBeenCalled();
    expect(click('<a href="https://example.org">x</a>', { metaKey: true }, true).deps.open).toHaveBeenCalled();
    expect(click('<a href="https://example.org">x</a>', { type: 'auxclick', button: 1 }, true).deps.open).toHaveBeenCalled();
  });
});
