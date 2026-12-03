import { useCallback, useEffect, useRef, useState } from "react";
import { Disclosure } from "@kukeon/ui";
import { sendJSON, toFailure } from "./connector-ui";
import { ManifestDiffGrid, ManifestDiffToolbar, useManifestDiff } from "./manifest-diff-view";
import { useNotify } from "./notifications";
import { ErrorNotice, type Failure } from "./request";
import { CellsFailure, DeclaredCells } from "./team-plan";
import { blueprintUseLabel, cellUpdateLabel, codeOutOfDate, documentLabel, teamsAPI, updateHeadings, updateState } from "./teams.mjs";
import type { UpdateDocument, UpdateHeading, UpdatePreview, UpdateResult } from "./teams.mjs";

// A team's Update (#1849): kuke team update from the team's page. The server previews it, masked, and Apply
// sends back the preview's token, which applies that preview or nothing.

const shortCommit = (commit: string) => commit.slice(0, 7);

function Heading({ heading }: { heading: UpdateHeading }) {
  return <>
    <span>{heading.title}</span>
    <span className="update-versions">
      {!heading.recorded ? "Not recorded" : heading.versions.map(source => <span key={source.name} className="update-version" title={`${source.url}, ${source.ref}: ${source.commit}`}><code>{source.name}</code> <code>{shortCommit(source.commit)}</code></span>)}
    </span>
    {heading.note && <span className="update-heading-note">{heading.note}</span>}
  </>;
}

type Headings = { left: UpdateHeading; right: UpdateHeading };

function DocumentDiff({ doc, headings }: { doc: UpdateDocument; headings: Headings }) {
  const diff = useManifestDiff(doc.before, doc.after);
  // A document on one side only is long and has nothing to compare: it starts closed.
  const [open, setOpen] = useState(doc.action === "update");
  const label = documentLabel(doc);
  return <Disclosure title={label} level={3} className="drift-diff" open={open} onToggle={setOpen}>
    <div className="drift-body">
      <ManifestDiffToolbar diff={diff}>{doc.scope}</ManifestDiffToolbar>
      <ManifestDiffGrid label={`Diff of ${label}`} left={<Heading heading={headings.left} />} right={<Heading heading={headings.right} />} rows={diff.rows} unfold={diff.unfold} />
    </div>
  </Disclosure>;
}

function Items({ title, items }: { title: string; items: string[] }) {
  if (!items.length) return null;
  return <div><h3>{title}</h3><ul className="state-list" aria-label={title}>{items.map(item => <li key={item}>{item}</li>)}</ul></div>;
}

// FileChoice says how the update treats kuketeam.yaml. Only a team that does not record whether it uses the
// file can choose, and only when the repository has one.
function FileChoice({ preview, choosing, disabled, onChoose }: { preview: UpdatePreview; choosing?: boolean; disabled: boolean; onChoose: (use: boolean) => void }) {
  const { recorded, used, found } = preview.file;
  if (recorded) return <p className="description">{used ? <>This team uses its repository's <code>kuketeam.yaml</code>.</> : <>This team does not use its repository's <code>kuketeam.yaml</code>: an update only moves its source versions.</>}</p>;
  if (!found) return <p className="description">The repository has no <code>kuketeam.yaml</code>: this update only moves the team's source versions.</p>;
  return <label className="schema-check"><input type="checkbox" checked={choosing ?? used} disabled={disabled} onChange={event => onChoose(event.target.checked)} /><span>Use the repository's <code>kuketeam.yaml</code>. One was found, and whether this team uses it is not recorded. Applying with this on records it.</span></label>;
}

function Preview({ preview }: { preview: UpdatePreview }) {
  const headings = updateHeadings(preview);
  const state = updateState(preview);
  return <>
    {state === "up-to-date" && <p role="status"><strong>Up to date</strong></p>}
    {state === "commits" && <p role="status">No document changes. Apply records the new commits.</p>}
    {state === "cells" && <p role="status">No document changes. Apply creates the declared cells that are missing.</p>}
    {state === "choice" && <p role="status">No document changes. Apply records whether the team uses <code>kuketeam.yaml</code>.</p>}
    {preview.documents.length
      ? preview.documents.map(doc => <DocumentDiff key={`${doc.kind}/${doc.scope}/${doc.name}`} doc={doc} headings={headings} />)
      : <ManifestDiffGrid label="Versions" left={<Heading heading={headings.left} />} right={<Heading heading={headings.right} />} />}
    <Items title="Other Configs that use a changed blueprint" items={preview.sharedBlueprints.map(blueprintUseLabel)} />
    <Items title="Secrets to create" items={preview.createSecrets} />
    <Items title="Missing secrets" items={preview.missingSecrets} />
    <DeclaredCells cells={preview.cells} title="Declared cells" />
    <Items title="Notes" items={preview.notes} />
  </>;
}

export function TeamUpdatePanel({ name, onClose, onApplied }: { name: string; onClose: () => void; onApplied: (result: UpdateResult) => void }) {
  const [preview, setPreview] = useState<UpdatePreview>();
  const [pending, setPending] = useState<"" | "preview" | "apply">("preview");
  const [error, setError] = useState<Failure>();
  // The choice being loaded, so the checkbox follows the click and not the answer.
  const [choosing, setChoosing] = useState<boolean>();
  const panel = useRef<HTMLElement>(null);
  // Only the latest preview counts, and none once the panel is closed.
  const request = useRef(0);
  const { notify } = useNotify();

  // A changed choice keeps the preview, and the focus in it, until the new one arrives.
  const load = useCallback(async (use: boolean, keep = false) => {
    const current = ++request.current;
    setPending("preview"); setError(undefined);
    if (!keep) setPreview(undefined);
    try {
      // Unticking makes no choice again: it does not record that the team will never use the file.
      const loaded = await sendJSON<UpdatePreview>(teamsAPI(name, "update/preview"), use ? { repositoryFile: true } : {});
      if (request.current === current) setPreview(loaded);
    } catch (caught) {
      if (request.current === current) setError(toFailure(caught));
    } finally {
      if (request.current === current) { setPending(""); setChoosing(undefined); }
    }
  }, [name]);

  useEffect(() => {
    panel.current?.focus();
    void load(false);
    return () => { request.current++; };
  }, [load]);

  async function apply() {
    if (!preview || pending) return;
    const current = request.current;
    setPending("apply"); setError(undefined);
    try {
      const applied = await sendJSON<UpdateResult>(teamsAPI(name, "update"), { token: preview.token });
      notify({ key: `team-update:${name}`, tone: "success", message: `Team ${name} updated.` });
      if (request.current === current) onApplied(applied);
    } catch (caught) {
      const failure = toFailure(caught);
      if (request.current === current) { setError(failure); setPending(""); }
      else notify({ key: `team-update:${name}`, tone: "error", title: `Team not updated: ${name}`, message: failure.message });
    }
  }

  // What the shown preview was asked for, to ask for it again.
  const chosen = !!preview && !preview.file.recorded && preview.file.used;
  const outOfDate = error?.code === codeOutOfDate;
  const applying = pending === "apply";
  const nothing = preview && updateState(preview) === "up-to-date";
  return <section className="panel team-update" aria-label="Update" aria-busy={!!pending} ref={panel} tabIndex={-1}>
    <div className="panel-heading"><h2>Update</h2></div>
    <div className="panel-body team-update-body">
      <p className="description">Compares the stored team with what its source refs point to now, and with its repository's <code>kuketeam.yaml</code> when the team uses it. Apply replaces the stored team, including the edits shown as removed, and creates the declared cells that are missing. It changes no running cell. Sensitive values are masked.</p>
      {pending === "preview" && <p role="status">Reading the team's sources…</p>}
      {preview && <FileChoice preview={preview} choosing={choosing} disabled={applying || outOfDate} onChoose={use => { setChoosing(use); void load(use, true); }} />}
      {preview && <Preview preview={preview} />}
      {outOfDate && <div className="error" role="alert"><strong>This preview is out of date</strong><p>The team, or something its result depends on, changed since the preview was made. Nothing was written. Load a new preview to review the update again.</p></div>}
      {error && !outOfDate && <ErrorNotice error={error} kind="Team" />}
      <div className="team-update-actions">
        <button type="button" disabled={applying} onClick={onClose}>{nothing ? "Close" : "Cancel"}</button>
        {(outOfDate || (error && !preview)) && <button type="button" onClick={() => void load(chosen)}>{outOfDate ? "Load a new preview" : "Try again"}</button>}
        {preview && !nothing && !outOfDate && <button type="button" className="primary-action" disabled={!!pending} onClick={() => void apply()}>{applying ? "Applying…" : "Apply"}</button>}
      </div>
    </div>
  </section>;
}

// UpdatedNotice is an applied update: what was stored, and the running cells that do not have it yet.
export function UpdatedNotice({ updated }: { updated: UpdateResult }) {
  const { result, cells } = updated;
  return <>
  <CellsFailure result={result} />
  <div className="health-sweep-started" role="status" aria-label="Update applied">
    <p>Team <code>{result.team}</code> updated: {result.resources} resources{result.pruned.length ? `; pruned ${result.pruned.join(", ")}` : ""}. No running cell was changed.</p>
    {cells.length
      ? <><p>Running cells that do not have the update yet:</p><ul className="state-list">{cells.map(cell => <li key={cell.cell}><code>{cell.cell}</code>: {cellUpdateLabel(cell)}</li>)}</ul></>
      : <p>No running cell needs a restart.</p>}
    {!!result.missingSecrets.length && <p>Missing secrets: {result.missingSecrets.join(", ")}.</p>}
    {!!result.notes.length && <ul className="description">{result.notes.map(note => <li key={note}>{note}</li>)}</ul>}
    {!!result.warnings?.length && <ul className="description" aria-label="Warnings">{result.warnings.map(warning => <li key={warning}>{warning}</li>)}</ul>}
    <DeclaredCells cells={result.cells} title="Declared cells" />
  </div>
  </>;
}
