import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { toFailure } from "./connector-ui";
import { ManifestDiffGrid, ManifestDiffToolbar, useManifestDiff } from "./manifest-diff-view";
import { ErrorNotice, type Failure } from "./request";
import { navigate } from "./router";

// DocumentReview is the diff Apply is offered with.
function DocumentReview({ stored, edited, actions }: { stored: string; edited: string; actions: (changed: boolean) => ReactNode }) {
  const diff = useManifestDiff(stored, edited);
  return <section className="document-review" aria-label="Changes">
    {diff.changed
      ? <><ManifestDiffToolbar diff={diff}>Changes to apply</ManifestDiffToolbar><ManifestDiffGrid label="Document changes" left="Stored" right="Edited" rows={diff.rows} unfold={diff.unfold} /></>
      : <p className="description" role="status">The document has no changes.</p>}
    {actions(diff.changed)}
  </section>;
}

// DocumentEditor edits a document as YAML text, which only the server parses. The caller holds the text. Given
// the stored document, Apply is offered only under the diff of the text as it now is; without one the document
// is new and there is nothing to compare. onApply resolves to the page to open next, which a person who left in
// the meantime is not taken to. It rejects with the server's failure, which is shown as it is, and the text is kept.
export function DocumentEditor({ label, kind, text, stored, applyLabel = "Apply", disabled = false, onText, onApply, onCancel }: {
  label: string;
  kind: string;
  text: string;
  stored?: string;
  applyLabel?: string;
  disabled?: boolean;
  onText: (text: string) => void;
  onApply: (text: string) => Promise<string>;
  onCancel: () => void;
}) {
  const id = useId();
  // The text Review changes was last pressed on; any edit after it closes the review.
  const [reviewed, setReviewed] = useState<string>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  const shown = useRef(false);
  useEffect(() => { shown.current = true; return () => { shown.current = false; }; }, []);

  async function apply() {
    if (pending) return;
    setPending(true); setError(undefined);
    try { const next = await onApply(text); if (shown.current) navigate(next); } catch (caught) { setError(toFailure(caught)); } finally { setPending(false); }
  }

  const applyButton = (enabled: boolean) => <button type="button" className="primary-action" disabled={pending || disabled || !enabled} onClick={() => void apply()}>{pending ? "Applying…" : applyLabel}</button>;
  return <div className="document-editor" aria-busy={pending}>
    <label htmlFor={id}>{label}</label>
    <textarea id={id} value={text} readOnly={pending} spellCheck={false} autoComplete="off" autoCapitalize="off" wrap="off" onChange={event => onText(event.target.value)} />
    {error && <ErrorNotice error={error} kind={kind} />}
    <div className="document-editor-actions">
      <button type="button" disabled={pending} onClick={onCancel}>Cancel</button>
      {stored === undefined ? applyButton(!!text.trim()) : <button type="button" disabled={pending || reviewed === text} onClick={() => { setError(undefined); setReviewed(text); }}>Review changes</button>}
    </div>
    {stored !== undefined && reviewed === text && <DocumentReview stored={stored} edited={text} actions={changed => <div className="document-editor-actions">{applyButton(changed)}</div>} />}
  </div>;
}
