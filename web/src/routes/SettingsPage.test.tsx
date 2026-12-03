// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import type { Setting } from '../api/hooks';
import {
  apiError,
  json,
  makeUser,
  mockFetch,
  renderApp,
  type Handler,
  type RecordedCall,
} from '../test-utils';

function setting(overrides: Partial<Setting>): Setting {
  return {
    key: 'x.y',
    type: 'string',
    secret: false,
    source: 'default',
    value: '',
    is_set: true,
    env_var: 'SCANOPSIS_X_Y',
    description: 'A setting',
    locked: false,
    updated_by: null,
    updated_at: null,
    ...overrides,
  };
}

const initial: Setting[] = [
  setting({
    key: 'gitlab.url',
    type: 'url',
    description: 'Base URL of the GitLab instance.',
    value: 'https://gitlab.example.com',
    source: 'env',
    env_var: 'SCANOPSIS_GITLAB_URL',
  }),
  setting({
    key: 'gitlab.client_secret',
    secret: true,
    value: null,
    is_set: true,
    source: 'env',
    description: 'Secret of the GitLab OAuth application.',
    env_var: 'SCANOPSIS_GITLAB_CLIENT_SECRET',
  }),
  setting({
    key: 'gitlab.allowed_groups',
    type: 'string_list',
    description: 'GitLab groups whose members may sign in.',
    value: ['platform', 'security'],
    source: 'ui',
    updated_by: 'ada',
    updated_at: new Date(Date.now() - 3 * 3600 * 1000).toISOString(),
  }),
  setting({
    key: 'auth.local_login_enabled',
    type: 'boolean',
    description: 'Whether users can sign in with a local username and password.',
    value: true,
  }),
  setting({
    key: 'session.idle_timeout',
    type: 'duration',
    description: 'How long a session may stay unused.',
    value: '8h',
    source: 'ui',
    updated_by: 'ada',
    updated_at: new Date().toISOString(),
  }),
];

function settingsApi(patch?: Handler, items: Setting[] = initial): Handler {
  return async (call) => {
    if (call.path === '/api/v1/setup') return json(200, { required: false });
    if (call.path === '/api/v1/me') return json(200, makeUser({ role: 'admin' }));
    if (call.path === '/api/v1/settings' && call.method === 'GET') return json(200, { items });
    if (call.path === '/api/v1/settings' && call.method === 'PATCH') return patch?.(call);
    return undefined;
  };
}

const patches = (calls: RecordedCall[]) => calls.filter((c) => c.method === 'PATCH');

/** The sticky bar that appears while there are unsaved changes. */
const saveBar = () => screen.queryByRole('region', { name: 'Unsaved changes' });

function save() {
  const bar = saveBar();
  if (!bar) throw new Error('The save bar is not shown.');
  fireEvent.click(within(bar).getByRole('button', { name: 'Save changes' }));
}

/** Chooses a section in the list, as a person would, once the page has loaded. */
async function openSection(name: string) {
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' });
  const link = within(nav).getByRole('link', { name: new RegExp(`^${name}`) });
  fireEvent.click(link);
  await waitFor(() => expect(link).toHaveAttribute('aria-current', 'true'));
  // The page also fades in for a moment; its content counts as visible after that.
  const id = link.getAttribute('href')!.slice(1);
  await waitFor(() => expect(document.getElementById(`section-${id}`)).toBeVisible());
}

describe('settings page', () => {
  it('shows an admin link in the navigation and groups the settings in sections', async () => {
    mockFetch(settingsApi());
    renderApp('/settings');
    expect(await screen.findByRole('link', { name: 'Settings' })).toHaveAttribute(
      'href',
      '/settings',
    );
    await screen.findByLabelText('GitLab URL');
    expect(
      screen.getAllByRole('heading', { level: 2, hidden: true }).map((h) => h.textContent),
    ).toEqual(['GitLab', 'Sign-in', 'Sessions']);
    const nav = screen.getByRole('navigation', { name: 'Settings sections' });
    const links = within(nav).getAllByRole('link');
    expect(links.map((l) => l.textContent?.trim())).toEqual(['GitLab', 'Sign-in', 'Sessions']);
    expect(links[2]).toHaveAttribute('href', '#sessions');
    expect(links[0]).toHaveAttribute('aria-current', 'true');
    fireEvent.click(links[2]);
    expect(links[2]).toHaveAttribute('aria-current', 'true');
    expect(links[0]).not.toHaveAttribute('aria-current');
  });

  describe('sections as tabs', () => {
    const heading = (name: string) => screen.queryByRole('heading', { level: 2, name });

    it('shows only the first section on load', async () => {
      mockFetch(settingsApi());
      renderApp('/settings');
      await screen.findByLabelText('GitLab URL');
      expect(heading('GitLab')).toBeVisible();
      expect(heading('Sign-in')).not.toBeInTheDocument();
      expect(heading('Sessions')).not.toBeInTheDocument();
    });

    it('shows the chosen section, hides the one before and puts it in the hash', async () => {
      mockFetch(settingsApi());
      renderApp('/settings');
      await openSection('Sessions');
      expect(heading('Sessions')).toBeVisible();
      expect(heading('GitLab')).not.toBeInTheDocument();
      expect(screen.getByTestId('hash')).toHaveTextContent('#sessions');
      expect(screen.getByTestId('navigation')).toHaveTextContent('PUSH');
    });

    it.each([
      ['#sessions', 'Sessions'],
      ['#section-sessions', 'Sessions'],
      ['#nope', 'GitLab'],
    ])('opens the section %s names', async (hash, title) => {
      mockFetch(settingsApi());
      renderApp(`/settings${hash}`);
      await screen.findByLabelText('GitLab URL');
      expect(heading(title)).toBeVisible();
      expect(screen.getAllByRole('heading', { level: 2 })).toHaveLength(1);
    });

    it('scrolls the chosen section heading into view, and not on load', async () => {
      const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
      try {
        mockFetch(settingsApi());
        renderApp('/settings');
        await screen.findByLabelText('GitLab URL');
        expect(scroll).not.toHaveBeenCalled();
        await openSection('Sessions');
        expect(scroll).toHaveBeenCalledTimes(1);
        expect(scroll.mock.contexts[0]).toBe(heading('Sessions'));
        expect(scroll).toHaveBeenCalledWith({ block: 'nearest', behavior: 'smooth' });
      } finally {
        scroll.mockRestore();
      }
    });

    it('scrolls without animation when reduced motion is asked for', async () => {
      const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
      vi.stubGlobal('matchMedia', (query: string) => ({
        matches: query === '(prefers-reduced-motion: reduce)',
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }));
      try {
        mockFetch(settingsApi());
        renderApp('/settings');
        await openSection('Sessions');
        expect(scroll).toHaveBeenCalledWith({ block: 'nearest', behavior: 'auto' });
      } finally {
        scroll.mockRestore();
      }
    });

    it('wraps the section list on narrow screens so every section shows', async () => {
      mockFetch(settingsApi());
      renderApp('/settings');
      const nav = await screen.findByRole('navigation', { name: 'Settings sections' });
      const list = within(nav).getByRole('list');
      expect(list).toHaveClass('flex', 'flex-wrap', 'lg:flex-col', 'lg:flex-nowrap');
      expect(list).not.toHaveClass('overflow-x-auto');
    });

    it('keeps an edit and the count while another section is shown', async () => {
      mockFetch(settingsApi());
      renderApp('/settings');
      const url = await screen.findByLabelText('GitLab URL');
      fireEvent.change(url, { target: { value: 'https://gitlab.other.example' } });
      await openSection('Sessions');
      expect(saveBar()).toHaveTextContent('1 unsaved change');
      await openSection('GitLab');
      expect(screen.getByLabelText('GitLab URL')).toHaveValue('https://gitlab.other.example');
      expect(saveBar()).toHaveTextContent('1 unsaved change');
    });

    it('shows the section of a field that fails validation and focuses the field', async () => {
      const withRetention = [
        ...initial,
        setting({
          key: 'retention.days',
          type: 'integer',
          value: 90,
          env_var: 'SCANOPSIS_RETENTION_DAYS',
          description: 'Days kept',
        }),
      ];
      mockFetch(settingsApi(undefined, withRetention));
      renderApp('/settings');
      const days = await screen.findByLabelText('Keep scan history for');
      fireEvent.change(days, { target: { value: '1' } });
      expect(days).not.toBeVisible();
      save();
      await waitFor(() => expect(days).toBeVisible());
      expect(screen.getByTestId('hash')).toHaveTextContent('#retention');
      await waitFor(() => expect(days).toHaveFocus());
    });
  });

  it('leaves the backup schedule to the Backups page', async () => {
    const withBackup = [
      ...initial,
      setting({ key: 'backup.schedule_enabled', type: 'boolean', value: true, env_var: '' }),
      setting({ key: 'backup.schedule_times', type: 'string_list', value: ['02:00'], env_var: '' }),
      setting({ key: 'backup.time_zone', value: 'UTC', env_var: '' }),
      setting({ key: 'backup.keep_days', type: 'integer', value: 7, env_var: '' }),
    ];
    mockFetch(settingsApi(undefined, withBackup));
    renderApp('/settings');
    await screen.findByLabelText('GitLab URL');
    expect(document.querySelector('[data-setting^="backup."]')).toBeNull();
    expect(screen.queryByText(/^backup\./)).not.toBeInTheDocument();
    expect(
      screen.getAllByRole('heading', { level: 2, hidden: true }).map((h) => h.textContent),
    ).toEqual(['GitLab', 'Sign-in', 'Sessions']);
  });

  it('orders SonarQube before scan uploads and retention', async () => {
    const extra = [
      ...initial,
      setting({
        key: 'ingest.protected_refs_only',
        type: 'boolean',
        value: false,
        description: 'Accept scan reports only from protected refs.',
      }),
      setting({ key: 'sonar.url', type: 'url', value: '', description: 'SonarQube address' }),
      setting({ key: 'retention.days', type: 'integer', value: 90, description: 'Days kept' }),
    ];
    mockFetch(settingsApi(undefined, extra));
    renderApp('/settings');
    await screen.findByLabelText('GitLab URL');
    expect(
      screen.getAllByRole('heading', { level: 2, hidden: true }).map((h) => h.textContent),
    ).toEqual(['GitLab', 'Sign-in', 'Sessions', 'SonarQube', 'Scan uploads', 'Retention']);
    expect(screen.getByLabelText('SonarQube URL')).toBeInTheDocument();
    await openSection('Scan uploads');
    expect(
      screen.getByRole('switch', { name: 'Protected branches and tags only' }),
    ).not.toBeChecked();
  });

  it('labels each setting briefly, with the long description as help text and the key', async () => {
    const { container } = mockFetchAndRender();
    const url = await screen.findByLabelText('GitLab URL');
    expect(url).toHaveAttribute('type', 'url');
    expect(url).toHaveValue('https://gitlab.example.com');
    expect(url).toHaveAccessibleDescription('Base URL of the GitLab instance.');
    expect(screen.getByLabelText('Groups that may sign in')).toHaveValue('platform\nsecurity');
    expect(screen.getByLabelText('Groups that may sign in')).toHaveAccessibleDescription(
      'GitLab groups whose members may sign in. One per line.',
    );
    expect(container.textContent).toContain('Changed 3 hours ago');
    await openSection('Sign-in');
    expect(screen.getByRole('switch', { name: 'Local accounts' })).toBeChecked();
    await openSection('Sessions');
    expect(screen.getByLabelText('Idle timeout')).toHaveValue('8h');
  });

  it('keeps the key and the environment variable in a closed Details disclosure', async () => {
    mockFetch(settingsApi());
    renderApp('/settings');
    const row = (await screen.findByLabelText('GitLab URL')).closest<HTMLElement>(
      '[data-setting]',
    )!;
    expect(within(row).getByText('gitlab.url')).not.toBeVisible();
    expect(within(row).getByText('SCANOPSIS_GITLAB_URL')).not.toBeVisible();
    fireEvent.click(within(row).getByText('Details'));
    expect(within(row).getByText('gitlab.url')).toBeVisible();
    expect(within(row).getByText('SCANOPSIS_GITLAB_URL')).toBeVisible();
  });

  it('shows where each value comes from as a quiet tag with the details', async () => {
    mockFetch(settingsApi());
    renderApp('/settings');
    await screen.findByLabelText('GitLab URL');
    expect(screen.getAllByText('From environment')).toHaveLength(2);
    expect(screen.getAllByText('Set here')).toHaveLength(2);
    expect(screen.getAllByText('Default')).toHaveLength(1);
    expect(
      screen.getByRole('button', {
        name: 'From environment. Seeded by SCANOPSIS_GITLAB_URL. A value saved here overrides it.',
      }),
    ).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /^Set here\. Saved here by ada/ })).toHaveLength(
      1,
    );
    await openSection('Sessions');
    expect(screen.getAllByRole('button', { name: /^Set here\. Saved here by ada/ })).toHaveLength(
      1,
    );
  });

  it('names who saved a value as the audit log does', async () => {
    const saved = (key: string, by: string) =>
      setting({ key, source: 'ui', updated_by: by, updated_at: new Date().toISOString() });
    mockFetch(
      settingsApi(undefined, [
        saved('auth.gitlab_login_enabled', 'system'),
        saved('session.idle_timeout', 'local:root'),
      ]),
    );
    renderApp('/settings');
    await openSection('Sign-in');
    expect(
      await screen.findByRole('button', {
        name: /^Set here\. Saved here by Scanopsis \(The server itself\), /,
      }),
    ).toBeInTheDocument();
    await openSection('Sessions');
    expect(
      screen.getByRole('button', { name: /^Set here\. Saved here by root \(Local account\), / }),
    ).toBeInTheDocument();
  });

  it('shows the save bar only with unsaved changes, counts them and discards them', async () => {
    const { calls } = mockFetch(settingsApi(() => json(200, { items: initial })));
    renderApp('/settings');
    const idle = await screen.findByLabelText('Idle timeout');
    await openSection('Sessions');
    expect(saveBar()).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save changes', hidden: true })).toBeDisabled();

    fireEvent.change(idle, { target: { value: '30m' } });
    expect(saveBar()).toHaveTextContent('1 unsaved change');
    expect(screen.getByText('Unsaved')).toBeVisible();
    await openSection('Sign-in');
    fireEvent.click(screen.getByRole('switch', { name: 'Local accounts' }));
    expect(saveBar()).toHaveTextContent('2 unsaved changes');
    const nav = screen.getByRole('navigation', { name: 'Settings sections' });
    expect(within(nav).getByRole('link', { name: /^Sessions\s?1\s?unsaved$/ })).toBeInTheDocument();

    // Typing the saved value again is not a change.
    fireEvent.change(idle, { target: { value: '8h' } });
    expect(saveBar()).toHaveTextContent('1 unsaved change');

    fireEvent.click(within(saveBar()!).getByRole('button', { name: 'Discard' }));
    expect(saveBar()).not.toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'Local accounts' })).toBeChecked();
    expect(patches(calls)).toHaveLength(0);
  });

  it('undoes the change of one setting', async () => {
    mockFetch(settingsApi());
    renderApp('/settings');
    const idle = await screen.findByLabelText('Idle timeout');
    await openSection('Sessions');
    fireEvent.change(idle, { target: { value: '30m' } });
    fireEvent.click(screen.getByRole('button', { name: 'Undo Idle timeout' }));
    expect(idle).toHaveValue('8h');
    expect(saveBar()).not.toBeInTheDocument();
  });

  it('sends only the changed keys and confirms with a toast', async () => {
    const { calls } = mockFetch(
      settingsApi(() =>
        json(200, {
          items: initial.map((s) =>
            s.key === 'session.idle_timeout' ? { ...s, value: '30m' } : s,
          ),
        }),
      ),
    );
    renderApp('/settings');
    fireEvent.change(await screen.findByLabelText('Idle timeout'), { target: { value: '30m' } });
    const groups = screen.getByLabelText('Groups that may sign in');
    fireEvent.change(groups, { target: { value: 'platform\nsecurity\n  ops \n\n' } });
    fireEvent.change(groups, { target: { value: 'platform\nsecurity' } });
    save();
    expect(await screen.findByText('Settings saved')).toBeVisible();
    expect(screen.getByText('The change applies now.')).toBeVisible();
    expect(patches(calls)).toHaveLength(1);
    expect(patches(calls)[0].body).toEqual({ 'session.idle_timeout': '30m' });
    expect(saveBar()).not.toBeInTheDocument();
  });

  it('turns list lines into an array and the switch into a boolean', async () => {
    const { calls } = mockFetch(settingsApi(() => json(200, { items: initial })));
    renderApp('/settings');
    fireEvent.change(await screen.findByLabelText('Groups that may sign in'), {
      target: { value: 'platform\n  ops \n\n' },
    });
    await openSection('Sign-in');
    const local = screen.getByRole('switch', { name: 'Local accounts' });
    fireEvent.click(local);
    expect(local).not.toBeChecked();
    save();
    expect(await screen.findByText('2 changes apply now.')).toBeVisible();
    expect(patches(calls)[0].body).toEqual({
      'gitlab.allowed_groups': ['platform', 'ops'],
      'auth.local_login_enabled': false,
    });
  });

  it('warns before local accounts are turned off', async () => {
    mockFetch(settingsApi());
    renderApp('/settings');
    await openSection('Sign-in');
    const toggle = await screen.findByRole('switch', { name: 'Local accounts' });
    expect(screen.queryByText(/Make sure GitLab sign-in works/)).not.toBeInTheDocument();
    fireEvent.click(toggle);
    expect(screen.getByText(/Make sure GitLab sign-in works/)).toBeVisible();
    expect(toggle).toHaveAccessibleDescription(/Make sure GitLab sign-in works/);
    fireEvent.click(toggle);
    expect(screen.queryByText(/Make sure GitLab sign-in works/)).not.toBeInTheDocument();
  });

  describe('GitLab sign-in switch', () => {
    const notActive =
      'Not active yet: fill in the GitLab URL, Application ID and Application secret in the GitLab section.';
    const warning =
      'Make sure an administrator can sign in with a local account before you turn GitLab sign-in off.';

    function signIn({ on = true, configured = true } = {}): Setting[] {
      return [
        setting({
          key: 'gitlab.url',
          type: 'url',
          value: configured ? 'https://gitlab.example.com' : '',
        }),
        setting({ key: 'gitlab.client_id', value: configured ? 'cid' : '' }),
        setting({ key: 'gitlab.client_secret', secret: true, value: null, is_set: configured }),
        setting({ key: 'auth.local_login_enabled', type: 'boolean', value: true }),
        setting({
          key: 'auth.gitlab_login_enabled',
          type: 'boolean',
          value: on,
          description: 'Whether users can sign in with their GitLab account.',
          env_var: 'SCANOPSIS_GITLAB_LOGIN_ENABLED',
        }),
      ];
    }

    it('is a switch labelled GitLab accounts in the Sign-in section', async () => {
      mockFetch(settingsApi(undefined, signIn()));
      renderApp('/settings');
      await openSection('Sign-in');
      const toggle = await screen.findByRole('switch', { name: 'GitLab accounts' });
      expect(toggle).toBeChecked();
      expect(toggle).toHaveAccessibleDescription(
        'Whether users can sign in with their GitLab account.',
      );
      const section = screen.getByRole('region', { name: 'Sign-in' });
      expect(within(section).getByRole('switch', { name: 'GitLab accounts' })).toBe(toggle);
      expect(within(section).getByRole('switch', { name: 'Local accounts' })).toBeInTheDocument();
      expect(screen.queryByText(notActive)).not.toBeInTheDocument();
    });

    it('has a GitLab sign-up switch in the Sign-in section that is sent as a boolean', async () => {
      const items = [
        ...signIn(),
        setting({
          key: 'auth.gitlab_signup_enabled',
          type: 'boolean',
          value: false,
          description:
            'Whether a GitLab user who was not added by an administrator gets a Viewer account at the first sign-in.',
          env_var: 'SCANOPSIS_GITLAB_SIGNUP_ENABLED',
        }),
      ];
      const { calls } = mockFetch(settingsApi(async () => json(200, { items }), items));
      renderApp('/settings');
      await openSection('Sign-in');
      const toggle = await screen.findByRole('switch', { name: 'GitLab sign-up' });
      expect(toggle).not.toBeChecked();
      const section = screen.getByRole('region', { name: 'Sign-in' });
      expect(within(section).getByRole('switch', { name: 'GitLab sign-up' })).toBe(toggle);
      fireEvent.click(toggle);
      save();
      await waitFor(() => expect(patches(calls)).toHaveLength(1));
      expect(patches(calls)[0].body).toEqual({ 'auth.gitlab_signup_enabled': true });
    });

    it('warns while GitLab sign-in is being turned off and sends false', async () => {
      const { calls } = mockFetch(
        settingsApi(() => json(200, { items: signIn({ on: false }) }), signIn()),
      );
      renderApp('/settings');
      await openSection('Sign-in');
      const toggle = await screen.findByRole('switch', { name: 'GitLab accounts' });
      expect(screen.queryByText(warning)).not.toBeInTheDocument();
      fireEvent.click(toggle);
      expect(screen.getByText(warning)).toBeVisible();
      // Screen readers announce the warning with the switch.
      expect(toggle).toHaveAccessibleDescription(expect.stringContaining(warning));
      fireEvent.click(toggle);
      expect(screen.queryByText(warning)).not.toBeInTheDocument();
      expect(toggle).not.toHaveAccessibleDescription(expect.stringContaining(warning));
      fireEvent.click(toggle);
      save();
      await waitFor(() => expect(patches(calls)).toHaveLength(1));
      expect(patches(calls)[0].body).toEqual({ 'auth.gitlab_login_enabled': false });
    });

    it('warns when a reset may turn GitLab sign-in off', async () => {
      const saved = signIn().map((s) =>
        s.key === 'auth.gitlab_login_enabled'
          ? {
              ...s,
              source: 'ui' as const,
              updated_by: 'local:root',
              updated_at: new Date().toISOString(),
            }
          : s,
      );
      mockFetch(settingsApi(undefined, saved));
      renderApp('/settings');
      await openSection('Sign-in');
      const toggle = await screen.findByRole('switch', { name: 'GitLab accounts' });
      expect(screen.queryByText(warning)).not.toBeInTheDocument();
      fireEvent.click(
        within(toggle.closest<HTMLElement>('[data-setting]')!).getByRole('button', {
          name: 'Reset to environment or default for GitLab accounts',
        }),
      );
      expect(screen.getByText(warning)).toBeVisible();
      expect(toggle).toHaveAccessibleDescription(expect.stringContaining(warning));
      fireEvent.click(screen.getByRole('button', { name: 'Undo GitLab accounts' }));
      expect(screen.queryByText(warning)).not.toBeInTheDocument();
    });

    it('says it is not active yet while the GitLab credentials are missing', async () => {
      mockFetch(settingsApi(undefined, signIn({ configured: false })));
      renderApp('/settings');
      await openSection('Sign-in');
      const toggle = await screen.findByRole('switch', { name: 'GitLab accounts' });
      // The page is still fading in for a moment.
      await waitFor(() => expect(screen.getByText(notActive)).toBeVisible());
      expect(toggle).toHaveAccessibleDescription(expect.stringContaining(notActive));
      // Switched off, there is nothing to activate.
      fireEvent.click(toggle);
      expect(screen.queryByText(notActive)).not.toBeInTheDocument();
    });

    it('says nothing about the credentials while the switch is off', async () => {
      mockFetch(settingsApi(undefined, signIn({ on: false, configured: false })));
      renderApp('/settings');
      await openSection('Sign-in');
      const toggle = await screen.findByRole('switch', { name: 'GitLab accounts' });
      expect(toggle).not.toBeChecked();
      expect(screen.queryByText(notActive)).not.toBeInTheDocument();
      fireEvent.click(toggle);
      await waitFor(() => expect(screen.getByText(notActive)).toBeVisible());
    });

    it('shows a refusal from the server on the switch', async () => {
      const refusal =
        'No administrator could sign in afterwards. Make a local account an administrator first.';
      mockFetch(
        settingsApi(
          () =>
            json(400, {
              error: {
                code: 'invalid_settings',
                message: 'Some settings are not valid.',
                fields: { 'auth.gitlab_login_enabled': refusal },
              },
            }),
          signIn(),
        ),
      );
      renderApp('/settings');
      await openSection('Sign-in');
      const toggle = await screen.findByRole('switch', { name: 'GitLab accounts' });
      fireEvent.click(toggle);
      save();
      const message = await screen.findByText(refusal);
      expect(toggle.getAttribute('aria-describedby')).toContain(message.closest('p')!.id);
      expect(screen.getByText('Nothing was saved.')).toBeVisible();
      expect(toggle).not.toBeChecked();
    });
  });

  it('never shows a secret and sends it only when typed', async () => {
    const { calls } = mockFetch(settingsApi(() => json(200, { items: initial })));
    const { container } = renderApp('/settings');
    const secret = await screen.findByLabelText('Application secret');
    expect(secret).toHaveAttribute('type', 'password');
    expect(secret).toHaveValue('');
    expect(screen.getByText('A value is saved')).toBeVisible();
    expect(secret).toHaveAccessibleDescription(
      'Secret of the GitLab OAuth application. The saved value is never shown.',
    );

    // Saving without typing sends nothing for the secret.
    fireEvent.change(screen.getByLabelText('Idle timeout'), { target: { value: '1h' } });
    save();
    await waitFor(() => expect(patches(calls)).toHaveLength(1));
    expect(patches(calls)[0].body).toEqual({ 'session.idle_timeout': '1h' });
    await waitFor(() => expect(saveBar()).not.toBeInTheDocument());

    fireEvent.change(screen.getByLabelText('Application secret'), {
      target: { value: 'hunter2' },
    });
    save();
    await waitFor(() => expect(patches(calls)).toHaveLength(2));
    expect(patches(calls)[1].body).toEqual({ 'gitlab.client_secret': 'hunter2' });
    await waitFor(() => expect(screen.getByLabelText('Application secret')).toHaveValue(''));
    expect(container.textContent).not.toMatch(/hunter2/);
  });

  it('says when a secret has no value', async () => {
    mockFetch(
      settingsApi(undefined, [
        setting({
          key: 'gitlab.client_secret',
          secret: true,
          value: null,
          is_set: false,
          description: 'Secret of the GitLab OAuth application.',
        }),
      ]),
    );
    renderApp('/settings');
    expect(await screen.findByLabelText('Application secret')).toHaveAttribute(
      'placeholder',
      'Not set',
    );
    expect(screen.getByText('No value saved')).toBeVisible();
  });

  it('places the reset button out of the row flow, so showing it moves nothing', async () => {
    mockFetch(settingsApi());
    renderApp('/settings');
    const url = await screen.findByLabelText('GitLab URL');
    const row = url.closest<HTMLElement>('[data-setting]')!;
    const before = row.className;
    expect(within(row).queryByRole('button', { name: /^Reset/ })).not.toBeInTheDocument();
    fireEvent.change(url, { target: { value: 'https://x.test' } });
    const reset = within(row).getByRole('button', {
      name: 'Reset to environment or default for GitLab URL',
    });
    // Only the changed tint may differ; no padding or grid class does.
    expect(row.className.replace(/ bg-\[[^\]]+\]/, '').trim()).toBe(before.trim());
    const holder = reset.parentElement!;
    expect(holder).toHaveClass('absolute', 'top-3');
    expect(holder.parentElement).toBe(row);
    // 28px under a mouse, 44px under a finger, and the gutter it sits in is
    // wider under a finger so the larger button still covers nothing.
    expect(reset).toHaveClass('!size-7', 'pointer-coarse:!size-11');
    expect(row).toHaveClass('pr-12', 'pointer-coarse:pr-16');
  });

  it('names each reset button after its setting and keeps the tooltip text first', async () => {
    mockFetch(settingsApi());
    renderApp('/settings');
    await openSection('Sessions');
    const reset = screen.getByRole('button', { name: /^Reset to environment or default/ });
    expect(reset).toHaveAccessibleName('Reset to environment or default for Idle timeout');
  });

  it('moves focus to the Undo button of the row after a reset', async () => {
    mockFetch(settingsApi());
    renderApp('/settings');
    await openSection('Sessions');
    const row = screen.getByLabelText('Idle timeout').closest<HTMLElement>('[data-setting]')!;
    const reset = within(row).getByRole('button', {
      name: 'Reset to environment or default for Idle timeout',
    });
    reset.focus();
    fireEvent.click(reset);
    expect(reset).not.toBeInTheDocument();
    expect(within(row).getByRole('button', { name: 'Undo Idle timeout' })).toHaveFocus();
  });

  it('resets a setting by sending null, and the reset can be undone', async () => {
    const { calls } = mockFetch(settingsApi(() => json(200, { items: initial })));
    renderApp('/settings');
    await screen.findByLabelText('Idle timeout');
    const resetIn = (label: string) =>
      within(screen.getByLabelText(label).closest<HTMLElement>('[data-setting]')!).queryByRole(
        'button',
        { name: `Reset to environment or default for ${label}` },
      );
    // Only values saved here, or edited and not saved yet, can be reset.
    expect(resetIn('GitLab URL')).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('GitLab URL'), { target: { value: 'https://x.test' } });
    expect(resetIn('GitLab URL')).toBeInTheDocument();
    // An icon only: its text is for screen readers.
    const shownText = [...resetIn('GitLab URL')!.childNodes]
      .filter((n) => !(n instanceof Element && n.classList.contains('sr-only')))
      .map((n) => n.textContent)
      .join('');
    expect(shownText).toBe('');
    fireEvent.click(screen.getByRole('button', { name: 'Undo GitLab URL' }));
    expect(resetIn('GitLab URL')).not.toBeInTheDocument();
    await openSection('Sessions');
    const reset = () => fireEvent.click(resetIn('Idle timeout')!);
    reset();
    expect(screen.getByText('Resets on save')).toBeVisible();
    expect(saveBar()).toHaveTextContent('1 unsaved change');
    fireEvent.click(screen.getByRole('button', { name: 'Undo Idle timeout' }));
    expect(saveBar()).not.toBeInTheDocument();
    reset();
    save();
    await waitFor(() => expect(patches(calls)).toHaveLength(1));
    expect(patches(calls)[0].body).toEqual({ 'session.idle_timeout': null });
  });

  it('shows field errors from the server next to the fields and keeps the edits', async () => {
    mockFetch(
      settingsApi(() =>
        json(400, {
          error: {
            code: 'invalid_settings',
            message: 'Some settings are not valid.',
            fields: { 'session.idle_timeout': 'Use a duration such as 8h.' },
          },
        }),
      ),
    );
    renderApp('/settings');
    const input = await screen.findByLabelText('Idle timeout');
    fireEvent.change(input, { target: { value: 'soon' } });
    save();
    const message = await screen.findByText('Use a duration such as 8h.');
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input.getAttribute('aria-describedby')).toContain(message.closest('p')!.id);
    expect(input).toHaveValue('soon');
    expect(screen.getByText('Nothing was saved.')).toBeVisible();
    expect(screen.getByText('Fix the settings marked in red, then save again.')).toBeVisible();
    const nav = screen.getByRole('navigation', { name: 'Settings sections' });
    expect(within(nav).getByRole('link', { name: /^Sessions\s?1\s?to fix$/ })).toBeInTheDocument();
    // The edit is kept, still unsaved.
    expect(saveBar()).toHaveTextContent('1 unsaved change');
  });

  it('reports other failures in the save bar and keeps the edits', async () => {
    mockFetch(settingsApi(() => apiError(500, 'internal', 'Something broke.')));
    renderApp('/settings');
    fireEvent.change(await screen.findByLabelText('Idle timeout'), { target: { value: '1h' } });
    save();
    expect(await screen.findByText('Nothing was saved.')).toBeVisible();
    expect(screen.getByText('Something broke.')).toBeVisible();
    expect(screen.getByLabelText('Idle timeout')).toHaveValue('1h');
    expect(saveBar()).toHaveTextContent('1 unsaved change');
  });

  describe('integer settings', () => {
    const retention = setting({
      key: 'retention.days',
      type: 'integer',
      description: 'How many days scan history is kept.',
      value: 90,
      env_var: 'SCANOPSIS_RETENTION_DAYS',
    });
    const withRetention = [...initial, retention];

    it('shows a number input in days with its limits in a Retention section', async () => {
      mockFetch(settingsApi(undefined, withRetention));
      renderApp('/settings');
      await openSection('Retention');
      const input = await screen.findByLabelText('Keep scan history for');
      expect(input).toHaveAttribute('type', 'number');
      expect(input).toHaveAttribute('min', '7');
      expect(input).toHaveAttribute('max', '3650');
      expect(input).toHaveAttribute('step', '1');
      expect(input).toHaveValue(90);
      expect(screen.getByText('days')).toBeVisible();
      expect(screen.getByRole('heading', { level: 2, name: 'Retention' })).toBeInTheDocument();
    });

    it('sends the value as a number', async () => {
      const { calls } = mockFetch(
        settingsApi(() => json(200, { items: withRetention }), withRetention),
      );
      renderApp('/settings');
      fireEvent.change(await screen.findByLabelText('Keep scan history for'), {
        target: { value: '365' },
      });
      save();
      await waitFor(() => expect(patches(calls)).toHaveLength(1));
      expect(patches(calls)[0].body).toEqual({ 'retention.days': 365 });
    });

    it.each(['3', '4000', '', '12.5'])(
      'does not send %j and says which numbers are allowed',
      async (value) => {
        const { calls } = mockFetch(
          settingsApi(() => json(200, { items: withRetention }), withRetention),
        );
        renderApp('/settings');
        const input = await screen.findByLabelText('Keep scan history for');
        fireEvent.change(input, { target: { value } });
        save();
        const message = await screen.findByText('Use a whole number from 7 to 3650.');
        expect(input).toHaveAttribute('aria-invalid', 'true');
        expect(input.getAttribute('aria-describedby')).toContain(message.closest('p')!.id);
        expect(patches(calls)).toHaveLength(0);
        // A new value clears the message.
        fireEvent.change(input, { target: { value: '30' } });
        expect(screen.queryByText('Use a whole number from 7 to 3650.')).not.toBeInTheDocument();
      },
    );

    it('shows a message the server returns for the setting', async () => {
      mockFetch(
        settingsApi(
          () =>
            json(400, {
              error: {
                code: 'invalid_settings',
                message: 'Some settings are not valid.',
                fields: { 'retention.days': 'Must be a whole number from 7 to 3650.' },
              },
            }),
          withRetention,
        ),
      );
      renderApp('/settings');
      const input = await screen.findByLabelText('Keep scan history for');
      fireEvent.change(input, { target: { value: '30' } });
      save();
      // The server's refusal shows the Retention section first.
      await waitFor(() =>
        expect(screen.getByText('Must be a whole number from 7 to 3650.')).toBeVisible(),
      );
      expect(input).toHaveAttribute('aria-invalid', 'true');
    });
  });

  it('tells viewers they need the admin role without requesting settings', async () => {
    const { calls } = mockFetch((call) =>
      call.path === '/api/v1/me'
        ? json(200, makeUser({ role: 'viewer' }))
        : call.path === '/api/v1/setup'
          ? json(200, { required: false })
          : undefined,
    );
    renderApp('/settings');
    expect(await screen.findByText('You need the admin role to see this page.')).toBeVisible();
    expect(calls.some((c) => c.path === '/api/v1/settings')).toBe(false);
    expect(screen.queryByRole('link', { name: 'Settings' })).not.toBeInTheDocument();
  });

  describe('updates', () => {
    const check = setting({
      key: 'updates.check_enabled',
      type: 'boolean',
      description: 'Whether Scanopsis looks daily for a newer version.',
      value: true,
      env_var: 'SCANOPSIS_UPDATE_CHECK_ENABLED',
    });
    const updateStatus = {
      enabled: true,
      current: '0.5.0',
      latest: '0.6.0',
      available: true,
      checked_at: new Date(Date.now() - 3 * 3600 * 1000).toISOString(),
      error: '',
      notes_url: 'https://example.com/releases/0.6.0',
      command: './scripts/upgrade.sh 0.6.0',
    };

    function serve(item: Setting, status: object) {
      mockFetch(async (call) => {
        if (call.path === '/api/v1/updates') return json(200, status);
        return settingsApi(undefined, [item])(call);
      });
    }

    it('shows the version, the newest one and when it was checked', async () => {
      serve(check, updateStatus);
      renderApp('/settings');
      expect(await screen.findByRole('heading', { level: 2, name: 'Updates' })).toBeInTheDocument();
      expect(
        await screen.findByText(
          (_, el) =>
            el?.tagName === 'P' &&
            /^You run 0\.5\.0\. Newest version: 0\.6\.0\. Checked .+ ago\.$/.test(
              el.textContent ?? '',
            ),
        ),
      ).toBeInTheDocument();
      expect(screen.getByRole('switch', { name: 'Check for new versions' })).toBeEnabled();
    });

    it('announces the status line with the switch', async () => {
      serve(check, updateStatus);
      renderApp('/settings');
      await screen.findByText(/^You run 0\.5\.0\. Newest version: 0\.6\.0\./);
      expect(
        screen.getByRole('switch', { name: 'Check for new versions' }),
      ).toHaveAccessibleDescription(/You run 0\.5\.0\. Newest version: 0\.6\.0\. Checked .+ ago\./);
    });

    it('opens the upgrade steps from Settings, for phones without the sidebar notice', async () => {
      serve(check, updateStatus);
      renderApp('/settings');
      fireEvent.click(await screen.findByRole('button', { name: 'Show how to upgrade to 0.6.0' }));
      const dialog = await screen.findByRole('dialog', { name: 'Scanopsis 0.6.0 is available' });
      expect(within(dialog).getByText('./scripts/upgrade.sh 0.6.0')).toBeInTheDocument();
      expect(
        within(dialog).getByText('On the server, in the Scanopsis folder:'),
      ).toBeInTheDocument();
    });

    it('leaves out "You run" when the version is unknown', async () => {
      serve(check, { ...updateStatus, current: '' });
      renderApp('/settings');
      expect(await screen.findByText(/^Newest version: 0\.6\.0\./)).toBeInTheDocument();
      expect(screen.queryByText(/You run/)).not.toBeInTheDocument();
    });

    it('says when the check failed', async () => {
      serve(check, { ...updateStatus, error: 'Could not check for new versions.' });
      renderApp('/settings');
      expect(await screen.findByText('Could not check for new versions.')).toBeInTheDocument();
    });

    it('says when the check is turned off', async () => {
      serve({ ...check, value: false }, { ...updateStatus, enabled: false, latest: '' });
      renderApp('/settings');
      expect(await screen.findByText('Turned off.')).toBeInTheDocument();
    });

    it('disables a switch that the server turned off', async () => {
      serve({ ...check, value: false, locked: true }, { ...updateStatus, enabled: false });
      renderApp('/settings');
      const toggle = await screen.findByRole('switch', { name: 'Check for new versions' });
      expect(toggle).toBeDisabled();
      expect(
        screen.getByText('Turned off on the server with SCANOPSIS_UPDATE_CHECK_ENABLED=false.'),
      ).toBeInTheDocument();
      expect(toggle).toHaveAccessibleDescription(/Turned off on the server/);
    });
  });
});

function mockFetchAndRender() {
  mockFetch(settingsApi());
  return renderApp('/settings');
}
