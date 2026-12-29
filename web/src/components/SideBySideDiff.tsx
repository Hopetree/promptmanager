import { formatDateTime, type SideBySideDiffCell, type SideBySideDiffRow } from '../pure';
import type { VersionSummary } from '../types';

interface SideBySideDiffProps {
  fromNo: number;
  toNo: number;
  fromVersion: VersionSummary | null;
  toVersion: VersionSummary | null;
  rows: SideBySideDiffRow[];
}

function VersionHead({
  versionNo,
  version,
}: {
  versionNo: number;
  version: VersionSummary | null;
}) {
  return (
    <div className="pm-side-diff-head-cell">
      <span className="pm-side-diff-version">v{versionNo}</span>
      <div className="pm-side-diff-head-text">
        <div className="pm-side-diff-head-title" title={version?.title ?? ''}>
          {version?.title || '—'}
        </div>
        <div className="pm-side-diff-head-meta" title={version?.change_note ?? ''}>
          {version?.change_note || '—'}
          {version === null ? '' : ` · ${formatDateTime(version.created_at)}`}
        </div>
      </div>
    </div>
  );
}

function DiffCell({ cell, side }: { cell: SideBySideDiffCell | null; side: 'left' | 'right' }) {
  if (cell === null) {
    return (
      <div className={`pm-side-diff-cell is-empty is-${side}`}>
        <span className="pm-side-diff-no" />
        <pre className="pm-side-diff-text"> </pre>
      </div>
    );
  }
  return (
    <div className={`pm-side-diff-cell is-${cell.kind} is-${side}`}>
      <span className="pm-side-diff-no">{cell.lineNo}</span>
      <pre className="pm-side-diff-text">{cell.text === '' ? '\u00a0' : cell.text}</pre>
    </div>
  );
}

/** 版本差异的大弹窗左右对照视图：长行自动换行，完整展示变动文本。 */
export default function SideBySideDiff({
  fromNo,
  toNo,
  fromVersion,
  toVersion,
  rows,
}: SideBySideDiffProps) {
  return (
    <div className="pm-side-diff" data-testid="pm-side-diff">
      <div className="pm-side-diff-head">
        <VersionHead versionNo={fromNo} version={fromVersion} />
        <VersionHead versionNo={toNo} version={toVersion} />
      </div>
      <div className="pm-side-diff-body">
        {rows.length === 0 ? (
          <div className="pm-side-diff-empty">两个版本内容一致，没有差异。</div>
        ) : (
          rows.map((row, index) =>
            row.kind === 'hunk' ? (
              <div className="pm-side-diff-hunk" key={`hunk-${String(index)}`}>
                {row.text}
              </div>
            ) : (
              <div className="pm-side-diff-row" key={`row-${String(index)}`}>
                <DiffCell cell={row.left} side="left" />
                <DiffCell cell={row.right} side="right" />
              </div>
            ),
          )
        )}
      </div>
    </div>
  );
}
