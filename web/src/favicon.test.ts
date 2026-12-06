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

const mark = readFileSync(new URL('./components/ApertureMark.tsx', import.meta.url), 'utf8');
const markPaths = [...mark.matchAll(/<path d="([^"]+)"/g)].map((m) => m[1]);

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

  it('draws the synopsis lens of the interface in the SVG icon', () => {
    const svg = readFileSync(new URL('../public/favicon.svg', import.meta.url), 'utf8');
    for (const d of markPaths) expect(svg).toContain(`d="${d}"`);
    expect(svg).toContain('fill="#5646e6"');
    expect(svg).toMatch(/<circle[^>]*fill="#38d6ef"/);
    expect(svg).not.toMatch(/Gradient/);
  });

  it('scales the focus dot together with the mark, as the approved tile does', () => {
    const svg = readFileSync(new URL('../public/favicon.svg', import.meta.url), 'utf8');
    const big = svg.slice(svg.indexOf('<g class="big"'), svg.indexOf('<g class="small"'));
    expect(big).toContain('scale(.82)');
    const circle = big.indexOf('<circle cx="16.2" cy="4.9"');
    expect(circle).toBeGreaterThan(0);
    expect(circle).toBeLessThan(big.lastIndexOf('</g>'));
  });

  it('swaps in the pixel-snapped drawing at small sizes with an in-file media query', () => {
    const svg = readFileSync(new URL('../public/favicon.svg', import.meta.url), 'utf8');
    expect(svg).toMatch(/@media \(max-width: 20px\)/);
    expect(svg).toContain('<g class="small" display="none"');
    expect(svg).toContain('d="M12.76 5.25A5.5 5.5 0 1 1 8 2.5"');
    expect(svg).toContain('d="M5 5.5H9M5 8.5H11M5 11.5H8"');
    expect(svg).not.toMatch(/ style=/);
  });

  it('ships 16, 32 and 48 pixel images in the ICO', () => {
    const ico = readFileSync(new URL('../public/favicon.ico', import.meta.url));
    expect(ico.readUInt16LE(4)).toBe(3);
    const widths = [0, 1, 2].map((i) => ico[6 + i * 16]);
    expect(widths).toEqual([16, 32, 48]);
    for (let i = 0; i < 3; i++) {
      const offset = ico.readUInt32LE(6 + i * 16 + 12);
      expect([...ico.subarray(offset, offset + 4)]).toEqual([0x89, 0x50, 0x4e, 0x47]);
    }
  });

  it('ships an opaque 180 pixel Apple touch icon', () => {
    const png = readFileSync(new URL('../public/apple-touch-icon.png', import.meta.url));
    expect(png.readUInt32BE(16)).toBe(180);
    expect(png.readUInt32BE(20)).toBe(180);
    expect(png[25]).toBe(2);
  });

  it('draws the same lens in the README logo for both themes', () => {
    const logo = readFileSync(new URL('../../docs/images/logo.svg', import.meta.url), 'utf8');
    for (const d of markPaths) expect(logo).toContain(`d="${d}"`);
    expect(logo).toContain('#5646e6');
    expect(logo).toContain('prefers-color-scheme: dark');
    expect(logo).toContain('#9384f8');
    expect(logo).not.toMatch(/Gradient/);
    expect(logo).toMatch(/<circle[^>]*fill="#5646e6"/);
  });

  it('ships a 1280 by 640 social preview under 1 MB', () => {
    const url = new URL('../../docs/images/social-preview.png', import.meta.url);
    const png = readFileSync(url);
    expect(png.readUInt32BE(16)).toBe(1280);
    expect(png.readUInt32BE(20)).toBe(640);
    expect(png.length).toBeLessThan(1_048_576);
  });
});
