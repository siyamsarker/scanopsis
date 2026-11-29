// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { Clock3, Server, Terminal, Upload, Webhook, Workflow, type LucideIcon } from 'lucide-react';

/**
 * Who acted: "local:root" reads "root", a local account. People get their
 * initials; automated actors (CI, SonarQube, the clean-up, the upload
 * endpoint, the server itself) get an icon instead.
 */
export function describeActor(actor: string): { name: string; kind: string; icon?: LucideIcon } {
  const at = actor.indexOf(':');
  const prefix = at >= 0 ? actor.slice(0, at) : actor;
  const rest = at >= 0 ? actor.slice(at + 1) : '';
  switch (prefix) {
    case 'local':
      return { name: rest, kind: 'Local account' };
    case 'gitlab':
      return { name: rest, kind: 'GitLab account' };
    case 'ci':
      return { name: rest, kind: 'GitLab CI pipeline', icon: Workflow };
    case 'sonarqube':
      return {
        name: 'SonarQube',
        kind: rest === 'unknown' ? 'Unverified webhook sender' : 'SonarQube webhook',
        icon: Webhook,
      };
    case 'retention':
      return { name: 'Retention', kind: 'Scheduled clean-up', icon: Clock3 };
    case 'cli':
      return { name: 'Command line', kind: 'Server command line', icon: Terminal };
    case 'ingest':
      return { name: 'Scan upload', kind: 'Upload endpoint', icon: Upload };
    case 'system':
      return { name: 'Scanopsis', kind: 'The server itself', icon: Server };
    default:
      return { name: actor, kind: '' };
  }
}

/**
 * Who acted, in one line: the name and, when there is one, the kind, as
 * "root (Local account)" or "Scanopsis (The server itself)". Every page that
 * names who did something uses it, so an actor reads the same everywhere.
 */
export function actorLabel(actor: string): string {
  const { name, kind } = describeActor(actor);
  return kind ? `${name} (${kind})` : name;
}
