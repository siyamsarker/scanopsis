// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

interface ApertureMarkProps {
  /** Rendered width and height in pixels. */
  size?: number;
  className?: string;
}

/**
 * The Scanopsis mark, the synopsis lens: an open ring with three summary lines
 * inside and a focus dot in its opening, many findings reduced to one clear
 * report. Single weight, drawn in currentColor so it follows the surrounding
 * text or brand colour.
 * It is decorative; the wordmark or heading beside it carries the name.
 */
export function ApertureMark({ size = 24, className }: ApertureMarkProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      aria-hidden="true"
      focusable="false"
      className={className}
    >
      <path d="M18.93 8A8 8 0 1 1 12 4" />
      <path d="M8.5 9.5H13.5M8.5 12.5H15.5M8.5 15.5H12" />
      <circle cx="16.2" cy="4.9" r="1.5" fill="currentColor" stroke="none" />
    </svg>
  );
}

/** The mark followed by the lowercase wordmark. */
export function Wordmark({ size = 24, className = '' }: ApertureMarkProps) {
  return (
    <span className={`inline-flex items-center gap-2 ${className}`}>
      <ApertureMark size={size} className="shrink-0 text-brand" />
      <span className="font-semibold tracking-tight text-text">scanopsis</span>
    </span>
  );
}
