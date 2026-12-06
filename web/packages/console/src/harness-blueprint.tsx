import { useState } from "react";
import { Button, Checkbox, Field, Input, Notice, Section, type Fact } from "@kukeon/ui";
import { ErrorNotice, useResource } from "./request";
import { sendJSON, toFailure } from "./connector-ui";
import type { Failure } from "./request";
import { sourcesLink, teamsLink } from "./routes";
import { defaultTogglable, harnessUpdateAPI, harnessUpdateBody, inheritingHarnessTeams, outOfDate, outOfSyncNote, shortCommit, updateSummary } from "./harnesses.mjs";
import type { HarnessOrigin, HarnessUpdate } from "./harnesses.mjs";
import { defaultsAPI, inheritingNote, isDefaultHarness, toggledDefaults } from "./teams.mjs";
import type { DefaultsChange, Sources, TeamSummary } from "./teams.mjs";

// A harness Blueprint on the Blueprints page (#1733): where it was rendered from, Update, and the
// default-harness toggle. kuke team init and kuke harness update write it; Edit document does not.

// OutOfDateBadge marks a harness Blueprint another kuke version rendered.
export function OutOfDateBadge({ origin, running }: { origin: HarnessOrigin | null; running?: string }) {
  if (!outOfDate(origin, running)) return null;
  return <span className="tag harness-out-of-date" title={`Rendered by kuke ${origin?.kukeVersion}; this is kuke ${running}. Update renders it again.`}>out of date</span>;
}

// harnessOriginFacts are the overview's facts for a harness Blueprint's origin.
export function harnessOriginFacts(origin: HarnessOrigin, running?: string): Fact[] {
  return [
    { term: "Source", value: <a className="resource-name" href={sourcesLink(origin.source)}>{origin.source}</a> },
    { term: "Path", value: origin.path, mono: true },
    { term: "Commit", value: origin.commit ? <span title={origin.commit}>{shortCommit(origin.commit)}</span> : "—", mono: true },
    { term: "Kuke version", value: <>{origin.kukeVersion || "—"} <OutOfDateBadge origin={origin} running={running} /></> },
  ];
}

// HarnessUpdatePanel is Update: an optional ref, a preview of the commit and the Configs that go
// OutOfSync, then the update. A failure is shown as kuke reported it; the Blueprint is unchanged.
export function HarnessUpdatePanel({ name, onChanged }: { name: string; onChanged: () => void }) {
  const [ref, setRef] = useState("");
  const [pending, setPending] = useState("");
  const [preview, setPreview] = useState<HarnessUpdate>();
  const [done, setDone] = useState<HarnessUpdate>();
  const [error, setError] = useState<Failure>();
  async function run(dryRun: boolean) {
    if (pending) return;
    setPending(dryRun ? "preview" : "update"); setError(undefined); setDone(undefined);
    try {
      const result = await sendJSON<HarnessUpdate>(harnessUpdateAPI(name, dryRun), harnessUpdateBody(ref));
      if (dryRun) setPreview(result);
      else { setPreview(undefined); setDone(result); onChanged(); }
    } catch (caught) { setError(toFailure(caught)); if (dryRun) setPreview(undefined); } finally { setPending(""); }
  }
  // A form on a resource page (#1952): a Field capped at --form-max and the shared Buttons. The page header holds
  // the page's one filled button, so Update is secondary.
  return <Section title="Update" label="Update harness" className="harness-update">
    <div className="resource-form">
      <p className="description">Renders harness {name} again from its Source and replaces this Blueprint, as <code>kuke harness update {name}</code> does. Configs that use it go OutOfSync.</p>
      <Field label="Ref" hint="Optional: a branch, tag or commit.">
        <Input type="text" value={ref} disabled={!!pending} onChange={event => { setRef(event.target.value); setPreview(undefined); }} />
      </Field>
      <div className="form-actions">
        <Button busy={pending === "preview"} disabled={!!pending} onClick={() => void run(true)}>{pending === "preview" ? "Checking…" : "Preview update"}</Button>
        <Button busy={pending === "update"} disabled={!!pending || !preview} title={preview ? undefined : "Preview the update first"} onClick={() => void run(false)}>{pending === "update" ? "Updating…" : "Update"}</Button>
      </div>
    </div>
      {error && <ErrorNotice error={error} kind="Harness" />}
      {preview && <div role="status" aria-label="Update preview"><p>{updateSummary(preview)}</p><p>{outOfSyncNote(preview)}</p>
        {preview.misfits.length > 0 && <ul className="state-list" aria-label="Configs that no longer fit">{preview.misfits.map(misfit => <li key={misfit.config}><strong>{misfit.config}</strong>: {misfit.reason}</li>)}</ul>}</div>}
      {done && <Notice title={updateSummary(done)}><p>{outOfSyncNote(done)}</p></Notice>}
  </Section>;
}

// DefaultHarnessToggle sets whether a harness is one of the TeamDefaults harnesses, and lists the
// teams that inherit them. shell has none: no team runs an agent on it.
export function DefaultHarnessToggle({ name, sources, revision, onChanged }: { name: string; sources?: Sources; revision: number; onChanged: () => void }) {
  const teams = useResource<{ teams: TeamSummary[] }>(defaultTogglable(name) ? "/teams" : null, revision);
  const [pending, setPending] = useState(false);
  const [change, setChange] = useState<DefaultsChange>();
  const [error, setError] = useState<Failure>();
  // What the box shows from a click until the defaults are read again; a refusal puts it back.
  const [shown, setShown] = useState<boolean>();
  if (!defaultTogglable(name)) return null;
  const inheriting = inheritingHarnessTeams(teams.data?.teams);
  async function toggle(on: boolean) {
    if (pending || !sources) return;
    setPending(true); setError(undefined); setShown(on);
    try { setChange(await sendJSON<DefaultsChange>(defaultsAPI, toggledDefaults(sources, "harness", { name }, on))); onChanged(); } catch (caught) { setShown(undefined); setError(toFailure(caught)); } finally { setPending(false); }
  }
  return <Section title="Defaults" label="Default harness" className="default-harness">
      <Checkbox aria-label={`Default harness ${name}`} checked={shown ?? (!!sources && isDefaultHarness(sources, name))} disabled={pending || !sources} onChange={event => void toggle(event.target.checked)} label="A default harness: teams that inherit the defaults' harnesses run their roles on it." />
      <p className="description">{inheriting.length ? <>Teams inheriting the defaults' harnesses: {inheriting.map((team, i) => <span key={team}>{i > 0 && ", "}<a href={teamsLink(team)}>{team}</a></span>)}.</> : teams.data ? "No stored team inherits the defaults' harnesses." : null}</p>
      {teams.error && <ErrorNotice error={teams.error} kind="Team" />}
      {error && <ErrorNotice error={error} kind="Defaults" />}
      {change && <p role="status">{inheritingNote(change)}</p>}
  </Section>;
}
