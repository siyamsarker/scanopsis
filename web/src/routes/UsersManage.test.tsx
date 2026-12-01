// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import {
  apiError,
  chooseOption,
  json,
  makeUser,
  mockFetch,
  openMenu,
  renderApp,
  type Handler,
} from '../test-utils';

const admin = makeUser({ id: 1, username: 'ada', role: 'admin' });
const grace = makeUser({
  id: 2,
  username: 'grace',
  name: 'Grace',
  email: 'grace@example.com',
  role: 'viewer',
  source: 'local',
});
const waiting = makeUser({
  id: 3,
  username: 'bob',
  name: '',
  email: '',
  role: 'admin',
  source: 'gitlab',
  pending: true,
  last_login_at: null,
  mfa_enrolled: false,
});
const temporary = 'Kx7mPq2RtW9vZb3NcH4s';

function api(gitlabURL: string, extra?: Handler): Handler {
  return async (call) => {
    const custom = await extra?.(call);
    if (custom) return custom;
    if (call.path === '/api/v1/setup') return json(200, { required: false });
    if (call.path === '/api/v1/me') return json(200, admin);
    if (call.path.startsWith('/api/v1/users?'))
      return json(200, { items: [admin, grace, waiting], next_after: null });
    if (call.path === '/api/v1/settings')
      return json(200, {
        items: [
          {
            key: 'gitlab.url',
            type: 'url',
            secret: false,
            source: gitlabURL ? 'ui' : 'default',
            value: gitlabURL,
            is_set: gitlabURL !== '',
            env_var: 'SCANOPSIS_GITLAB_URL',
            description: 'Base URL of the GitLab instance.',
            locked: false,
            updated_by: null,
            updated_at: null,
          },
        ],
      });
    return undefined;
  };
}

async function openAdd() {
  await screen.findByRole('table', { name: 'Users' });
  fireEvent.click(screen.getByRole('button', { name: 'Add person' }));
  return screen.findByRole('dialog', { name: 'Add a person' });
}

describe('adding people', () => {
  it('adds a local account and shows its temporary password once', async () => {
    const { calls } = mockFetch(
      api('', (call) =>
        call.method === 'POST' && call.path === '/api/v1/users'
          ? json(201, {
              user: makeUser({ id: 9, username: 'alice', source: 'local', role: 'viewer' }),
              temporary_password: temporary,
            })
          : undefined,
      ),
    );
    renderApp('/admin/users');
    const dialog = await openAdd();
    const local = within(dialog).getByRole('radio', { name: /Local account/ });
    expect(local).toBeChecked();
    const gitlab = within(dialog).getByRole('radio', { name: /GitLab user/ });
    await waitFor(() =>
      expect(gitlab).toHaveAccessibleDescription('Save the GitLab URL on the Settings page first.'),
    );
    expect(gitlab).toBeDisabled();
    expect(within(dialog).getByRole('combobox', { name: 'Role' })).toHaveTextContent('Viewer');

    fireEvent.change(within(dialog).getByLabelText('Username'), { target: { value: 'alice' } });
    fireEvent.change(within(dialog).getByLabelText(/^Name/), { target: { value: 'Alice' } });
    fireEvent.change(within(dialog).getByLabelText(/^E-mail address/), {
      target: { value: 'alice@example.com' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add person' }));

    const shown = await screen.findByRole('dialog', { name: 'Temporary password for alice' });
    const post = calls.find((c) => c.method === 'POST');
    expect(post?.body).toEqual({
      source: 'local',
      username: 'alice',
      role: 'viewer',
      name: 'Alice',
      email: 'alice@example.com',
    });
    expect(within(shown).getByText(temporary)).toBeInTheDocument();
    expect(within(shown).getByText(/It is not shown again/)).toBeInTheDocument();
    // The steps in the order the sign-in asks for them.
    expect(
      within(shown).getByText(
        'At the first sign-in, alice sets up two-factor sign-in and then chooses a new password.',
      ),
    ).toBeInTheDocument();
    expect(within(shown).getByRole('button', { name: 'Copy password' })).toBeInTheDocument();
    // It does not close by accident: no corner button, and Escape is ignored.
    expect(within(shown).queryByRole('button', { name: 'Close' })).not.toBeInTheDocument();
    fireEvent.keyDown(shown, { key: 'Escape' });
    fireEvent.pointerDown(document.body);
    expect(
      screen.getByRole('dialog', { name: 'Temporary password for alice' }),
    ).toBeInTheDocument();
    fireEvent.click(within(shown).getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(screen.queryByText(temporary)).not.toBeInTheDocument());
  });

  it('adds a GitLab user by username, without a name or e-mail', async () => {
    const { calls } = mockFetch(
      api('https://gitlab.example.com', (call) =>
        call.method === 'POST'
          ? json(201, {
              user: makeUser({ id: 9, username: 'carol', pending: true, role: 'admin' }),
              temporary_password: null,
            })
          : undefined,
      ),
    );
    renderApp('/admin/users');
    const dialog = await openAdd();
    const gitlab = within(dialog).getByRole('radio', { name: /GitLab user/ });
    await waitFor(() => expect(gitlab).toBeEnabled());
    fireEvent.click(gitlab);
    expect(within(dialog).queryByLabelText(/^Name/)).not.toBeInTheDocument();
    expect(within(dialog).queryByLabelText(/^E-mail address/)).not.toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText('GitLab username'), {
      target: { value: 'carol' },
    });
    await chooseOption('Role', 'Admin');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add person' }));
    expect(await screen.findByText('GitLab user added')).toBeInTheDocument();
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
      source: 'gitlab',
      username: 'carol',
      role: 'admin',
    });
    expect(screen.queryByRole('dialog', { name: 'Add a person' })).not.toBeInTheDocument();
  });

  it('asks for a username and shows a refusal next to it', async () => {
    mockFetch(
      api('', (call) =>
        call.method === 'POST'
          ? apiError(409, 'username_taken', 'A local account named "grace" already exists.')
          : undefined,
      ),
    );
    renderApp('/admin/users');
    const dialog = await openAdd();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add person' }));
    const username = within(dialog).getByLabelText('Username');
    expect(await within(dialog).findByText('Enter a username.')).toBeInTheDocument();
    expect(username).toHaveAttribute('aria-invalid', 'true');
    fireEvent.change(username, { target: { value: 'grace' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add person' }));
    expect(
      await within(dialog).findByText('A local account named "grace" already exists.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: 'Add a person' })).toBeInTheDocument();
  });
});

describe('refusals in the add dialog', () => {
  it('puts a taken name on the username, whatever the name says', async () => {
    mockFetch(
      api('https://gitlab.example.com', (call) =>
        call.method === 'POST'
          ? apiError(
              409,
              'username_taken',
              'A GitLab user named "e-mail-bot" was already added or has signed in.',
            )
          : undefined,
      ),
    );
    renderApp('/admin/users');
    const dialog = await openAdd();
    const gitlab = within(dialog).getByRole('radio', { name: /GitLab user/ });
    await waitFor(() => expect(gitlab).toBeEnabled());
    fireEvent.click(gitlab);
    const username = within(dialog).getByRole('textbox', { name: 'GitLab username' });
    fireEvent.change(username, { target: { value: 'e-mail-bot' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add person' }));
    expect(
      await within(dialog).findByText(
        'A GitLab user named "e-mail-bot" was already added or has signed in.',
      ),
    ).toBeInTheDocument();
    expect(username).toHaveAttribute('aria-invalid', 'true');
  });

  it('shows a refusal about a field that is not shown in the general area', async () => {
    mockFetch(
      api('https://gitlab.example.com', (call) =>
        call.method === 'POST'
          ? apiError(
              400,
              'invalid_request',
              'GitLab provides the name and e-mail address of a GitLab user. Leave them out.',
            )
          : undefined,
      ),
    );
    renderApp('/admin/users');
    const dialog = await openAdd();
    const gitlab = within(dialog).getByRole('radio', { name: /GitLab user/ });
    await waitFor(() => expect(gitlab).toBeEnabled());
    fireEvent.click(gitlab);
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'GitLab username' }), {
      target: { value: 'bob' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add person' }));
    expect(
      await within(dialog).findByText(
        'GitLab provides the name and e-mail address of a GitLab user. Leave them out.',
      ),
    ).toBeInTheDocument();
    expect(within(dialog).getByRole('textbox', { name: 'GitLab username' })).not.toHaveAttribute(
      'aria-invalid',
    );
  });

  it('tells to use the GitLab username the person has now', async () => {
    mockFetch(api('https://gitlab.example.com'));
    renderApp('/admin/users');
    const dialog = await openAdd();
    const gitlab = within(dialog).getByRole('radio', { name: /GitLab user/ });
    await waitFor(() => expect(gitlab).toBeEnabled());
    fireEvent.click(gitlab);
    expect(
      within(dialog).getByRole('textbox', { name: 'GitLab username' }),
    ).toHaveAccessibleDescription(
      /Use the username they have in GitLab now: whoever first signs in with this username gets the account\./,
    );
  });
});

describe('managing a local account', () => {
  it('offers the password and the name only where they apply', async () => {
    mockFetch(api(''));
    renderApp('/admin/users');
    await screen.findByRole('table', { name: 'Users' });
    let menu = await openMenu('Actions for grace');
    expect(within(menu).getByRole('menuitem', { name: 'Reset password' })).toBeInTheDocument();
    expect(
      within(menu).getByRole('menuitem', { name: 'Edit name and e-mail' }),
    ).toBeInTheDocument();
    fireEvent.keyDown(menu, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('menu')).not.toBeInTheDocument());
    // GitLab provides the name, and has the password; your own is on the Account page.
    menu = await openMenu('Actions for ada');
    expect(within(menu).queryByRole('menuitem', { name: 'Reset password' })).toBeNull();
    expect(within(menu).queryByRole('menuitem', { name: 'Edit name and e-mail' })).toBeNull();
  });

  it('resets a password after a confirmation and shows the new one once', async () => {
    const { calls } = mockFetch(
      api('', (call) =>
        call.method === 'POST' && call.path === '/api/v1/users/2/password'
          ? json(200, { user: grace, temporary_password: temporary })
          : undefined,
      ),
    );
    renderApp('/admin/users');
    await screen.findByRole('table', { name: 'Users' });
    const menu = await openMenu('Actions for grace');
    fireEvent.click(within(menu).getByRole('menuitem', { name: 'Reset password' }));
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Reset the password of Grace?',
    });
    expect(within(confirm).getByText(/signed out everywhere/)).toBeInTheDocument();
    expect(calls.some((c) => c.method === 'POST')).toBe(false);
    fireEvent.click(within(confirm).getByRole('button', { name: 'Reset password' }));
    const shown = await screen.findByRole('dialog', { name: 'Temporary password for grace' });
    expect(within(shown).getByText(temporary)).toBeInTheDocument();
    fireEvent.click(within(shown).getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(screen.queryByText(temporary)).not.toBeInTheDocument());
  });

  it('keeps the new password on screen when the list cannot be reloaded', async () => {
    let reset = false;
    mockFetch(
      api('', (call) => {
        if (call.method === 'POST' && call.path === '/api/v1/users/2/password') {
          reset = true;
          return json(200, { user: grace, temporary_password: temporary });
        }
        if (reset && call.path.startsWith('/api/v1/users?'))
          return apiError(503, 'busy', 'The server is busy. Try again in a moment.');
        return undefined;
      }),
    );
    renderApp('/admin/users');
    await screen.findByRole('table', { name: 'Users' });
    const menu = await openMenu('Actions for grace');
    fireEvent.click(within(menu).getByRole('menuitem', { name: 'Reset password' }));
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Reset the password of Grace?',
    });
    fireEvent.click(within(confirm).getByRole('button', { name: 'Reset password' }));
    const shown = await screen.findByRole('dialog', { name: 'Temporary password for grace' });
    expect(await screen.findByText('Users could not be loaded')).toBeInTheDocument();
    expect(within(shown).getByText(temporary)).toBeInTheDocument();
    expect(
      within(shown).getByText(
        'grace was signed out everywhere and must choose a new password at the next sign-in.',
      ),
    ).toBeInTheDocument();
    fireEvent.click(within(shown).getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(screen.queryByText(temporary)).not.toBeInTheDocument());
  });

  it('edits the name and e-mail address', async () => {
    const { calls } = mockFetch(
      api('', (call) =>
        call.method === 'PATCH'
          ? json(200, { ...grace, name: 'Grace Hopper', email: '' })
          : undefined,
      ),
    );
    renderApp('/admin/users');
    await screen.findByRole('table', { name: 'Users' });
    const menu = await openMenu('Actions for grace');
    fireEvent.click(within(menu).getByRole('menuitem', { name: 'Edit name and e-mail' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit grace' });
    const name = within(dialog).getByLabelText(/^Name/);
    expect(name).toHaveValue('Grace');
    expect(within(dialog).getByLabelText(/^E-mail address/)).toHaveValue('grace@example.com');
    fireEvent.change(name, { target: { value: 'Grace Hopper' } });
    fireEvent.change(within(dialog).getByLabelText(/^E-mail address/), { target: { value: '' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Details saved')).toBeInTheDocument();
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({
      name: 'Grace Hopper',
      email: '',
    });
  });

  it('shows a refusal of the server in the edit dialog', async () => {
    mockFetch(
      api('', (call) =>
        call.method === 'PATCH'
          ? apiError(
              400,
              'invalid_request',
              'The e-mail address must be empty or look like name@example.com, without spaces, and at most 254 bytes long.',
            )
          : undefined,
      ),
    );
    renderApp('/admin/users');
    await screen.findByRole('table', { name: 'Users' });
    const menu = await openMenu('Actions for grace');
    fireEvent.click(within(menu).getByRole('menuitem', { name: 'Edit name and e-mail' }));
    const dialog = await screen.findByRole('dialog', { name: 'Edit grace' });
    fireEvent.change(within(dialog).getByLabelText(/^E-mail address/), {
      target: { value: 'nope' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByText(/must be empty or look like/)).toBeInTheDocument();
  });
});

describe('a GitLab user who has not signed in yet', () => {
  it('waits for the first sign-in, without two-factor or password actions', async () => {
    mockFetch(api('https://gitlab.example.com'));
    renderApp('/admin/users');
    await screen.findByRole('table', { name: 'Users' });
    const row = screen.getByRole('row', { name: /bob/ });
    expect(within(row).getByText('Waiting for first sign-in')).toBeInTheDocument();
    expect(within(row).getByText('Not signed in yet')).toBeInTheDocument();
    expect(within(row).getByText('GitLab')).toBeInTheDocument();
    expect(within(row).queryByText('Not set up')).not.toBeInTheDocument();
    const menu = await openMenu('Actions for bob');
    expect(within(menu).queryByRole('menuitem', { name: 'Reset two-factor' })).toBeNull();
    expect(within(menu).queryByRole('menuitem', { name: 'Reset password' })).toBeNull();
    expect(within(menu).getByRole('menuitem', { name: 'Make viewer' })).toBeInTheDocument();
    expect(within(menu).getByRole('menuitem', { name: 'Delete user' })).toBeInTheDocument();
  });
});
