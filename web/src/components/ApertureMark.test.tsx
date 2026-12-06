// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { render, screen } from '@testing-library/react';
import { ApertureMark, Wordmark } from './ApertureMark';

describe('ApertureMark', () => {
  it('draws the synopsis lens in currentColor and is hidden from assistive technology', () => {
    const { container } = render(<ApertureMark size={16} />);
    const svg = container.querySelector('svg');
    expect(svg).toHaveAttribute('aria-hidden', 'true');
    expect(svg).toHaveAttribute('width', '16');
    expect(svg).toHaveAttribute('stroke', 'currentColor');
    expect(svg).toHaveAttribute('fill', 'none');
    expect([...container.querySelectorAll('path')].map((p) => p.getAttribute('d'))).toEqual([
      'M18.93 8A8 8 0 1 1 12 4',
      'M8.5 9.5H13.5M8.5 12.5H15.5M8.5 15.5H12',
    ]);
    const dots = container.querySelectorAll('circle');
    expect(dots).toHaveLength(1);
    expect(dots[0]).toHaveAttribute('cx', '16.2');
    expect(dots[0]).toHaveAttribute('cy', '4.9');
    expect(dots[0]).toHaveAttribute('r', '1.5');
    expect(dots[0]).toHaveAttribute('fill', 'currentColor');
    expect(container.querySelector('linearGradient, radialGradient')).toBeNull();
  });

  it('pairs the mark with the wordmark text', () => {
    render(<Wordmark />);
    expect(screen.getByText('scanopsis')).toBeInTheDocument();
  });
});
