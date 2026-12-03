// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { useSyncExternalStore } from 'react';

/** Below Tailwind's `sm` breakpoint (40rem). */
const PHONE_QUERY = '(max-width: 39.99rem)';

function subscribe(onChange: () => void) {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => {};
  const query = window.matchMedia(PHONE_QUERY);
  query.addEventListener?.('change', onChange);
  return () => query.removeEventListener?.('change', onChange);
}

function read() {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia(PHONE_QUERY).matches
  );
}

/**
 * True below the `sm` breakpoint. Read synchronously on the first render, so
 * a phone never paints the wide layout first. Lists that change shape on a
 * phone render only the layout in use.
 */
export function usePhone(): boolean {
  return useSyncExternalStore(subscribe, read, () => false);
}
