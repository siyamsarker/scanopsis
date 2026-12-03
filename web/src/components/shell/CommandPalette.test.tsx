// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { apiError, json, makeUser, mockFetch, renderApp } from '../../test-utils';
import { recentServicesKey } from './recentServices';

function item(id: number, name: string, critical: number, high = 0) {
  return {
    service: {
      id,
      name,
      gitlab_project_id: id,
      gitlab_project_path: `platform/${name}`,
      sonar_project_key: null,
      created_via: 'ingest',
      archived: false,
      created_at: '2026-01-01T00:00:00Z',
      default_ref: null,
    },
    ref: 'main',
    ref_source: 'latest',
    counts: { critical, high, medium: 0, low: 0, unknown: 0 },
    fixable: 0,
    secrets: 0,
    last_scan_at: null,
    quality_gate_status: null,
    reliability_rating: null,
    security_rating: null,
    maintainability_rating: null,
    coverage: null,
    last_analysis_at: null,
  };
}

const portfolio = {
  items: [
    item(1, 'alpha', 0),
    item(2, 'bravo', 1),
    item(3, 'charlie', 2, 10),
    item(4, 'delta', 2),
    item(5, 'echo', 1, 20),
    item(6, 'foxtrot', 1, 1),
  ],
  totals: { services: 6, failing_quality_gates: 0, services_with_critical: 5, fixable: 0 },
  generated_at: '2026-11-19T10:00:00Z',
};

function serve() {
  return mockFetch((call) => {
    if (call.path === '/api/v1/me') return json(200, makeUser({ role: 'viewer' }));
    if (call.path === '/api/v1/portfolio') return json(200, portfolio);
    if (call.path === '/api/v1/portfolio/history') return apiError(500, 'internal', 'no history');
    return undefined;
  });
}

async function openPalette() {
  await screen.findByRole('navigation', { name: 'Main' });
  fireEvent.keyDown(document, { key: 'k', ctrlKey: true });
  return screen.findByRole('dialog', { name: 'Command palette' });
}

afterEach(() => localStorage.clear());

describe('command palette', () => {
  it('leads with recent services, then urgent ones, then the pages', async () => {
    localStorage.setItem(recentServicesKey, JSON.stringify([3, 999, 1]));
    serve();
    renderApp('/');
    const dialog = await openPalette();
    await within(dialog).findByText('Recent');

    const headings = Array.from(dialog.querySelectorAll('[cmdk-group-heading]')).map(
      (h) => h.textContent,
    );
    expect(headings.slice(0, 3)).toEqual(['Recent', 'Needs attention', 'Pages']);

    const [recent, attention] = Array.from(dialog.querySelectorAll('[cmdk-group]'));
    const names = (group: Element | undefined) =>
      Array.from(group?.querySelectorAll('[cmdk-item]') ?? []).map((i) => i.textContent);
    expect(names(recent)).toEqual([
      expect.stringContaining('charlie'),
      expect.stringContaining('alpha'),
    ]);
    expect(names(recent).join()).not.toContain('undefined');
    // Risk: echo 1x10+20x5=110, charlie 2x10+10x5=70, delta 20, foxtrot 15, bravo 10.
    expect(names(attention).map((n) => n?.replace(/platform\/.*/, ''))).toEqual([
      'echo',
      'charlie',
      'delta',
    ]);
  });

  it('omits Recent when nothing is recorded, and keeps working on bad storage', async () => {
    localStorage.setItem(recentServicesKey, 'not json');
    serve();
    renderApp('/');
    const dialog = await openPalette();
    await within(dialog).findByText('Needs attention');
    expect(within(dialog).queryByText('Recent')).not.toBeInTheDocument();
  });

  it('offers a vulnerability ID search first and opens the search page', async () => {
    serve();
    renderApp('/');
    const dialog = await openPalette();
    fireEvent.change(within(dialog).getByRole('combobox'), { target: { value: 'CVE-2024-2961' } });
    const options = await within(dialog).findAllByRole('option');
    expect(options[0]).toHaveTextContent('Search for CVE-2024-2961 in every service');
    fireEvent.click(options[0]!);
    await waitFor(() =>
      expect(screen.getByTestId('location')).toHaveTextContent('/search?id=CVE-2024-2961'),
    );
  });

  it('labels the sidebar search Search and keeps its full accessible name', async () => {
    serve();
    renderApp('/');
    const button = (await screen.findAllByRole('button', { name: 'Search or jump to' }))[0]!;
    expect(button).toHaveTextContent(/^Search/);
    expect(button).not.toHaveTextContent('jump');
    expect(button).toHaveAttribute('title', expect.stringMatching(/^Search or jump to \(/));
    // Its own field colour: the sunken colour vanishes on the dark sidebar.
    expect(button).toHaveClass('bg-sidebar-field');
    expect(button).not.toHaveClass('bg-sunken');
  });
});
