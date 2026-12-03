// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { Link } from 'react-router';
import { SeverityMark } from '../../components/SeverityMark';
import { formatExactTime, formatInt, formatShortDate } from '../../format';
import { GATE_NAME, GateGlyph, SEVERITIES, SEVERITY_NAME, type PipelinePoint } from '../../viz';
import { pipelineKey } from './model';

function count(value: number | undefined) {
  return Number.isFinite(value) && (value as number) > 0 ? Math.round(value as number) : 0;
}

/**
 * The pipelines of a window too small for a chart: one row each, newest
 * first, with what the pipeline added and fixed and its quality gate. A row
 * names its branch only when it is not the one the list is scoped to.
 */
export function PipelineList({
  points,
  gitRef,
  scanOf,
}: {
  points: readonly PipelinePoint[];
  /** The branch the list shows; rows on another branch name theirs. "" names every branch. */
  gitRef: string;
  /** The scan to open for a pipeline, by its key (see pipelineKey). */
  scanOf: ReadonlyMap<string, number>;
}) {
  // Newest first; a point without a readable time is left out, as the chart does.
  const rows = points.filter((p) => Number.isFinite(new Date(p.at).getTime())).reverse();
  return (
    <ul aria-label="Pipelines" className="panel divide-y divide-line overflow-hidden">
      {rows.map((p) => {
        const scan = scanOf.get(pipelineKey(p.ref, p.pipelineId));
        const name = `#${p.pipelineId}`;
        const added = SEVERITIES.map((s) => [s, count(p.newBySeverity[s])] as const).filter(
          ([, n]) => n > 0,
        );
        const total = added.reduce((sum, [, n]) => sum + n, 0);
        const fixed = count(p.fixedCount);
        // A first scan with nothing else in its pipeline has no change to show.
        const start = p.baseline === true && total === 0 && fixed === 0;
        return (
          <li
            key={pipelineKey(p.ref, p.pipelineId)}
            className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-2 px-4 py-3 sm:grid-cols-[minmax(0,1fr)_auto_auto]"
          >
            <div className="min-w-0">
              <p className="flex flex-wrap items-baseline gap-x-2.5">
                {scan !== undefined ? (
                  <Link
                    to={`/scans/${scan}`}
                    className="font-mono text-body-s font-semibold text-text underline decoration-line-strong underline-offset-4 hover:decoration-text"
                  >
                    {name}
                  </Link>
                ) : (
                  <span className="font-mono text-body-s font-semibold text-text">{name}</span>
                )}
                {p.baseline ? (
                  <span className="text-caption text-text-muted">first scan</span>
                ) : null}
                <time
                  dateTime={new Date(p.at).toISOString()}
                  title={formatExactTime(p.at)}
                  className="text-caption text-text-muted tabular-nums"
                >
                  {formatShortDate(p.at)}
                </time>
              </p>
              {p.ref !== gitRef ? (
                <p className="mt-0.5 min-w-0 break-all font-mono text-caption text-text-muted">
                  {p.ref}
                </p>
              ) : null}
            </div>
            {start ? (
              <span className="row-span-2 text-body-s text-text-muted sm:row-span-1">
                Starting point
              </span>
            ) : (
              <div className="row-span-2 flex flex-col items-end gap-1 text-body-s tabular-nums sm:row-span-1 sm:flex-row sm:items-center sm:gap-4">
                <span className="inline-flex items-center gap-2">
                  <span className="font-semibold text-text">+{formatInt(total)} new</span>
                  {added.length > 0 ? (
                    <span className="inline-flex items-center gap-1.5 text-caption text-text-muted">
                      {added.map(([s, n]) => (
                        <span key={s} className="inline-flex items-center gap-0.5">
                          <SeverityMark severity={s} size={10} />
                          {formatInt(n)}
                          <span className="sr-only"> {SEVERITY_NAME[s].toLowerCase()}</span>
                        </span>
                      ))}
                    </span>
                  ) : null}
                </span>
                <span className="text-text-muted">
                  <span className="font-semibold text-text">
                    {fixed > 0 ? '−' : ''}
                    {formatInt(fixed)}
                  </span>{' '}
                  fixed
                </span>
              </div>
            )}
            <span className="inline-flex items-center gap-1.5 text-caption text-text-muted sm:text-body-s">
              <GateGlyph gate={p.gate ?? 'none'} size={10} />
              {p.gate ? GATE_NAME[p.gate] : 'No gate result'}
            </span>
          </li>
        );
      })}
    </ul>
  );
}
