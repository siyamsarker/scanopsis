// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { configure, fireEvent, screen, waitFor, within } from '@testing-library/react';
import type { RestorePreview } from '../../api/backups';
import { hideRestoreOverlay } from '../../api/restoreMode';
import { apiError, json, mockFetch, renderApp, type Handler } from '../../test-utils';

configure({ asyncUtilTimeout: 5000 });

afterEach(() => {
  hideRestoreOverlay();
  sessionStorage.clear();
});

/** Where the setup screen keeps the upload being checked across a reload. */
const SAVED = 'scanopsis.setup-restore-upload';

const preview: RestorePreview = {
  info: {
    name: 'scanopsis-backup-20261101T020000Z-uploaded-abc123.tar.gz',
    kind: 'uploaded',
    size: 10,
    created_at: '2026-11-01T02:00:00Z',
    created_by: 'scheduler',
    app_version: '0.4.0',
    schema: 12,
    key_matches: true,
    readable: true,
    newer_version: false,
    uploaded_at: '2026-11-23T12:00:00Z',
    original_name: 'old-host.tar.gz',
    note: '',
  },
  schema_ok: true,
  key_matches: true,
  scans_removed_by_retention: 0,
  oldest_scan_at: null,
  retention_days: 90,
};

const upload = {
  id: 'u1',
  file_name: 'old-host.tar.gz',
  size: 10,
  chunk_size: 4,
  state: 'uploading',
};

/** The outcome of the check of the upload, as the server reports it. */
const ready = (pv: RestorePreview = preview) => ({
  ...upload,
  received: 10,
  state: 'ready',
  backup: pv.info,
  preview: pv,
});
const refused = (code: string, message: string) => ({
  ...upload,
  received: 10,
  state: 'refused',
  reason: { code, message },
});

interface World {
  required: boolean;
  token?: Handler;
  start?: Handler;
  complete?: Handler;
  /** The outcome of the check; a ready upload with the preview by default. */
  outcome?: () => object;
  restore?: Handler;
  restoreStatus?: Handler;
}

function api(world: World): Handler {
  return async (call) => {
    if (call.path === '/api/v1/setup' && call.method === 'GET') {
      return json(200, { required: world.required });
    }
    if (call.path === '/api/v1/me') return apiError(401, 'unauthenticated', 'Sign in first.');
    if (call.path === '/api/v1/auth/methods') return json(200, { gitlab: false, local: true });
    if (call.path === '/api/v1/setup/restore/token') {
      return world.token ? world.token(call) : new Response(null, { status: 204 });
    }
    if (call.path === '/api/v1/setup/restore/uploads' && call.method === 'POST') {
      return world.start ? world.start(call) : json(201, { ...upload, received: 0 });
    }
    const part = /^\/api\/v1\/setup\/restore\/uploads\/u1\?offset=(\d+)$/.exec(call.path);
    if (part && call.method === 'PUT') {
      return json(200, { ...upload, received: Math.min(10, Number(part[1]) + 4) });
    }
    if (call.path === '/api/v1/setup/restore/uploads/u1/complete') {
      return world.complete
        ? world.complete(call)
        : json(202, { ...upload, received: 10, state: 'checking' });
    }
    if (call.path === '/api/v1/setup/restore/uploads/u1' && call.method === 'GET') {
      return json(200, world.outcome ? world.outcome() : ready());
    }
    if (call.path === '/api/v1/setup/restore' && call.method === 'POST') {
      return world.restore?.(call) ?? json(202, status('restoring'));
    }
    if (call.path === '/api/v1/restore/status') {
      return world.restoreStatus?.(call) ?? json(200, status('restoring'));
    }
    return undefined;
  };
}

function status(state: string) {
  return {
    state,
    percent: state === 'done' ? 100 : 30,
    message:
      state === 'done'
        ? 'Restore finished. Sign in with an account from the backup.'
        : 'Restoring a backup.',
    finished_at: null,
    restart_required: false,
  };
}

async function openRestore() {
  fireEvent.click(await screen.findByRole('button', { name: /Restore from a backup/ }));
  await screen.findByRole('heading', { name: 'Restore from a backup' });
}

function enterToken(token = 'tok-123') {
  fireEvent.change(screen.getByLabelText('Setup token'), { target: { value: token } });
  fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
}

async function sendFile() {
  await screen.findByRole('heading', { name: 'Choose the backup file' });
  fireEvent.change(screen.getByLabelText('Backup file'), {
    target: { files: [new File(['1234567890'], 'old-host.tar.gz')] },
  });
}

describe('restore from the setup screen', () => {
  it('offers both ways to start', async () => {
    mockFetch(api({ required: true }));
    renderApp('/setup');
    expect(await screen.findByRole('button', { name: /Set up a new installation/ })).toBeVisible();
    const restore = screen.getByRole('button', { name: /Restore from a backup/ });
    expect(restore).toHaveTextContent(
      'Moving Scanopsis to a new host? Upload a backup from the old one. Use the same secret key file as the old installation.',
    );
  });

  it('asks for a missing token in the page, in the same column as the later steps', async () => {
    const { calls } = mockFetch(api({ required: true }));
    renderApp('/setup');
    await openRestore();
    const button = screen.getByRole('button', { name: 'Continue' });
    expect(button.closest('form')).toHaveAttribute('novalidate');
    expect(button).toHaveClass('w-full');
    fireEvent.click(button);
    expect(await screen.findByText('Enter the setup token.')).toBeVisible();
    expect(screen.getByLabelText('Setup token')).toHaveFocus();
    expect(calls.some((c) => c.path === '/api/v1/setup/restore/token')).toBe(false);
  });

  it('checks the token first and stays on it when it is wrong', async () => {
    const { calls } = mockFetch(
      api({
        required: true,
        token: () => apiError(403, 'invalid_setup_token', 'Wrong token.'),
      }),
    );
    renderApp('/setup');
    await openRestore();
    expect(screen.getByLabelText('Setup token')).toHaveAccessibleDescription(
      'Printed in the server log at start-up. Run docker compose logs scanopsis in the deploy/compose folder and copy the setup_token value.',
    );
    enterToken('nope');
    expect(
      await screen.findByText('The setup token is not correct. Copy it again from the server log.'),
    ).toBeVisible();
    expect(screen.getByLabelText('Setup token')).toHaveValue('nope');
    expect(screen.queryByRole('heading', { name: 'Choose the backup file' })).toBeNull();
    expect(calls.find((c) => c.path === '/api/v1/setup/restore/token')?.body).toEqual({
      token: 'nope',
    });
  });

  it('sends the token with every upload request', async () => {
    const { calls } = mockFetch(api({ required: true }));
    renderApp('/setup');
    await openRestore();
    enterToken('tok-123');
    await sendFile();
    await screen.findByRole('heading', { name: 'Review the backup' });
    const start = calls.find((c) => c.path === '/api/v1/setup/restore/uploads');
    expect(start?.body).toEqual({ token: 'tok-123', file_name: 'old-host.tar.gz', size: 10 });
    const complete = calls.find((c) => c.path.endsWith('/complete'));
    expect(complete?.body).toEqual({ token: 'tok-123' });
    // The outcome of the check is asked for, not waited on in one request.
    expect(
      calls.some((c) => c.method === 'GET' && c.path === '/api/v1/setup/restore/uploads/u1'),
    ).toBe(true);
  });

  it('says it checks the file while the server reads it', async () => {
    let asked = 0;
    mockFetch(
      api({
        required: true,
        outcome: () => (++asked > 1 ? ready() : { ...upload, received: 10, state: 'checking' }),
      }),
    );
    renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    expect(await screen.findByText(/Checking the backup/)).toBeVisible();
    expect(
      await screen.findByRole('heading', { name: 'Review the backup' }, { timeout: 10_000 }),
    ).toBeVisible();
    expect(asked).toBe(2);
  });

  it('says how long to wait after too many wrong tokens', async () => {
    mockFetch(
      api({
        required: true,
        token: () => apiError(429, 'too_many_attempts', 'Slow down.', { 'Retry-After': '30' }),
      }),
    );
    renderApp('/setup');
    await openRestore();
    enterToken();
    expect(await screen.findByText('Too many attempts. Try again in 30 seconds.')).toBeVisible();
  });

  it('blocks a backup made with another secret key and leads back to the token', async () => {
    mockFetch(
      api({
        required: true,
        outcome: () => refused('key_mismatch', 'Another secret key.'),
      }),
    );
    renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    expect(
      await screen.findByText(
        'This backup was made with another secret key. Copy secrets/secret_key from the old installation and restart Scanopsis.',
      ),
    ).toBeVisible();
    expect(
      screen.getByText('After the restart, Scanopsis prints a new setup token in its log.'),
    ).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Restore backup' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Enter the new setup token' }));
    expect(await screen.findByLabelText('Setup token')).toHaveValue('');
  });

  it('blocks a backup from a newer version and says to install it', async () => {
    mockFetch(
      api({
        required: true,
        outcome: () => refused('newer_schema', 'Newer.'),
      }),
    );
    renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    expect(
      await screen.findByText(
        'This backup was made by a newer version of Scanopsis. Install that version first, then restore it.',
      ),
    ).toBeVisible();
    expect(
      screen.getByText('After the restart, Scanopsis prints a new setup token in its log.'),
    ).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Restore backup' })).not.toBeInTheDocument();
  });

  it('warns about scans the clean-up removes, at most', async () => {
    mockFetch(
      api({
        required: true,
        outcome: () => ready({ ...preview, scans_removed_by_retention: 12 }),
      }),
    );
    renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    expect(await screen.findByText(/removes up to 12 scans older than 90 days/)).toBeVisible();
  });

  it('uploads, previews, confirms with RESTORE and ends at the sign-in button', async () => {
    const world: World = { required: true };
    world.restore = () => {
      world.required = false;
      return json(202, status('restoring'));
    };
    let polls = 0;
    world.restoreStatus = () => json(200, status(++polls > 1 ? 'done' : 'restoring'));
    const { calls } = mockFetch(api(world));
    renderApp('/setup');
    await openRestore();
    enterToken('tok-123');
    await sendFile();

    const review = await screen.findByRole('heading', { name: 'Review the backup' });
    expect(review).toBeVisible();
    // The same column as the steps before it, so the step bar does not move.
    expect(review.closest('section')).toHaveClass('max-w-md');
    expect(screen.getByText('0.4.0')).toBeVisible();
    expect(screen.getByText('The same secret key as this installation')).toBeVisible();
    expect(
      screen.getByText(
        'Scanopsis takes over everything in this backup: users, settings, services, scans and the audit log.',
      ),
    ).toBeVisible();
    expect(screen.getByText(/Pipeline uploads are turned away/)).toBeVisible();
    expect(screen.queryByText(/backs up the current state/)).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/Two-factor code/)).not.toBeInTheDocument();

    const restore = screen.getByRole('button', { name: 'Restore backup' });
    expect(restore).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type RESTORE to confirm'), {
      target: { value: 'restore' },
    });
    expect(restore).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type RESTORE to confirm'), {
      target: { value: 'RESTORE' },
    });
    expect(restore).toBeEnabled();
    fireEvent.click(restore);

    const overlay = await screen.findByRole('alertdialog', { name: 'Restoring a backup' });
    expect(calls.find((c) => c.path === '/api/v1/setup/restore')?.body).toEqual({
      token: 'tok-123',
      upload_id: 'u1',
      confirm: 'RESTORE',
    });
    const setupReads = () =>
      calls.filter((c) => c.path === '/api/v1/setup' && c.method === 'GET').length;
    const before = setupReads();
    fireEvent.click(await within(overlay).findByRole('button', { name: 'Go to sign-in' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeVisible();
    // The gate was told the new answer before the sign-in page showed.
    expect(setupReads()).toBeGreaterThan(before);
    expect(screen.queryByRole('heading', { name: 'Welcome to Scanopsis' })).toBeNull();
  });

  it('points to sign-in when an administrator exists by now', async () => {
    mockFetch(
      api({
        required: true,
        token: () => apiError(409, 'setup_done', 'Setup is done.'),
      }),
    );
    renderApp('/setup');
    await openRestore();
    enterToken();
    expect(
      await screen.findByText('This installation is already set up. Sign in instead.'),
    ).toBeVisible();
    fireEvent.click(screen.getByRole('link', { name: 'Go to sign-in' }));
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeVisible();
  });

  it('goes back to the two choices', async () => {
    mockFetch(api({ required: true }));
    renderApp('/setup');
    await openRestore();
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(await screen.findByRole('button', { name: /Set up a new installation/ })).toBeVisible();
  });

  it('mentions the earlier file when another one is chosen after the review', async () => {
    mockFetch(api({ required: true }));
    renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    await screen.findByRole('heading', { name: 'Review the backup' });
    fireEvent.click(screen.getByRole('button', { name: 'Choose another file' }));
    expect(await screen.findByText('The earlier file stays in the backup folder.')).toBeVisible();
  });

  it('keeps the choice in the address, so a reload or the Back button returns to it', async () => {
    mockFetch(api({ required: true }));
    renderApp('/setup');
    await openRestore();
    expect(screen.getByTestId('location')).toHaveTextContent('/setup?start=restore');
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(await screen.findByRole('button', { name: /Set up a new installation/ })).toBeVisible();
    expect(screen.getByTestId('location')).toHaveTextContent(/^\/setup$/);
  });

  it('opens straight on the restore when the address says so', async () => {
    mockFetch(api({ required: true }));
    renderApp('/setup?start=restore');
    expect(await screen.findByRole('heading', { name: 'Restore from a backup' })).toBeVisible();
  });

  it('moves focus to the progress when an upload starts', async () => {
    mockFetch(api({ required: true, complete: () => new Promise<Response>(() => undefined) }));
    renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    const bar = await screen.findByRole('progressbar', { name: 'Upload progress' });
    await waitFor(() => expect(bar.closest('[tabindex="-1"]')).toHaveFocus());
  });

  it('marks the drop zone while a file is dragged over it', async () => {
    mockFetch(api({ required: true }));
    renderApp('/setup');
    await openRestore();
    enterToken();
    const zone = (await screen.findByText('Drop the backup file here, or')).parentElement!;
    fireEvent.dragOver(zone);
    expect(zone).toHaveAttribute('data-over');
    fireEvent.dragLeave(zone);
    expect(zone).not.toHaveAttribute('data-over');
  });

  it('keeps the drop zone marked while the file moves over its own parts', async () => {
    mockFetch(api({ required: true }));
    renderApp('/setup');
    await openRestore();
    enterToken();
    const zone = (await screen.findByText('Drop the backup file here, or')).parentElement!;
    const button = within(zone).getByRole('button', { name: 'Choose a file' });
    fireEvent.dragOver(zone);
    fireEvent(zone, new MouseEvent('dragleave', { bubbles: true, relatedTarget: button }));
    expect(zone).toHaveAttribute('data-over');
    fireEvent(zone, new MouseEvent('dragleave', { bubbles: true, relatedTarget: document.body }));
    expect(zone).not.toHaveAttribute('data-over');
  });
});

describe('restore from the setup screen, across a reload', () => {
  const checking = () => ({ ...upload, received: 10, state: 'checking' });

  it('remembers the upload while the server checks it', async () => {
    mockFetch(api({ required: true, outcome: checking }));
    renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    await screen.findByText(/Checking the backup/);
    await waitFor(() =>
      expect(JSON.parse(sessionStorage.getItem(SAVED) ?? 'null')).toEqual({
        id: 'u1',
        name: 'old-host.tar.gz',
        size: 10,
      }),
    );
  });

  it('follows the check of the file sent before the reload once the token is entered', async () => {
    sessionStorage.setItem(SAVED, JSON.stringify({ id: 'u1', name: 'old-host.tar.gz', size: 10 }));
    let asked = 0;
    const { calls } = mockFetch(
      api({ required: true, outcome: () => (++asked > 1 ? ready() : checking()) }),
    );
    renderApp('/setup?start=restore');
    await screen.findByRole('heading', { name: 'Restore from a backup' });
    enterToken('tok-123');
    expect(await screen.findByText(/Checking the backup/)).toBeVisible();
    expect(screen.getByText('old-host.tar.gz')).toBeVisible();
    expect(
      await screen.findByRole('heading', { name: 'Review the backup' }, { timeout: 10_000 }),
    ).toBeVisible();
    const polls = calls.filter(
      (c) => c.method === 'GET' && c.path === '/api/v1/setup/restore/uploads/u1',
    );
    expect(polls.length).toBe(2);
    expect(polls[0].headers['x-setup-token']).toBe('tok-123');
    expect(calls.some((c) => c.method === 'PUT' || c.path.endsWith('/complete'))).toBe(false);
  });

  it('forgets the upload once it was refused', async () => {
    sessionStorage.setItem(SAVED, JSON.stringify({ id: 'u1', name: 'old-host.tar.gz', size: 10 }));
    mockFetch(api({ required: true, outcome: () => refused('newer_schema', 'Newer.') }));
    renderApp('/setup?start=restore');
    await screen.findByRole('heading', { name: 'Restore from a backup' });
    enterToken();
    expect(await screen.findByText(/made by a newer version of Scanopsis/)).toBeVisible();
    expect(sessionStorage.getItem(SAVED)).toBeNull();
  });

  it('asks for the file when the server no longer knows the upload', async () => {
    sessionStorage.setItem(SAVED, JSON.stringify({ id: 'u1', name: 'old-host.tar.gz', size: 10 }));
    const world = mockFetch(async (call) => {
      if (call.path === '/api/v1/setup/restore/uploads/u1' && call.method === 'GET') {
        return apiError(404, 'not_found', 'No upload with this id is in progress.');
      }
      return api({ required: true })(call);
    });
    renderApp('/setup?start=restore');
    await screen.findByRole('heading', { name: 'Restore from a backup' });
    enterToken();
    expect(await screen.findByText('Drop the backup file here, or')).toBeVisible();
    expect(sessionStorage.getItem(SAVED)).toBeNull();
    expect(world.calls.some((c) => c.method === 'DELETE')).toBe(false);
  });

  it('leaves the check running when the page goes away, and stops it on Cancel upload', async () => {
    const { calls } = mockFetch(async (call) =>
      call.method === 'DELETE'
        ? new Response(null, { status: 204 })
        : api({ required: true, outcome: checking })(call),
    );
    const first = renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    await screen.findByText(/Checking the backup/);
    first.unmount();
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
    expect(sessionStorage.getItem(SAVED)).not.toBeNull();

    // The page again, as after a reload: it picks the check up, and
    // cancelling it stops it and says so.
    renderApp('/setup?start=restore');
    await screen.findByRole('heading', { name: 'Restore from a backup' });
    enterToken();
    await screen.findByText(/Checking the backup/);
    fireEvent.click(screen.getByRole('button', { name: 'Cancel upload' }));
    expect(await screen.findByText('Upload cancelled')).toBeInTheDocument();
    expect(
      screen.getByText(
        'The check of the file was stopped. If it had already finished, the file stays in the backup folder.',
      ),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(
        calls.some((c) => c.method === 'DELETE' && c.path === '/api/v1/setup/restore/uploads/u1'),
      ).toBe(true),
    );
    expect(sessionStorage.getItem(SAVED)).toBeNull();
    expect(await screen.findByText('Drop the backup file here, or')).toBeVisible();
  });

  it('asks for the file again when the check of the earlier upload stopped', async () => {
    sessionStorage.setItem(SAVED, JSON.stringify({ id: 'u1', name: 'old-host.tar.gz', size: 10 }));
    mockFetch(api({ required: true, outcome: () => ({ ...upload, received: 10 }) }));
    renderApp('/setup?start=restore');
    await screen.findByRole('heading', { name: 'Restore from a backup' });
    enterToken();
    expect(
      await screen.findByText(
        'The check of the file stopped before it ended, for example because Scanopsis restarted. Choose the file again to upload it again.',
      ),
    ).toBeVisible();
    expect(screen.getByRole('button', { name: 'Choose another file' })).toBeVisible();
  });

  it('forgets the upload once the restore starts', async () => {
    mockFetch(api({ required: true }));
    renderApp('/setup');
    await openRestore();
    enterToken();
    await sendFile();
    await screen.findByRole('heading', { name: 'Review the backup' });
    expect(sessionStorage.getItem(SAVED)).not.toBeNull();
    fireEvent.change(screen.getByLabelText('Type RESTORE to confirm'), {
      target: { value: 'RESTORE' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Restore backup' }));
    await screen.findByRole('alertdialog', { name: 'Restoring a backup' });
    expect(sessionStorage.getItem(SAVED)).toBeNull();
  });
});
