// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { useId, useRef, useState, type FormEvent, type RefObject } from 'react';
import { ApiError, type Role, type User } from '../../api/client';
import { describeError } from '../../api/errors';
import {
  useCreateUser,
  useSettings,
  useUpdateUserProfile,
  type UserCreate,
  type UserWithPassword,
} from '../../api/hooks';
import { Spinner } from '../../components/ConfirmDialog';
import { CopyButton } from '../../components/CopyButton';
import { Dialog } from '../../components/Dialog';
import { Select } from '../../components/inputs';
import { toast } from '../../components/Toast';
import { buttonClass, inputClass, monoInputClass } from '../../ui';
import { Problem } from './kit';

/*
 * Dialogs of the Users page: adding a person, showing a temporary password
 * once, and editing the name and e-mail address of a local account.
 */

const roleOptions = [
  { value: 'viewer', label: 'Viewer' },
  { value: 'admin', label: 'Admin' },
];

type Source = 'local' | 'gitlab';
type FieldName = 'username' | 'name' | 'email';

/**
 * The field a refusal of the API is about: by its code and, for a 400, by
 * the start of the message the server writes for each field; null when it
 * is about the request as a whole.
 */
function fieldOf(error: ApiError): FieldName | null {
  if (error.code === 'username_taken') return 'username';
  if (error.status !== 400 || error.code !== 'invalid_request') return null;
  const m = error.message;
  if (m.startsWith('The e-mail address')) return 'email';
  if (m.startsWith('The name')) return 'name';
  if (m.startsWith('The username') || m.startsWith('A GitLab username')) return 'username';
  return null;
}

/**
 * Shows a refusal next to its field when the form shows that field, and in
 * the form's general area otherwise.
 */
function showRefusal(
  error: ApiError,
  shown: FieldName[],
  setErrors: (errors: Partial<Record<FieldName, string>>) => void,
  setFailure: (message: string) => void,
) {
  const field = error instanceof ApiError ? fieldOf(error) : null;
  if (field && shown.includes(field)) {
    setErrors({ [field]: error.message });
  } else {
    setFailure(describeError(error));
  }
}

/** Props that tie an input to its hint and, when there is one, its problem. */
function described(ids: string, id: FieldName, error: string | undefined, hint = true) {
  return {
    id: `${ids}-${id}`,
    'aria-invalid': error ? true : undefined,
    'aria-describedby':
      [hint ? `${ids}-${id}-hint` : '', error ? `${ids}-${id}-error` : '']
        .filter(Boolean)
        .join(' ') || undefined,
  };
}

/** The GitLab URL saved in the settings: '' when none is, undefined while loading. */
function useGitLabURL(enabled: boolean): string | undefined {
  const settings = useSettings(enabled);
  if (!settings.data) return settings.isError ? '' : undefined;
  const url = settings.data.find((s) => s.key === 'gitlab.url')?.value;
  return typeof url === 'string' ? url : '';
}

/**
 * Adds a local account, which gets a temporary password, or a GitLab user by
 * GitLab username, who is tied to the account at the first sign-in. Every
 * new person is a viewer unless the role says otherwise.
 */
export function AddPersonDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Called with a new local account and its temporary password. */
  onCreated: (created: UserWithPassword) => void;
}) {
  const create = useCreateUser();
  const gitlabURL = useGitLabURL(open);
  const ids = useId();
  const usernameInput = useRef<HTMLInputElement>(null);
  const [source, setSource] = useState<Source>('local');
  const [username, setUsername] = useState('');
  const [role, setRole] = useState<Role>('viewer');
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [errors, setErrors] = useState<Partial<Record<FieldName, string>>>({});
  const [failure, setFailure] = useState('');
  const gitlabReady = Boolean(gitlabURL);

  function reset() {
    setSource('local');
    setUsername('');
    setRole('viewer');
    setName('');
    setEmail('');
    setErrors({});
    setFailure('');
    create.reset();
  }

  function close() {
    reset();
    onOpenChange(false);
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    setFailure('');
    if (!username.trim()) {
      setErrors({ username: 'Enter a username.' });
      usernameInput.current?.focus();
      return;
    }
    setErrors({});
    const body: UserCreate = { source, username: username.trim(), role };
    if (source === 'local') {
      body.name = name.trim();
      body.email = email.trim();
    }
    create.mutate(body, {
      onSuccess: (created) => {
        reset();
        onOpenChange(false);
        if (created.temporary_password) {
          onCreated(created);
          return;
        }
        toast.success('GitLab user added', {
          description: `${created.user.username} gets access at the first sign-in with GitLab.`,
        });
      },
      onError: (error) =>
        showRefusal(
          error,
          source === 'local' ? ['username', 'name', 'email'] : ['username'],
          setErrors,
          setFailure,
        ),
    });
  }

  const sourceOption = (value: Source, title: string, hint: string, disabled = false) => {
    const reasonId = `${ids}-${value}-reason`;
    return (
      <div
        className={`rounded-inner border px-3 py-2.5 transition-colors duration-micro ${
          source === value ? 'border-brand bg-wash' : 'border-line'
        } ${disabled ? 'opacity-70' : ''}`}
      >
        <label className={`flex gap-3 ${disabled ? 'cursor-not-allowed' : 'cursor-pointer'}`}>
          <input
            type="radio"
            name={`${ids}-source`}
            value={value}
            checked={source === value}
            disabled={disabled}
            aria-describedby={disabled ? reasonId : undefined}
            onChange={() => {
              setSource(value);
              setErrors({});
            }}
            className="mt-1 size-4 shrink-0 accent-(--brand)"
          />
          <span className="min-w-0">
            <span className="block text-body-s font-medium text-text">{title}</span>
            <span className="block text-caption text-text-muted">{hint}</span>
          </span>
        </label>
        {disabled && gitlabURL === '' ? (
          <p id={reasonId} className="mt-1.5 pl-7 text-caption text-text-muted">
            Save the GitLab URL on the Settings page first.
          </p>
        ) : null}
      </div>
    );
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (create.isPending) return;
        if (!next) reset();
        onOpenChange(next);
      }}
      title="Add a person"
      description="They are a viewer unless you choose otherwise. You can change the role at any time."
      modalStrict
      onOpenAutoFocus={(event) => {
        event.preventDefault();
        usernameInput.current?.focus();
      }}
      footer={
        <>
          <button
            type="button"
            className={buttonClass('secondary')}
            disabled={create.isPending}
            onClick={close}
          >
            Cancel
          </button>
          <button
            type="submit"
            form={`${ids}-form`}
            className={buttonClass('primary')}
            disabled={create.isPending}
            aria-busy={create.isPending || undefined}
          >
            {create.isPending ? <Spinner /> : null}
            Add person
          </button>
        </>
      }
    >
      <form id={`${ids}-form`} onSubmit={submit} noValidate className="flex flex-col gap-4">
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-2 text-body-s font-medium text-text">Account type</legend>
          {sourceOption('local', 'Local account', 'Signs in with a username and a password.')}
          {sourceOption(
            'gitlab',
            'GitLab user',
            'Signs in with GitLab. Added by GitLab username.',
            !gitlabReady,
          )}
        </fieldset>
        <div className="flex flex-col gap-1.5">
          <label htmlFor={`${ids}-username`} className="text-body-s font-medium text-text">
            {source === 'gitlab' ? 'GitLab username' : 'Username'}
          </label>
          <input
            {...described(ids, 'username', errors.username)}
            ref={usernameInput}
            className={monoInputClass}
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder={source === 'gitlab' ? 'alice' : 'bob'}
            autoComplete="off"
            spellCheck={false}
            autoCapitalize="off"
          />
          <p id={`${ids}-username-hint`} className="text-caption text-text-muted">
            {source === 'gitlab'
              ? 'Use the username they have in GitLab now: whoever first signs in with this username gets the account. Add people shortly before they sign in.'
              : 'Used to sign in, exactly as written.'}
          </p>
          {errors.username ? (
            <Problem id={`${ids}-username-error`}>{errors.username}</Problem>
          ) : null}
        </div>
        <Select
          label="Role"
          value={role}
          onChange={(next) => setRole(next as Role)}
          options={roleOptions}
        />
        {source === 'local' ? (
          <ProfileFields
            ids={ids}
            name={name}
            email={email}
            onName={setName}
            onEmail={setEmail}
            errors={errors}
          />
        ) : (
          <p className="text-caption text-text-muted">
            GitLab provides their name and e-mail address at the first sign-in.
          </p>
        )}
        {failure ? <Problem>{failure}</Problem> : null}
      </form>
    </Dialog>
  );
}

/** The optional name and e-mail address of a local account. */
function ProfileFields({
  ids,
  name,
  email,
  onName,
  onEmail,
  errors,
  nameRef,
}: {
  ids: string;
  name: string;
  email: string;
  onName: (value: string) => void;
  onEmail: (value: string) => void;
  errors: Partial<Record<FieldName, string>>;
  /** Lets the dialog put focus on the name when it opens. */
  nameRef?: RefObject<HTMLInputElement | null>;
}) {
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <div className="flex flex-col gap-1.5">
        <label htmlFor={`${ids}-name`} className="text-body-s font-medium text-text">
          Name <span className="font-normal text-text-faint">optional</span>
        </label>
        <input
          {...described(ids, 'name', errors.name, false)}
          ref={nameRef}
          className={inputClass}
          value={name}
          onChange={(e) => onName(e.target.value)}
          placeholder="Alice Example"
          autoComplete="off"
        />
        {errors.name ? <Problem id={`${ids}-name-error`}>{errors.name}</Problem> : null}
      </div>
      <div className="flex flex-col gap-1.5">
        <label htmlFor={`${ids}-email`} className="text-body-s font-medium text-text">
          E-mail address <span className="font-normal text-text-faint">optional</span>
        </label>
        <input
          {...described(ids, 'email', errors.email, false)}
          type="email"
          className={inputClass}
          value={email}
          onChange={(e) => onEmail(e.target.value)}
          placeholder="alice@example.com"
          autoComplete="off"
          spellCheck={false}
        />
        {errors.email ? <Problem id={`${ids}-email-error`}>{errors.email}</Problem> : null}
      </div>
    </div>
  );
}

/**
 * Shows a temporary password once. It closes only with Done: not with
 * Escape or a click outside, so the password is not lost by accident.
 */
export function TemporaryPasswordDialog({
  username,
  password,
  reset = false,
  onDone,
}: {
  username: string;
  password: string;
  /** The password replaced the account's password, rather than starting a new account. */
  reset?: boolean;
  onDone: () => void;
}) {
  return (
    <Dialog
      open
      hideClose
      modalStrict
      onOpenChange={() => undefined}
      onEscapeKeyDown={(event) => event.preventDefault()}
      title={`Temporary password for ${username}`}
      description="Give it to them in a safe way. It is not shown again."
      footer={
        <button type="button" className={buttonClass('primary')} onClick={onDone}>
          Done
        </button>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-3 rounded-inner border border-line bg-sunken px-3 py-2.5">
          <p className="min-w-0 flex-1 font-mono text-body break-all text-text select-all">
            {password}
          </p>
          <CopyButton text={password} label="Copy password" />
        </div>
        <p>
          {reset
            ? `${username} was signed out everywhere and must choose a new password at the next sign-in.`
            : `At the first sign-in, ${username} sets up two-factor sign-in and then chooses a new password.`}
        </p>
      </div>
    </Dialog>
  );
}

/** Edits the name and e-mail address of a local account. */
export function EditProfileDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const update = useUpdateUserProfile();
  const ids = useId();
  const nameInput = useRef<HTMLInputElement>(null);
  const [name, setName] = useState(user.name);
  const [email, setEmail] = useState(user.email);
  const [errors, setErrors] = useState<Partial<Record<FieldName, string>>>({});
  const [failure, setFailure] = useState('');

  function submit(event: FormEvent) {
    event.preventDefault();
    setErrors({});
    setFailure('');
    update.mutate(
      { id: user.id, name: name.trim(), email: email.trim() },
      {
        onSuccess: (saved) => {
          toast.success('Details saved', {
            description: `${saved.username} is now shown as ${saved.name || saved.username}.`,
          });
          onClose();
        },
        onError: (error) => showRefusal(error, ['name', 'email'], setErrors, setFailure),
      },
    );
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next && !update.isPending) onClose();
      }}
      title={`Edit ${user.username}`}
      description="The name and e-mail address shown on the Users page and the Account page."
      modalStrict
      onOpenAutoFocus={(event) => {
        event.preventDefault();
        nameInput.current?.focus();
      }}
      footer={
        <>
          <button
            type="button"
            className={buttonClass('secondary')}
            disabled={update.isPending}
            onClick={onClose}
          >
            Cancel
          </button>
          <button
            type="submit"
            form={`${ids}-form`}
            className={buttonClass('primary')}
            disabled={update.isPending}
            aria-busy={update.isPending || undefined}
          >
            {update.isPending ? <Spinner /> : null}
            Save
          </button>
        </>
      }
    >
      <form id={`${ids}-form`} onSubmit={submit} noValidate className="flex flex-col gap-4">
        <ProfileFields
          ids={ids}
          name={name}
          email={email}
          onName={setName}
          onEmail={setEmail}
          errors={errors}
          nameRef={nameInput}
        />
        {failure ? <Problem>{failure}</Problem> : null}
      </form>
    </Dialog>
  );
}
