import { useId, useState, type ReactNode } from "react";
import { sendJSON, toFailure } from "./connector-ui";
import { ManifestDiffGrid, ManifestDiffToolbar, useManifestDiff } from "./manifest-diff-view";
import { useFailureReport, useNotify } from "./notifications";
import { ErrorNotice, useResource, type Failure } from "./request";
import { navigate } from "./router";
import { Button } from "@kukeon/ui";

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
// Once the person has left, the failure is an error toast under the key and title of toast.
export function DocumentEditor({ label, kind, text, stored, toast, applyLabel = "Apply", disabled = false, onText, onApply, onCancel }: {
  label: string;
  kind: string;
  text: string;
  stored?: string;
  toast: { key: string; title: string };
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
  const { shown, report } = useFailureReport();

  async function apply() {
    if (pending) return;
    setPending(true); setError(undefined);
    try { const next = await onApply(text); if (shown.current) navigate(next); } catch (caught) { report(toFailure(caught), toast, setError); } finally { setPending(false); }
  }

  const applyButton = (enabled: boolean) => <Button variant="primary" disabled={pending || disabled || !enabled} onClick={() => void apply()}>{pending ? "Applying…" : applyLabel}</Button>;
  return <div className="document-editor" aria-busy={pending}>
    <label className="field-label" htmlFor={id}>{label}</label>
    <textarea id={id} className="textarea document-text" value={text} readOnly={pending} spellCheck={false} autoComplete="off" autoCapitalize="off" wrap="off" onChange={event => onText(event.target.value)} />
    {error && <ErrorNotice error={error} kind={kind} />}
    <div className="document-editor-actions">
      <Button disabled={pending} onClick={onCancel}>Cancel</Button>
      {stored === undefined ? applyButton(!!text.trim()) : <Button disabled={pending || reviewed === text} onClick={() => { setError(undefined); setReviewed(text); }}>Review changes</Button>}
    </div>
    {stored !== undefined && reviewed === text && <DocumentReview stored={stored} edited={text} actions={changed => <div className="document-editor-actions">{applyButton(changed)}</div>} />}
  </div>;
}

// StoredDocumentEdit is a page's Edit document: the stored document as YAML, read from documentAPI, reviewed as a
// diff and then applied through applyAPI. page is the entity's page, which Cancel and a finished apply open.
export function StoredDocumentEdit({ kind, scope, documentAPI, applyAPI, page, description, revision, onChanged }: {
  kind: string;
  scope: string[];
  documentAPI: string;
  applyAPI: string;
  page: string;
  description: string;
  revision: number;
  onChanged: () => void;
}) {
  const stored = useResource<{ document: string }>(documentAPI, revision);
  // Undefined until the first edit. A refresh then moves only the stored side of the diff, never the edit.
  const [edited, setEdited] = useState<string>();
  const { notify } = useNotify();
  const key = `document:${applyAPI}`;
  async function apply(document: string) {
    const applied = await sendJSON<{ warnings?: string[] }>(applyAPI, { document });
    notify({ key, tone: applied.warnings?.length ? "warning" : "success", title: scope.join(" / "), message: [`${kind} updated.`, ...applied.warnings ?? []].join(" ") });
    onChanged();
    return page;
  }
  // The editor, its diff and its notices sit on the page, not in a panel (#1952): each is a box of its own.
  return <section className="document-edit" aria-label="Edit document"><h2>Edit document</h2>
    <p className="description">Apply replaces the stored {kind}. {description}</p>
    {stored.loading && !stored.data && <p role="status">Loading the stored document…</p>}
    {stored.error && <ErrorNotice error={stored.error} kind={kind} />}
    {stored.data && <DocumentEditor label={`${kind} document (YAML)`} kind={kind} text={edited ?? stored.data.document} stored={stored.data.document} toast={{ key, title: `Apply failed: ${scope.join(" / ")}` }} onText={setEdited} onApply={apply} onCancel={() => { navigate(page); }} />}
  </section>;
}
