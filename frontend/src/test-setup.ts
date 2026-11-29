// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Vitest setup: the app loads the language files as lazy chunks before mounting
// (main.ts); tests get the built-in languages loaded up front instead, English active.
import { i18n } from './lib/i18n/index.svelte';

await Promise.all([i18n.load('en'), i18n.load('de')]);
i18n.locale = 'en';
