// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { render } from '@testing-library/react';
import { type EmptyArt, StateArt, SynopsisLens, arc } from './illustrations';

const ARTS: EmptyArt[] = [
  'lens',
  'services',
  'search',
  'clean',
  'pipeline',
  'timeline',
  'locked',
  'lost',
  'error',
];

describe('SynopsisLens', () => {
  it('draws the lens open at the top right with its focus dot', () => {
    const { container } = render(
      <svg>
        <SynopsisLens cx={80} cy={56} r={20} />
      </svg>,
    );
    expect(container.querySelector('path')).toHaveAttribute('d', arc(80, 56, 20, -30, 270));
    expect(container.querySelectorAll('path')).toHaveLength(1);
    const dot = container.querySelector('circle');
    const rad = (-60 * Math.PI) / 180;
    expect(Number(dot?.getAttribute('cx'))).toBeCloseTo(80 + 20.6 * Math.cos(rad), 2);
    expect(Number(dot?.getAttribute('cy'))).toBeCloseTo(56 + 20.6 * Math.sin(rad), 2);
    expect(dot).toHaveAttribute('r', '1.5');
  });
});

describe('state illustrations', () => {
  it.each(ARTS)('keeps every circle of %s inside its frame', (art) => {
    const { container } = render(<StateArt art={art} />);
    const circles = [...container.querySelectorAll('circle')];
    expect(circles.length).toBeGreaterThan(0);
    for (const c of circles) {
      const cx = Number(c.getAttribute('cx'));
      const cy = Number(c.getAttribute('cy'));
      const r = Number(c.getAttribute('r'));
      expect(cx - r).toBeGreaterThanOrEqual(0);
      expect(cx + r).toBeLessThanOrEqual(160);
      expect(cy - r).toBeGreaterThanOrEqual(0);
      expect(cy + r).toBeLessThanOrEqual(112);
    }
  });
});
