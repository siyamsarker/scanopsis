// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { components } from './schema.gen';
import { api, ApiError, toApiError, unwrap, type Me, type Role, type User } from './client';

export const meKey = ['me'] as const;
const usersKey = ['users'] as const;

export const setupKey = ['setup'] as const;

/** The setup status query: whether the first administrator still has to be created. */
export const setupQuery = {
  queryKey: setupKey,
  queryFn: async () => unwrap(await api.GET('/api/v1/setup')),
};

/** Whether the first administrator still has to be created. */
export function useSetupStatus() {
  return useQuery(setupQuery);
}

/** The signed-in user and session state, or null when there is no session (401 is not an error). */
export function useMe() {
  return useQuery({
    queryKey: meKey,
    queryFn: async (): Promise<Me | null> => {
      const result = await api.GET('/api/v1/me');
      if (result.response.status === 401) return null;
      return unwrap(result);
    },
  });
}

export function useAuthMethods() {
  return useQuery({
    queryKey: ['auth-methods'],
    queryFn: async () => unwrap(await api.GET('/api/v1/auth/methods')),
  });
}

/** Users in pages of the server's default size; call fetchNextPage for more. */
export function useUsers() {
  return useInfiniteQuery({
    queryKey: usersKey,
    initialPageParam: 0,
    queryFn: async ({ pageParam }) =>
      unwrap(await api.GET('/api/v1/users', { params: { query: { after: pageParam } } })),
    getNextPageParam: (last) => last.next_after ?? undefined,
  });
}

export function useUpdateUserRole() {
  const queryClient = useQueryClient();
  return useMutation<User, ApiError, { id: number; role: Role }>({
    mutationFn: async ({ id, role }) =>
      unwrap(await api.PATCH('/api/v1/users/{id}', { params: { path: { id } }, body: { role } })),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: usersKey }),
        queryClient.invalidateQueries({ queryKey: meKey }),
      ]);
    },
  });
}

/** Disables (ending every session) or enables a user. */
export function useSetUserDisabled() {
  const queryClient = useQueryClient();
  return useMutation<User, ApiError, { id: number; disabled: boolean }>({
    mutationFn: async ({ id, disabled }) =>
      unwrap(
        await api.PATCH('/api/v1/users/{id}', { params: { path: { id } }, body: { disabled } }),
      ),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: usersKey }),
  });
}

/** Deletes a user with their sessions and recovery codes. */
export function useDeleteUser() {
  const queryClient = useQueryClient();
  return useMutation<void, ApiError, number>({
    mutationFn: async (id) => {
      unwrap(await api.DELETE('/api/v1/users/{id}', { params: { path: { id } } }));
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: usersKey }),
  });
}

export type UserCreate = components['schemas']['UserCreate'];
export type UserWithPassword = components['schemas']['UserWithPassword'];

/** Adds a local account (with a temporary password) or a GitLab user. */
export function useCreateUser() {
  const queryClient = useQueryClient();
  return useMutation<UserWithPassword, ApiError, UserCreate>({
    mutationFn: async (body) => unwrap(await api.POST('/api/v1/users', { body })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: usersKey }),
  });
}

/** Gives a local account a new temporary password and signs it out everywhere. */
export function useResetUserPassword() {
  const queryClient = useQueryClient();
  return useMutation<UserWithPassword, ApiError, number>({
    mutationFn: async (id) =>
      unwrap(await api.POST('/api/v1/users/{id}/password', { params: { path: { id } } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: usersKey }),
  });
}

/** Changes the name and e-mail address of a local account. */
export function useUpdateUserProfile() {
  const queryClient = useQueryClient();
  return useMutation<User, ApiError, { id: number; name: string; email: string }>({
    mutationFn: async ({ id, name, email }) =>
      unwrap(
        await api.PATCH('/api/v1/users/{id}', { params: { path: { id } }, body: { name, email } }),
      ),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: usersKey }),
        queryClient.invalidateQueries({ queryKey: meKey }),
      ]);
    },
  });
}

export function useResetUserMfa() {
  return useMutation<void, ApiError, number>({
    mutationFn: async (id) => {
      unwrap(await api.DELETE('/api/v1/users/{id}/mfa', { params: { path: { id } } }));
    },
  });
}

export type Setting = components['schemas']['Setting'];
export type SettingValue = components['schemas']['SettingUpdate'][string];

const settingsKey = ['settings'] as const;

export type UpdateStatus = components['schemas']['UpdateStatus'];

const updatesRefetchMs = 60 * 60 * 1000;

/** Whether a newer version exists. Admins only: viewers get 403, so they must not ask. */
export function useUpdates(enabled = true) {
  return useQuery({
    enabled,
    queryKey: ['updates'] as const,
    queryFn: async () => unwrap(await api.GET('/api/v1/updates')),
    refetchInterval: updatesRefetchMs,
  });
}

export function useSettings(enabled = true) {
  return useQuery({
    enabled,
    queryKey: settingsKey,
    queryFn: async () => unwrap(await api.GET('/api/v1/settings')).items,
  });
}

/** A rejected settings change, with the problem found for each key. */
export class SettingsValidationError extends ApiError {
  readonly fields: Record<string, string>;

  constructor(base: ApiError, fields: Record<string, string>) {
    super(base.status, base.code, base.message, base.retryAfter);
    this.name = 'SettingsValidationError';
    this.fields = fields;
  }
}

export function useUpdateSettings() {
  const queryClient = useQueryClient();
  return useMutation<Setting[], ApiError, Record<string, SettingValue>>({
    mutationFn: async (changes) => {
      const result = await api.PATCH('/api/v1/settings', { body: changes });
      if (result.response.ok) return result.data!.items;
      const error = toApiError(result.response, result.error);
      const fields = (result.error as { error?: { fields?: unknown } } | undefined)?.error?.fields;
      if (fields && typeof fields === 'object') {
        throw new SettingsValidationError(error, fields as Record<string, string>);
      }
      throw error;
    },
    onSuccess: (items) => {
      queryClient.setQueryData(settingsKey, items);
    },
  });
}

export type MySession = components['schemas']['Session'];

const mySessionsKey = ['me', 'sessions'] as const;

/** The signed-in user's sessions that still work, most recently used first. */
export function useMySessions() {
  return useQuery({
    queryKey: mySessionsKey,
    queryFn: async () => unwrap(await api.GET('/api/v1/me/sessions')).items,
  });
}

/** Ends one other session of the signed-in user. */
export function useEndSession() {
  const queryClient = useQueryClient();
  return useMutation<void, ApiError, number>({
    mutationFn: async (id) => {
      unwrap(await api.DELETE('/api/v1/me/sessions/{id}', { params: { path: { id } } }));
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey: mySessionsKey }),
  });
}

/** Ends every session of the signed-in user except this one; resolves to how many ended. */
export function useEndOtherSessions() {
  const queryClient = useQueryClient();
  return useMutation<number, ApiError, void>({
    mutationFn: async () => unwrap(await api.DELETE('/api/v1/me/sessions')).ended,
    onSettled: () => queryClient.invalidateQueries({ queryKey: mySessionsKey }),
  });
}

/**
 * Changes the signed-in local user's password. The server signs out every
 * other session of the user, so the session list is loaded again.
 */
export function useChangePassword() {
  const queryClient = useQueryClient();
  return useMutation<void, ApiError, { current_password: string; new_password: string }>({
    mutationFn: async (body) => {
      unwrap(await api.POST('/api/v1/me/password', { body }));
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: mySessionsKey }),
  });
}
