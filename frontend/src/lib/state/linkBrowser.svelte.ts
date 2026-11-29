// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Optional browser for links (desktop app only). The Go core (internal/app/
// linkbrowser.go) stores the program the user picked in a native dialog; this
// store caches that choice and routes openExternal (platform.ts) through the
// binding only while a browser is set. Without one nothing changes: links open
// in the system default browser.

import type { Api } from '../api/api';
import type { LinkBrowserInfo } from '../types';
import { isWails, setCustomLinkOpener } from '../platform';

const NONE: LinkBrowserInfo = { supported: false, path: '', name: '' };

export class LinkBrowser {
  info = $state<LinkBrowserInfo>(NONE);
  busy = $state(false);
  private api: Api | undefined;

  /** Desktop: reads the setting once at start. */
  async start(api: Api, desktop: boolean = isWails()): Promise<void> {
    this.api = api;
    if (!desktop) return;
    try {
      this.set(await api.linkBrowser());
    } catch {
      this.set(NONE);
    }
  }

  use(api: Api): void {
    this.api = api;
  }

  async refresh(): Promise<void> {
    if (!this.api) return;
    try {
      this.set(await this.api.linkBrowser());
    } catch {
      this.set(NONE);
    }
  }

  async choose(): Promise<void> {
    if (!this.api || this.busy) return;
    this.busy = true;
    try {
      this.set(await this.api.chooseLinkBrowser());
    } finally {
      this.busy = false;
    }
  }

  async reset(): Promise<void> {
    if (!this.api || this.busy) return;
    this.busy = true;
    try {
      await this.api.resetLinkBrowser();
      this.set({ ...this.info, path: '', name: '' });
    } finally {
      this.busy = false;
    }
  }

  private set(info: LinkBrowserInfo): void {
    this.info = info;
    const api = this.api;
    if (info.supported && info.path && api) {
      setCustomLinkOpener(async (url) => (await api.openLink(url)) === 'custom');
    } else {
      setCustomLinkOpener(null);
    }
  }
}

export const linkBrowser = new LinkBrowser();
