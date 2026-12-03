// Copyright 2026 Siyam Sarker
// SPDX-License-Identifier: Apache-2.0

import { ApiError } from '../../api/client';
import { useScanSecrets, type Scan } from '../../api/scan';
import { SeverityMark } from '../../components/SeverityMark';
import { SEVERITY_LABEL, severityKey } from '../../components/severityModel';
import { EmptyState, ErrorState, SkeletonTable } from '../../components/states';
import { lineRange, location } from '../findings/SecretsTab';

const GRID =
  'grid grid-cols-1 gap-y-1 sm:grid-cols-[7rem_minmax(0,1fr)_6rem_6rem] sm:items-center sm:gap-x-4';

/**
 * The secrets one scan found. A source tree scan always lists them; an image
 * scan only when it counted some, so a clean image makes no request.
 */
export function ScanSecrets({ scan }: { scan: Scan }) {
  const wanted = scan.kind === 'secret-fs' || scan.secrets > 0;
  const query = useScanSecrets(scan.id, wanted);
  if (!wanted) return null;

  let body;
  if (query.isError) {
    body = (
      <ErrorState
        compact
        title="The secrets could not be loaded"
        message={query.error instanceof ApiError ? query.error.message : 'Try again in a moment.'}
        onRetry={() => void query.refetch()}
        retrying={query.isFetching}
      />
    );
  } else if (query.isPending) {
    body = <SkeletonTable columns={3} rows={3} />;
  } else if (query.data.items.length === 0) {
    body = (
      <EmptyState
        compact
        art="clean"
        title="No secrets in this scan"
        body="Trivy's secret scan reported nothing for this scan."
      />
    );
  } else {
    body = (
      <div role="table" aria-label="Secrets in this scan">
        <div role="rowgroup" className="max-sm:sr-only">
          <div
            role="row"
            className={`${GRID} border-b border-line px-4 py-2 text-caption font-medium text-text-muted`}
          >
            <span role="columnheader">Severity</span>
            <span role="columnheader">Rule and location</span>
            <span role="columnheader">Category</span>
            <span role="columnheader">Status</span>
          </div>
        </div>
        <div role="rowgroup">
          {query.data.items.map((s) => {
            const sev = severityKey(s.severity);
            return (
              <div
                key={s.id}
                role="row"
                className={`${GRID} border-b border-line/70 px-4 py-3 last:border-b-0 ${s.suppressed ? 'opacity-70' : ''}`}
              >
                <span role="cell" className="flex items-center gap-2">
                  <SeverityMark severity={sev} size={13} />
                  <span className={`tone-${sev} tone-ink text-small font-medium`}>
                    {SEVERITY_LABEL[sev]}
                  </span>
                </span>
                <span role="cell" className="min-w-0">
                  <span className="block font-mono text-body-s font-medium break-all text-text">
                    {s.rule_id}
                  </span>
                  <span
                    className="mt-1 block font-mono text-small break-all text-text-muted"
                    title={location(s.target, s.start_line, s.end_line)}
                  >
                    {s.target}
                    {s.start_line ? (
                      <span className="text-text">:{lineRange(s.start_line, s.end_line)}</span>
                    ) : null}
                  </span>
                </span>
                <span
                  role="cell"
                  className="min-w-0 text-small break-words text-text-muted empty:hidden sm:empty:block"
                >
                  {s.category}
                </span>
                <span role="cell" className="empty:hidden sm:empty:block">
                  {s.suppressed ? <span className="tag">Suppressed</span> : null}
                </span>
              </div>
            );
          })}
        </div>
      </div>
    );
  }

  return (
    <section aria-labelledby="scan-secrets-title" className="mb-10">
      <h2 id="scan-secrets-title" className="pb-4 text-h3 font-semibold tracking-tight text-text">
        Secrets in this scan
      </h2>
      <div className="panel overflow-hidden">{body}</div>
    </section>
  );
}
