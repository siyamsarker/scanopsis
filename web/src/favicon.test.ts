// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

// @vitest-environment node
import { existsSync, readFileSync } from 'node:fs';

const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8');
const links = [...html.matchAll(/<link\s+([^>]*)>/g)].map((m) => m[1]);
const hrefOf = (rel: string) =>
  links
    .filter((attrs) => new RegExp(`rel="${rel}"`).test(attrs))
    .map((attrs) => /href="([^"]+)"/.exec(attrs)?.[1]);

describe('browser icons', () => {
  it('links the SVG icon, the ICO fallback and the Apple touch icon', () => {
    expect(hrefOf('icon')).toEqual(['/favicon.ico', '/favicon.svg']);
    expect(hrefOf('apple-touch-icon')).toEqual(['/apple-touch-icon.png']);
  });

  it('ships every linked icon in public/, so the server finds it at the root', () => {
    for (const href of [...hrefOf('icon'), ...hrefOf('apple-touch-icon')]) {
      expect(existsSync(new URL(`../public${href}`, import.meta.url))).toBe(true);
    }
  });

  it('draws the aperture mark of the interface in the SVG icon', () => {
    const svg = readFileSync(new URL('../public/favicon.svg', import.meta.url), 'utf8');
    const mark = readFileSync(new URL('./components/ApertureMark.tsx', import.meta.url), 'utf8');
    const paths = [...mark.matchAll(/<path d="([^"]+)"/g)].map((m) => m[1]);
    expect(paths).toHaveLength(2);
    for (const d of paths) expect(svg).toContain(`d="${d}"`);
  });
});
