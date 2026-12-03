// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

/*
 * The services this browser opened last, newest first, for the command
 * palette. Kept in localStorage and never sent anywhere. Storage that is
 * blocked, full or holds something else is treated as empty.
 */

export const recentServicesKey = 'scanopsis.recentServices';
const KEEP = 5;

/** The remembered service IDs, newest first; [] when none can be read. */
export function readRecentServices(): number[] {
  try {
    const raw = localStorage.getItem(recentServicesKey);
    if (raw === null) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((v): v is number => Number.isSafeInteger(v) && v > 0).slice(0, KEEP);
  } catch {
    return [];
  }
}

/** Moves a service to the front, drops its older entry and keeps five. */
export function recordRecentService(id: number): void {
  try {
    const next = [id, ...readRecentServices().filter((v) => v !== id)].slice(0, KEEP);
    localStorage.setItem(recentServicesKey, JSON.stringify(next));
  } catch {
    // Blocked storage only means the palette has no history.
  }
}

/** Forgets the history, for a session that ended on a browser others may share. */
export function forgetRecentServices(): void {
  try {
    localStorage.removeItem(recentServicesKey);
  } catch {
    // Blocked storage holds nothing to forget.
  }
}
