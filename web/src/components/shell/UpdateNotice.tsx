// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { ArrowUpCircle } from 'lucide-react';
import { useState } from 'react';
import { useUpdates, type UpdateStatus } from '../../api/hooks';
import { iconButtonClass, linkClass } from '../../ui';
import { CopyButton } from '../CopyButton';
import { Dialog } from '../Dialog';
import { Tooltip } from '../Tooltip';

/** The upgrade guide on the branch of the newest version. */
const versionsGuide = (latest: string) =>
  `https://github.com/siyamsarker/scanopsis/blob/release/${latest}/docs/versions.md`;

/** The name of the notice and of its dialog. */
export const updateName = (status: UpdateStatus) => `Scanopsis ${status.latest} is available`;

/** The steps to upgrade: version, release notes, the command and what it does. */
export function UpdateDialog({
  status,
  open,
  onOpenChange,
}: {
  status: UpdateStatus;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={updateName(status)}>
      <div className="flex flex-col gap-3">
        {status.current ? <p>You run {status.current}.</p> : null}
        {status.notes_url ? (
          <p>
            <a href={status.notes_url} target="_blank" rel="noreferrer" className={linkClass}>
              Read what changes
            </a>
          </p>
        ) : null}
        <p>On the server, in the Scanopsis folder:</p>
        <pre className="overflow-x-auto rounded-inner border border-line bg-sunken p-3 font-mono text-small text-text">
          <code>{status.command}</code>
        </pre>
        <div>
          <CopyButton text={status.command} label="Copy command" />
        </div>
        <p>It builds the new version, backs up, switches and checks it.</p>
        <p>
          <a
            href={`${versionsGuide(status.latest)}#upgrade-with-one-command`}
            target="_blank"
            rel="noreferrer"
            className={linkClass}
          >
            Upgrade guide
          </a>
        </p>
        <p className="text-body-s text-text-muted">
          With docker run or Podman, follow{' '}
          <a
            href={`${versionsGuide(status.latest)}#upgrade-by-hand`}
            target="_blank"
            rel="noreferrer"
            className={linkClass}
          >
            the steps by hand
          </a>
          .
        </p>
      </div>
    </Dialog>
  );
}

/**
 * A quiet line above the account menu when a newer version exists. It is
 * information, not a fault, so it uses the plain surface and the brand accent.
 * Render it for admins only: the endpoint answers viewers with 403.
 */
export function UpdateNotice({ collapsed = false }: { collapsed?: boolean }) {
  const updates = useUpdates();
  const [open, setOpen] = useState(false);
  const status = updates.data;
  if (!status || !status.available || status.error) return null;

  const name = updateName(status);
  return (
    <>
      {collapsed ? (
        <Tooltip content={name} side="right">
          <button
            type="button"
            aria-label={name}
            onClick={() => setOpen(true)}
            className={`${iconButtonClass('ghost', 'md')} mx-auto text-brand`}
          >
            <ArrowUpCircle size={18} strokeWidth={1.75} aria-hidden="true" />
          </button>
        </Tooltip>
      ) : (
        <button
          type="button"
          onClick={() => setOpen(true)}
          className="flex min-h-10 w-full items-center gap-2.5 rounded-inner border border-line bg-sunken px-3 text-left text-body-s text-text-muted transition-[border-color,color] duration-micro hover:border-line-strong hover:text-text"
        >
          <ArrowUpCircle
            size={16}
            strokeWidth={1.75}
            aria-hidden="true"
            className="shrink-0 text-brand"
          />
          <span className="min-w-0 flex-1">{name}</span>
        </button>
      )}
      <UpdateDialog status={status} open={open} onOpenChange={setOpen} />
    </>
  );
}
