// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

// @vitest-environment node
import { readFileSync } from 'node:fs';
import { pairs, themes, tokensOf } from '../scripts/contrast.mjs';

const css = readFileSync(new URL('./index.css', import.meta.url), 'utf8');

const themed = [
  'bg',
  'surface',
  'surface-raised',
  'surface-overlay',
  'sunken',
  'line',
  'line-strong',
  'text',
  'text-muted',
  'text-faint',
  'lens-a',
  'lens-b',
  'brand',
  'brand-ink',
  'sidebar-field',
  'sev-critical',
  'sev-high',
  'sev-medium',
  'sev-low',
  'sev-unknown',
  'sev-critical-text',
  'sev-high-text',
  'sev-medium-text',
  'sev-low-text',
  'sev-unknown-text',
  'sev-critical-on',
  'sev-high-on',
  'sev-medium-on',
  'sev-low-on',
  'sev-unknown-on',
  'ok',
  'ok-text',
  'fail',
  'warn',
  'fail-ink',
];

// The default (dark) block comes first and also themes data-theme-scope="dark".
// Light tokens appear twice: for the system preference when no theme is
// chosen, and for data-theme="light" (which also themes data-theme-scope="light").
const dark = /:root,\s*\[data-theme-scope='dark'\]\s*\{([^}]*)\}/.exec(css)?.[1] ?? '';
const light =
  /@media \(prefers-color-scheme: light\)\s*\{\s*:root:not\(\[data-theme\]\)\s*\{([^}]*)\}/.exec(
    css,
  )?.[1] ?? '';
const lightExplicit =
  /:root\[data-theme='light'\],\s*\[data-theme-scope='light'\]\s*\{([^}]*)\}/.exec(css)?.[1] ?? '';

function declarations(block: string) {
  return block
    .split(';')
    .map((d) => d.trim())
    .filter((d) => d.startsWith('--'))
    .sort();
}

interface Pair {
  label: string;
  ratio: number;
  min: number;
}

describe('design tokens', () => {
  it.each(themed)('defines %s for dark and light themes', (name) => {
    expect(dark).toContain(`--${name}:`);
    expect(light).toContain(`--${name}:`);
  });

  it.each(themed)('exposes %s to Tailwind', (name) => {
    expect(css).toContain(`--color-${name}: var(--${name});`);
  });

  it('gives data-theme="light" the same tokens as the light system preference', () => {
    expect(declarations(lightExplicit)).toEqual(declarations(light));
    expect(declarations(dark).map((d) => d.split(':')[0])).toEqual(
      declarations(light).map((d) => d.split(':')[0]),
    );
  });

  it('declares the same tokens in the system-light and chosen-light blocks', () => {
    const system = tokensOf(css, ':root:not([data-theme])');
    expect(Object.keys(system).length).toBeGreaterThan(0);
    expect(system).toEqual((themes(css) as Record<string, unknown>).light);
  });

  it('prints dark button text in the same ink on brand and on fail', () => {
    const dark = (themes(css) as unknown as Record<string, Record<string, unknown>>).dark;
    expect(dark['fail-ink']).toBeDefined();
    expect(dark['fail-ink']).toEqual(dark['brand-ink']);
  });

  it('lifts the sidebar field off the sidebar in dark and keeps it sunken in light', () => {
    const palettes = themes(css) as unknown as Record<string, Record<string, unknown>>;
    expect(palettes.dark['sidebar-field']).toEqual(palettes.dark.surface);
    expect(palettes.dark['sidebar-field']).not.toEqual(palettes.dark.sidebar);
    expect(palettes.light['sidebar-field']).toEqual(palettes.light.sunken);
  });

  it('checks the text on the sidebar field', () => {
    for (const palette of Object.values(themes(css) as Record<string, unknown>)) {
      const labels = (pairs(palette) as Pair[]).map((p) => p.label);
      expect(labels).toEqual(
        expect.arrayContaining([
          'text on sidebar-field',
          'text-muted on sidebar-field',
          'text-faint on sidebar-field',
        ]),
      );
    }
  });

  it('defines a text colour for every severity in both themes', () => {
    const palettes = themes(css) as unknown as Record<string, Record<string, unknown>>;
    for (const theme of ['dark', 'light']) {
      for (const s of ['critical', 'high', 'medium', 'low', 'unknown']) {
        expect(palettes[theme][`sev-${s}-text`], `${theme} sev-${s}-text`).toBeDefined();
      }
    }
  });

  it('applies the system preference only when no theme is chosen', () => {
    expect(css).toMatch(
      /@media \(prefers-color-scheme: light\)\s*\{\s*:root:not\(\[data-theme\]\)/,
    );
  });

  it('sets the root font size to 16px and turns motion off on request', () => {
    expect(css).toMatch(/html\s*\{[^}]*font-size:\s*16px/);
    expect(css).toMatch(/@media \(prefers-reduced-motion: reduce\)/);
  });

  describe.each(['dark', 'light'])('contrast in the %s theme', (theme) => {
    const palette = (themes(css) as Record<string, unknown>)[theme];
    it.each((pairs(palette) as Pair[]).map((p) => [p.label, p] as const))('%s', (_label, pair) => {
      expect(pair.ratio).toBeGreaterThanOrEqual(pair.min);
    });
  });
});
