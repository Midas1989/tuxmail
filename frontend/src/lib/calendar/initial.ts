// SPDX-License-Identifier: AGPL-3.0-or-later
// What the calendar shows when it opens: shared by the screen and the
// background prefetch, so both ask for the same range.
import { rangeOf, viewDays, type CalendarView, type DayKey } from './datemath';

export type CalendarMode = CalendarView | 'tasks';
export const CALENDAR_MODES: CalendarMode[] = ['day', 'workweek', 'week', 'month', 'agenda', 'tasks'];
export const CALENDAR_VIEW_STORE = 'tuxmail.calendar.view';

export function isNarrow(): boolean {
  return typeof matchMedia !== 'undefined' && matchMedia('(max-width: 639px), (pointer: coarse) and (max-height: 500px)').matches;
}

export function initialCalendarMode(narrow = isNarrow()): CalendarMode {
  try {
    const v = localStorage.getItem(CALENDAR_VIEW_STORE) as CalendarMode | null;
    if (v && CALENDAR_MODES.includes(v)) return v;
  } catch {
    /* private mode */
  }
  return narrow ? 'agenda' : 'week';
}

/** Phones show three days instead of seven narrow columns; the stored choice stays "week". */
export function calendarView(mode: CalendarMode, onPhone: boolean): CalendarView {
  return mode === 'tasks' ? 'week' : onPhone && (mode === 'week' || mode === 'workweek') ? 'threeday' : mode;
}

/** Cache key for the events of the shown days. */
export function eventsKey(days: DayKey[], tz: string): string {
  const r = rangeOf(days, tz);
  return `events:${r.from.toISOString()}:${r.to.toISOString()}`;
}

export function initialCalendarDays(anchor: DayKey, weekStart: number, onPhone: boolean): DayKey[] {
  return viewDays(calendarView(initialCalendarMode(), onPhone), anchor, weekStart);
}
