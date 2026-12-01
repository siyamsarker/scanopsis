// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import type { UpdateStatus } from '../../api/hooks';
import { json, makeUser, mockFetch, renderApp } from '../../test-utils';
import { sidebarStorageKey } from './Sidebar';

const emptyPortfolio = {
  items: [],
  totals: { services: 0, failing_quality_gates: 0, services_with_critical: 0, fixable: 0 },
  generated_at: '2026-11-19T10:00:00Z',
};

const status: UpdateStatus = {
  enabled: true,
  current: '0.5.0',
  latest: '0.6.0',
  available: true,
  checked_at: '2026-12-01T08:00:00Z',
  error: '',
  notes_url: 'https://example.com/releases/0.6.0',
  command: './scripts/upgrade.sh 0.6.0',
};

function serve(role: 'admin' | 'viewer', updates: Partial<UpdateStatus> = {}) {
  return mockFetch((call) => {
    if (call.path === '/api/v1/me') return json(200, makeUser({ role }));
    if (call.path === '/api/v1/portfolio') return json(200, emptyPortfolio);
    if (call.path === '/api/v1/updates') return json(200, { ...status, ...updates });
    return undefined;
  });
}

afterEach(() => localStorage.clear());

describe('update notice', () => {
  it('stays away from viewers and never asks the server', async () => {
    const { calls } = serve('viewer');
    renderApp('/');
    await screen.findByRole('navigation', { name: 'Main' });
    await waitFor(() => expect(calls.some((c) => c.path === '/api/v1/portfolio')).toBe(true));
    expect(screen.queryByRole('button', { name: /is available/ })).not.toBeInTheDocument();
    expect(calls.some((c) => c.path === '/api/v1/updates')).toBe(false);
  });

  it('tells an admin about a newer version and opens the steps', async () => {
    serve('admin');
    renderApp('/');
    fireEvent.click(await screen.findByRole('button', { name: 'Scanopsis 0.6.0 is available' }));
    const dialog = await screen.findByRole('dialog', { name: 'Scanopsis 0.6.0 is available' });
    expect(within(dialog).getByText('You run 0.5.0.')).toBeInTheDocument();
    const link = within(dialog).getByRole('link', { name: 'Read what changes' });
    expect(link).toHaveAttribute('href', 'https://example.com/releases/0.6.0');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', expect.stringContaining('noreferrer'));
    expect(within(dialog).getByText('./scripts/upgrade.sh 0.6.0')).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: /copy/i })).toBeInTheDocument();
    expect(
      within(dialog).getByText('It builds the new version, backs up, switches and checks it.'),
    ).toBeInTheDocument();
  });

  it('links the upgrade guide of the newest version', async () => {
    serve('admin');
    renderApp('/');
    fireEvent.click(await screen.findByRole('button', { name: 'Scanopsis 0.6.0 is available' }));
    const dialog = await screen.findByRole('dialog', { name: 'Scanopsis 0.6.0 is available' });
    const guide = within(dialog).getByRole('link', { name: 'Upgrade guide' });
    expect(guide).toHaveAttribute(
      'href',
      'https://github.com/siyamsarker/scanopsis/blob/release/0.6.0/docs/versions.md#upgrade-with-one-command',
    );
    expect(guide).toHaveAttribute('target', '_blank');
    expect(guide).toHaveAttribute('rel', expect.stringContaining('noreferrer'));
    const byHand = within(dialog).getByRole('link', { name: 'the steps by hand' });
    expect(byHand).toHaveAttribute(
      'href',
      'https://github.com/siyamsarker/scanopsis/blob/release/0.6.0/docs/versions.md#upgrade-by-hand',
    );
    expect(byHand).toHaveAttribute('target', '_blank');
    expect(byHand).toHaveAttribute('rel', expect.stringContaining('noreferrer'));
  });

  it('keeps the same name on the collapsed sidebar', async () => {
    localStorage.setItem(sidebarStorageKey, 'collapsed');
    serve('admin');
    renderApp('/');
    expect(
      await screen.findByRole('button', { name: 'Scanopsis 0.6.0 is available' }),
    ).toBeInTheDocument();
  });

  it.each([
    ['nothing newer', { available: false }],
    ['a failed check', { available: false, error: 'Could not check for new versions.' }],
    ['a failed check with an old answer', { error: 'Could not check for new versions.' }],
  ])('shows no notice for %s', async (_name, patch) => {
    const { calls } = serve('admin', patch);
    renderApp('/');
    await waitFor(() => expect(calls.some((c) => c.path === '/api/v1/updates')).toBe(true));
    await screen.findByRole('navigation', { name: 'Main' });
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByRole('button', { name: /is available/ })).not.toBeInTheDocument();
  });
});
