import { useEffect, useRef, useState } from "react";
import { Disclosure } from "@kukeon/ui";
import { blockingConnectors, connectorTitle, responseWarnings } from "./connectors.mjs";
import { createFailureTitle, newRequestId, postCell, postShell, readCreated, readInterval, settledCell, type Coordinates, type CreateFailure, type Creation, type ShellFailure } from "./create-cell";
import type { RealmImage } from "./images";
import type { Doc, InventoryResource } from "./inventory";
import { NewAgentPage, type AgentAnswers, type CreatedAgent } from "./new-agent";
import { AdvancedSection, BlueprintStatus, ConfigPreview, ConnectorSection, EnvironmentSection, requestConfigCell, TargetFields, useConfigOptions, type CreatedOptions, type Preview } from "./new-cell";
import { cellNameError, commonImages, createdBy, defaultCommand, defaultTarget, lacksGit, nextName, optionSummary, realmImages, resolveTeamAgent, shellContainer, shellPrefix, shellRequest, teamAgentTree, type NewOption } from "./new-entry.mjs";
import { ChoiceCards, StepFrame } from "./new-steps";
import { useFailureReport } from "./notifications";
import { ErrorNotice, useResource } from "./request";
import { catalogPageLink, manualCellLink, newLink, resourceLink, teamsLink } from "./routes";
import { SourcePicker } from "./source-picks";
import { useSettings } from "./settings";
import { StartingScreen } from "./starting-screen";
import type { Theme } from "./terminal";

// The New page (#1854): the one entry point for running cells. #/new is the chooser, #/new/<option> one
// path, each a short sequence of steps that ends in a created, started and attached cell. The full forms
// (new-cell.tsx) are the advanced pages behind Full specification and Create Cell from this Config; the Team
// agent path shows the From Config form's options inline (#1901).

type OnCellCreated = (cell: Doc, options: CreatedOptions) => void;

const options: { option: NewOption; title: string; description: string }[] = [
  { option: "standalone", title: "Standalone agent", description: "An agent of its own, with no team, cloning the Sources you pick." },
  { option: "team", title: "Team agent", description: "An agent in a role of one of your teams." },
  { option: "shell", title: "Shell", description: "A plain interactive container from any image, cloning the Sources you pick." },
];

function Chooser() {
  return <nav className="agent-cards new-options" aria-label="What to start">{options.map(item =>
    <a key={item.option} className="agent-card new-option panel" href={newLink(item.option)}><strong>{item.title}</strong><span className="description">{item.description}</span></a>)}</nav>;
}

type TeamAnswers = { step: number; team: string; role: string; harness: string; name: string };

// The Team agent path creates its cell with the Config's defaults. Its last step holds More options (#1901):
// the From Config form's sections for the picked Config, collapsed and summed up, so a cell differs from its
// Config without leaving the page. Create sends what the From Config form sends for the same values.
function TeamAgent({ revision, inventory, answers, onAnswers, onCreated, onChanged }: {
  revision: number; inventory: InventoryResource; answers: TeamAnswers;
  onAnswers: (patch: Partial<TeamAnswers>) => void; onCreated: OnCellCreated; onChanged: () => void;
}) {
  const configs = useResource<Doc[]>("/catalog/configs", revision);
  const [pending, setPending] = useState(false);
  const [previewing, setPreviewing] = useState(false);
  const [previewError, setPreviewError] = useState("");
  const [failure, setFailure] = useState<CreateFailure>();
  const [moreOpen, setMoreOpen] = useState(false);
  const connectorPicks = useRef<HTMLDivElement>(null);
  const { shown, report } = useFailureReport();
  const tree = teamAgentTree(configs.data);
  const picked = resolveTeamAgent(tree, answers);
  const { config } = picked;
  const meta = config?.metadata;
  // Changing team, role or harness (and so the Config) starts every option over.
  const options = useConfigOptions(revision, inventory, meta, { clearOnConfigChange: true });
  // The Config's own read has the connector picks applied; until it loads, the list's status stands.
  const blocking = [...new Set((options.detail.data ? options.unresolved : blockingConnectors(config)).map(connectorTitle))];
  const nameError = cellNameError(answers.name);
  const rows = inventory.data?.rows;
  const busy = pending || previewing;
  // Untouched options send today's request; a changed one is checked as the From Config form checks it.
  const optionsReady = !options.setCount || (options.ready && !options.previewBlocked);
  const answer = (patch: Partial<TeamAnswers>) => { setFailure(undefined); if (patch.name !== undefined) options.changed(); onAnswers(patch); };
  // A connector that blocks opens More options at its picks, so the fix is in view.
  function showConnectors() {
    setMoreOpen(true); options.setConnectorsOpen(true);
    window.requestAnimationFrame(() => connectorPicks.current?.scrollIntoView({ block: "nearest" }));
  }
  const blocked = blocking.length > 0;
  const { setConnectorsOpen } = options;
  useEffect(() => { if (blocked) { setMoreOpen(true); setConnectorsOpen(true); } }, [blocked, setConnectorsOpen]);
  async function create() {
    if (!meta || !rows || busy) return;
    setPending(true); setFailure(undefined);
    try {
      const cell = await postCell("/cells/from-config/create", options.request(answers.name, true));
      onCreated(cell, { start: true, attach: true, shown: shown.current, warnings: responseWarnings(cell) });
    } catch (error) {
      const failed = error as CreateFailure;
      const subject = answers.name.trim() || meta.name;
      report(failed, { key: `cell-create:${subject}`, title: `${createFailureTitle(failed.unconfirmed)}: ${subject}` }, setFailure);
      if (failed.code === "connector_unresolved" || failed.code === "connector_invalid") { options.setSaved(value => value + 1); showConnectors(); }
      onChanged();
    } finally { setPending(false); }
  }
  async function preview() {
    if (!meta || busy) return;
    setPreviewing(true); setPreviewError("");
    try {
      options.setPreview(await requestConfigCell(false, options.request(answers.name, false), () => { options.setSaved(value => value + 1); showConnectors(); }) as Preview);
    } catch (error) {
      setPreviewError(error instanceof Error ? error.message : "The request could not reach the web server.");
    } finally { setPreviewing(false); }
  }
  const connectorFailure = failure?.code === "connector_unresolved" || failure?.code === "connector_invalid";
  const { detail } = options;
  const more = meta && <Disclosure className="new-path-options" label="More options" title="More options" level={3} open={moreOpen} onToggle={setMoreOpen} summary={optionSummary(options.setCount)}
    badge={blocked ? <span className="badge needs-connector">Needs connector: {blocking.join(", ")}</span> : undefined}><div className="panel-body creation-form">
    <p className="description">What the From Config form offers for Config <code>{meta.name}</code>, for this cell only.</p>
    {detail.loading && !detail.data && <p role="status">Loading CellConfig details…</p>}
    {detail.error && <div className="error" role="alert"><strong>CellConfig details unavailable</strong><p>{detail.error.message}</p></div>}
    {detail.data && <BlueprintStatus options={options} />}
    <TargetFields options={options} inventory={inventory} pending={busy} />
    <div ref={connectorPicks}><ConnectorSection options={options} pending={busy} /></div>
    <EnvironmentSection options={options} pending={busy} />
    <AdvancedSection options={options} pending={busy} />
    {previewError && <p className="error" role="alert">{previewError}</p>}{previewing && <p role="status">Preparing preview…</p>}
    <ConfigPreview options={options} />
    <div className="form-actions"><button type="button" disabled={busy || !options.ready} onClick={() => void preview()}>{options.preview ? "Refresh preview" : "Preview Cell"}</button></div>
  </div></Disclosure>;
  const steps = [
    { title: "Team", ready: !!picked.team, content: <>
      {configs.loading && !configs.data && <p role="status">Loading teams…</p>}
      {configs.error && <ErrorNotice error={configs.error} kind="Config" />}
      {configs.data && !tree.length && <div className="empty-state" role="note"><h3>No team agents</h3><p>No team has an agent to start. Create or apply a team on the <a href={teamsLink()}>Teams</a> page.</p></div>}
      {tree.length > 0 && <ChoiceCards legend="Team" name="new-team-name" value={picked.team} disabled={busy} onChange={team => answer({ team })} options={tree.map(item => ({ value: item.team, title: item.team }))} />}
    </> },
    { title: "Role", ready: !!picked.role, content: <ChoiceCards legend="Role" name="new-team-role" value={picked.role} disabled={busy} onChange={role => answer({ role })} options={picked.roles.map(item => ({ value: item.role, title: item.role }))} /> },
    { title: "Harness", ready: !!config, content: <ChoiceCards legend="Harness" name="new-team-harness" value={picked.harness} disabled={busy} onChange={harness => answer({ harness })} options={picked.harnesses.map(item => ({ value: item.harness, title: item.harness, detail: item.config.metadata.name }))} /> },
    { title: "Name", ready: !nameError && !blocked && !!rows && optionsReady, content: <>
      <p className="config-summary">Config <code>{meta?.name}</code></p>
      <label>Cell name (optional)<input type="text" value={answers.name} disabled={busy} aria-invalid={!!nameError} onChange={event => answer({ name: event.target.value })} /><small>Leave blank to let kukeon pick a name.</small></label>
      {nameError && <p className="field-error" role="alert">{nameError}</p>}
      {blocked && <p className="field-error" role="alert">This agent needs a connector that does not resolve: {blocking.join(", ")}. Pick an identity for it under More options.</p>}
    </> },
  ];
  return <StepFrame label="Team agent" steps={steps} step={answers.step} onStep={step => onAnswers({ step })} pending={busy} onCreate={() => void create()} options={more}
    intro="An agent in a role of one of your teams, created with its Config's defaults unless More options changes them.">
    {failure && <div className="error" role="alert"><strong>{connectorFailure ? "A connector does not resolve" : createFailureTitle(failure.unconfirmed)}</strong><p>{failure.message}</p>{connectorFailure && <p>Pick an identity for it under More options.</p>}</div>}
  </StepFrame>;
}

const otherImage = "other";
// source is "other" for a typed reference, else the picked image. command and name are undefined until
// the operator types: they then follow the image. sources are the picked stored Sources, in the order
// picked, and project the one of them the shell starts in (#1917).
type ShellAnswers = { step: number; source: string; typed: string; command?: string; name?: string; sources?: string[]; project?: string };
// A failed Shell create: the cell when it is known, and the Config with the step that failed once it was stored.
type ShellCreateFailure = ShellFailure & { cell?: string[] };
const configScope = (c: Coordinates) => [c.realm, c.space, c.stack, c.name].filter((part): part is string => !!part);
const shellStepText: Record<string, string> = { "create-cell": "creating its cell", "start-cell": "starting its cell" };
const shellFailureTitle = (failure: ShellCreateFailure) => failure.step && failure.config ? "Shell stored, but not started" : failure.cell ? "Cell creation failed" : createFailureTitle(failure.unconfirmed);
const shellFailureText = (failure: ShellCreateFailure) => failure.step && failure.config ? `Config ${failure.config.name} was stored; ${shellStepText[failure.step] ?? failure.step} failed: ${failure.message}` : failure.message;

function Shell({ revision, inventory, theme, answers, onAnswers, onCreated, onChanged }: {
  revision: number; inventory: InventoryResource; theme: Theme; answers: ShellAnswers;
  onAnswers: (patch: Partial<ShellAnswers>) => void; onCreated: OnCellCreated; onChanged: () => void;
}) {
  const [settings] = useSettings();
  const rows = inventory.data?.rows;
  const target = rows && defaultTarget(rows);
  const realm = target?.realm;
  const declared = useResource<RealmImage[]>(realm ? `/realms/${encodeURIComponent(realm)}/images` : null, revision);
  const stored = useResource<{ images: { name: string }[] }>(realm ? `/realms/${encodeURIComponent(realm)}/image-inventory` : null, revision);
  const inRealm = realmImages(declared.data, stored.data?.images);
  const [failure, setFailure] = useState<ShellCreateFailure>();
  const { shown, report } = useFailureReport();
  // The cell being created. kukeond pulls the image inside the create request, so the cell is read
  // meanwhile and its starting screen, which shows the pull (#1845), opens once it is Pending.
  const [creating, setCreating] = useState<Creation>();
  const [screen, setScreen] = useState(false);
  const seen = useRef(false);
  const pending = !!creating;
  useEffect(() => {
    if (!creating) return undefined;
    let stopped = false;
    let timer = 0;
    const read = async () => {
      const cell = await readCreated(creating);
      if (stopped) return;
      if (cell?.status?.state === "Pending") { seen.current = true; setScreen(true); return; }
      timer = window.setTimeout(() => void read(), readInterval);
    };
    // A stored image is ready within a moment: the first read waits, so its screen does not flash.
    timer = window.setTimeout(() => void read(), readInterval);
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [creating]);

  const image = (answers.source === otherImage ? answers.typed : answers.source).trim();
  const command = answers.command ?? defaultCommand(image);
  const taken = target ? (rows?.[3] ?? []).filter(row => row.scope[0] === target.realm && row.scope[1] === target.space && row.scope[2] === target.stack).map(row => row.scope[3]) : [];
  const defaultName = nextName(shellPrefix(image), taken);
  const name = answers.name ?? defaultName;
  const cellName = name.trim() || defaultName;
  const nameError = cellNameError(name);
  const placed = !!target?.space && !!target.stack;
  const answer = (patch: Partial<ShellAnswers>) => { setFailure(undefined); onAnswers(patch); };
  async function create() {
    if (!target || !placed || !image || pending || nameError) return;
    const scope = [target.realm, target.space, target.stack, cellName];
    const creation = { scope, request: newRequestId() };
    seen.current = false;
    setScreen(false); setFailure(undefined); setCreating(creation);
    const finish = (cell: Doc, started: boolean) => onCreated(cell, { start: true, started, attach: true, shown: shown.current, warnings: responseWarnings(cell) });
    try {
      // The server stores the Config against the shell Blueprint, then creates and starts its cell (#1917).
      const created = await postShell(shellRequest({ image, command: command.trim(), name: cellName, ...target, request: creation.request, sources: answers.sources, project: answers.project }));
      // The server refuses another client's cell of the same name; a cell without this request's ID is not ours.
      if (!createdBy(created.cell, creation.request)) throw { code: "already_exists", message: `Another client created cell ${cellName} at the same time.`, unconfirmed: false } satisfies ShellFailure;
      finish(created.cell, true);
    } catch (error) {
      const failed = error as ShellFailure;
      // Without a confirmed outcome the cell's own state has it: kukeond goes on when the web server stops
      // waiting, and a failed pull leaves the cell Failed with the reason. The reads return only the cell that
      // carries this request's ID, so another client's cell of the same name is never followed or started.
      // The server starts the cell only once it is created, so a cell followed here is started by the page.
      const now = failed.unconfirmed ? await readCreated(creation) : undefined;
      if (now?.status?.state === "Pending") seen.current = true;
      const cell = failed.unconfirmed && seen.current ? await settledCell(creation) : now;
      if (cell && seen.current && cell.status?.state !== "Failed") finish(cell, false);
      else {
        const result: ShellCreateFailure = cell?.status?.state === "Failed" ? { ...failed, message: cell.status.message || cell.status.reason || failed.message, cell: scope } : failed;
        // Once the Config is stored the failure names it, with a link: it is kept, and Create from it retries.
        const link = result.step && result.config ? { href: catalogPageLink("configs", configScope(result.config)), label: "View Config" } : result.cell ? { href: resourceLink(result.cell), label: "View cell details" } : undefined;
        report({ ...result, message: shellFailureText(result) }, { key: `cell-create:${scope.join("/")}`, title: `${shellFailureTitle(result)}: ${cellName}`, ...(link ? { link } : {}) }, () => setFailure(result));
        // A failed creation keeps its record, so its name is taken: re-read the inventory for the next default.
        onChanged();
      }
    } finally { setCreating(undefined); setScreen(false); }
  }
  // A common image without git cannot clone the picked Sources (#1917): the Sources step says so.
  const noGit = lacksGit(image);
  const known = commonImages.some(item => item.image === answers.source) || inRealm.some(item => item.image === answers.source);
  const steps = [
    { title: "Image", ready: !!image && !inRealm.some(item => item.image === image && item.disabled), content: <>
      <label>Image<select value={answers.source} disabled={pending} onChange={event => answer({ source: event.target.value, command: undefined })}>
        <optgroup label="Common images">{commonImages.map(item => <option key={item.image} value={item.image}>{item.label}</option>)}</optgroup>
        <optgroup label={realm ? `Images in realm ${realm}` : "Images in this realm"}>
          {inRealm.filter(item => !commonImages.some(common => common.image === item.image)).map(item => <option key={item.image} value={item.image} disabled={item.disabled}>{item.label}</option>)}
          {answers.source !== otherImage && !known && <option value={answers.source}>{answers.source}</option>}
        </optgroup>
        <optgroup label="Another image"><option value={otherImage}>Type a reference…</option></optgroup>
      </select>{answers.source !== otherImage && <small className="mono-id">{image}</small>}</label>
      {answers.source === otherImage && <label>Image reference<input type="text" value={answers.typed} disabled={pending} placeholder="ghcr.io/example/app:latest" onChange={event => answer({ typed: event.target.value })} /></label>}
      {(declared.error || stored.error) && <p className="stale">Some images of realm {realm} could not be listed: {(stored.error ?? declared.error)?.message}</p>}
      <small className="description">An image that is not stored yet is pulled when the cell is created.</small>
    </> },
    { title: "Command", ready: true, content: <label>Command<input type="text" value={command} disabled={pending} onChange={event => answer({ command: event.target.value })} /><small>The program to run, without arguments. Empty runs the image's own command. Full specification takes arguments.</small></label> },
    { title: "Sources", ready: true, content: <>
      {noGit && <p className="description new-shell-no-git" role="note">{commonImages.find(item => item.image === image)?.label ?? image} has no git: Sources cannot be cloned in it. Pick an image with git, or go on without Sources.</p>}
      <SourcePicker revision={revision} disabled={pending} value={{ sources: answers.sources ?? [], project: answers.project ?? "" }} onChange={picks => answer(picks)} />
    </> },
    { title: "Name", ready: placed && !nameError, content: <>
      <label>Name<input type="text" value={rows ? name : ""} placeholder={rows ? defaultName : undefined} disabled={pending || !rows} aria-invalid={!!nameError} onChange={event => answer({ name: event.target.value })} />{rows && <small>Empty uses <code>{defaultName}</code>.</small>}</label>
      {nameError && <p className="field-error" role="alert">{nameError}</p>}
      {target && placed && <p className="description">Created in <span className="mono-id">{target.realm} / {target.space} / {target.stack}</span>.</p>}
      {!rows && !inventory.error && <p role="status">Loading the inventory…</p>}
      {inventory.error && !rows && <ErrorNotice error={inventory.error} />}
      {rows && !placed && <p className="field-error" role="alert">There is no realm, space and stack to create the cell in.</p>}
    </> },
  ];
  return <StepFrame label="Shell" steps={steps} step={answers.step} onStep={step => onAnswers({ step })} pending={pending} onCreate={() => void create()}
    intro="A cell with one interactive container, from a Config of its own you can edit and create again from.">
    {creating && screen && (settings.attachScreens
      ? <StartingScreen scope={creating.scope} container={shellContainer} theme={theme} skipBoot={false} active onDone={() => setScreen(false)} />
      : <p role="status">kukeond is creating the cell. An image that is not stored yet is being pulled.</p>)}
    {failure && <div className="error" role="alert"><strong>{shellFailureTitle(failure)}</strong>
      <p>{failure.step && failure.config ? <>Config <a className="resource-name" href={catalogPageLink("configs", configScope(failure.config))}>{failure.config.name}</a> was stored; {shellStepText[failure.step] ?? failure.step} failed: {failure.message}</> : failure.message}</p>
      {failure.cell && <p><a href={resourceLink(failure.cell)}>View cell {failure.cell.at(-1)}</a></p>}</div>}
    <p className="description new-path-more"><a href={manualCellLink({ image, command, name: cellName })}>Full specification</a>: every cell and container field, with these values, for a cell without a Config.</p>
  </StepFrame>;
}

export function NewPage({ revision, inventory, theme, option, onCellCreated, onAgentCreated, onChanged }: {
  revision: number;
  inventory: InventoryResource;
  theme: Theme;
  option?: string;
  onCellCreated: OnCellCreated;
  onAgentCreated: (agent: CreatedAgent, shown: boolean) => void;
  onChanged: () => void;
}) {
  // Each path's answers live here, so stepping back, to the chooser too, keeps them.
  const [agent, setAgent] = useState<AgentAnswers>({ step: 0, harness: "" });
  const [team, setTeam] = useState<TeamAnswers>({ step: 0, team: "", role: "", harness: "", name: "" });
  const [shell, setShell] = useState<ShellAnswers>({ step: 0, source: commonImages[0].image, typed: "" });
  if (option === "standalone") return <NewAgentPage revision={revision} answers={agent} onAnswers={patch => setAgent(old => ({ ...old, ...patch }))} onCreated={onAgentCreated} onChanged={onChanged} />;
  if (option === "team") return <TeamAgent revision={revision} inventory={inventory} answers={team} onAnswers={patch => setTeam(old => ({ ...old, ...patch }))} onCreated={onCellCreated} onChanged={onChanged} />;
  if (option === "shell") return <Shell revision={revision} inventory={inventory} theme={theme} answers={shell} onAnswers={patch => setShell(old => ({ ...old, ...patch }))} onCreated={onCellCreated} onChanged={onChanged} />;
  return <Chooser />;
}
