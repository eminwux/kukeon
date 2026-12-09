import { useState } from "react";
import { Button, CollectionState, DataTable, Notice, Section, StateBadge, type Column } from "@kukeon/ui";
import { ErrorNotice, useResource } from "./request";
import type { Doc, InventoryResource, Row } from "./inventory";
import { apiPath, configPageLink, healthLink, homeLink, majordomoLink, workspaceLink } from "./routes";
import { navigate, routeHref } from "./router";
import { markReturned } from "./login-return";
import { cellId, unavailableStates } from "./terminal";
import { InitializePrompt } from "./initialize";
import { SidePanelToggle } from "./side-panel-toggle";
import { loginEmpty, loginLoggedIn, loginPick, sameRef, type SecretRef } from "./connectors.mjs";
import { LoginPickField, pickedLogin } from "./login-pick";
import { MajordomoLogin, configScope, fromConfig, harnessLabel, harnessLogin, majordomoCellName, postJSON, type ConfigDoc, type Majordomo, type MajordomoDock } from "./majordomo";

// The Majordomo page (#2004), Manage › Majordomo at #/majordomo: everything that sets majordomo up. One row per
// interactive majordomo Config (found by label), with its harness, its harness login and its cells; Enable
// creates and starts a cell from a Config, which joins the side panel. The side panel only holds cells.
// Opened with a page to return to (returnTo, #2008), as Get started's Enable majordomo opens it, a successful
// Enable goes back there, with the side panel open on the new cell. When a Config's harness has both a kukeon
// login and this host's login (#2008), Enable offers the choice, the kukeon login preselected; the picked
// login is the new cell's.
// Health sweeps stay on Daemon › Health.

// A row is one Config and the majordomo cells created from it; config is undefined for the row of majordomo
// cells whose Config is no longer listed.
type ConfigRow = { key: string; config?: ConfigDoc; cells: Row[] };
type RowFailure = { title: string; message: string };

const configKey = (doc: ConfigDoc) => JSON.stringify([...configScope(doc), doc.metadata.name]);
const orphanKey = "\u0000orphans";
const failureText = (error: unknown) => error instanceof Error ? error.message : "The request could not reach the web server.";

async function startCell(scope: string[]) {
  const started = await postJSON(`${apiPath(scope)}/start`);
  if (!started.ok) throw new Error(started.body.error?.message ?? `HTTP ${started.status}`);
}

export function MajordomoPage({ major, dock, inventory, revision, returnTo, onTogglePanel, onChanged }: { major: Majordomo; dock: MajordomoDock; inventory: InventoryResource; revision: number; returnTo?: string; onTogglePanel: (scope: string[]) => void; onChanged: () => void }) {
  // pending is the one request in flight: "enable" and a Config's key, or "start" and a cell's id.
  const [pending, setPending] = useState("");
  const [failures, setFailures] = useState<Record<string, RowFailure>>({});
  // The Config whose Enable asks to log in first (#1694).
  const [asking, setAsking] = useState("");
  // The login identities, for the choice of login on Enable (#2008), and the login picked per Config.
  const logins = useResource<unknown[]>("/connectors/logins", revision);
  const [picks, setPicks] = useState<Record<string, SecretRef>>({});
  const choicesOf = (row: ConfigRow) => {
    const login = harnessLogin(row.config);
    return login ? loginPick(logins.data, login.connector) : undefined;
  };
  const inPanel = new Set(major.panel.map(row => cellId(row.scope)));
  const rows: ConfigRow[] = major.pairs.map(config => ({ key: configKey(config), config, cells: major.cells.filter(row => fromConfig(row, config)) }));
  const orphans = major.cells.filter(row => !major.pairs.some(config => fromConfig(row, config)));
  if (orphans.length) rows.push({ key: orphanKey, cells: orphans });
  const fail = (key: string, failure?: RowFailure) => setFailures(old => {
    const next = { ...old };
    if (failure) next[key] = failure; else delete next[key];
    return next;
  });

  async function enable(row: ConfigRow, anyway = false) {
    const config = row.config;
    if (!config || pending || row.cells.length) return;
    const login = harnessLogin(config);
    const choices = choicesOf(row);
    // With a choice, both logins hold a login: nothing to ask. The pick is sent when it is not the Config's.
    if (!choices && !anyway && login?.login?.state === loginEmpty) { setAsking(row.key); return; }
    const chosen = choices ? pickedLogin(choices, picks[row.key]) : undefined;
    const connectors = login && chosen && !sameRef(chosen, login.volumeRef) ? { [login.connector]: chosen } : undefined;
    setAsking(""); setPending(`enable ${row.key}`); fail(row.key);
    // The first cell is `majordomo`; a further one is named after its Config.
    const name = major.cells.length ? config.metadata.name : majordomoCellName;
    let created = false;
    try {
      const request = { config: { name: config.metadata.name, realm: config.metadata.realm, space: config.metadata.space, stack: config.metadata.stack }, name, env: [], ignoreDiskPressure: false, ...(connectors ? { connectors } : {}) };
      const preview = await postJSON("/cells/from-config/preview", request);
      if (!preview.ok) throw new Error(preview.body.error?.message ?? `HTTP ${preview.status}`);
      const document = preview.body.document as Doc | undefined;
      const response = await postJSON("/cells/from-config/create", { ...request, resolvedName: document?.metadata.name, preview: preview.body.preview });
      if (!response.ok) throw new Error(response.body.error?.message ?? `HTTP ${response.status}`);
      created = true;
      const cell = response.body as unknown as Doc;
      inventory.upsertCell(cell);
      // The new cell joins the side panel as its active tab, and the panel opens on it: a question waiting
      // here is pasted there once its terminal is attached.
      const target = [...configScope(config), cell.metadata.name];
      major.add(cellId(target), true);
      dock.setOpen(true);
      await startCell(target);
      if (returnTo) {
        const href = routeHref(returnTo);
        if (href === homeLink()) markReturned();
        navigate(href);
      }
    } catch (error) {
      fail(row.key, { title: created ? "Majordomo did not start" : "Majordomo could not be enabled", message: failureText(error) });
    } finally { setPending(""); onChanged(); }
  }
  async function start(row: ConfigRow, cell: Row) {
    if (pending) return;
    setPending(`start ${cellId(cell.scope)}`); fail(row.key);
    try { await startCell(cell.scope); }
    catch (error) { fail(row.key, { title: "Majordomo did not start", message: failureText(error) }); }
    finally { setPending(""); onChanged(); }
  }
  const columns: Column<ConfigRow>[] = [
    { key: "config", header: "Config", cell: row => row.config ? <a className="resource-name mono-id" href={configPageLink(configScope(row.config), row.config.metadata.name)}>{row.config.metadata.name}</a> : <span className="description">Config not found</span> },
    { key: "harness", header: "Harness", kind: "mono", cell: row => row.config?.metadata.labels?.[harnessLabel] || "—" },
    { key: "login", header: "Harness login", cell: row => {
      const login = harnessLogin(row.config);
      const state = login?.login?.state;
      if (!login || (state !== loginLoggedIn && state !== loginEmpty)) return "—";
      return <MajordomoLogin key={`${login.connector}/${JSON.stringify(login.volumeRef ?? null)}`} status={login} back={majordomoLink(returnTo)} asking={asking === row.key} busy={!!pending} onContinue={() => void enable(row, true)} onChanged={onChanged} />;
    } },
    { key: "cells", header: "Cells", cell: row => {
      const failure = failures[row.key];
      const enabling = pending === `enable ${row.key}`;
      return <div className="majordomo-row-cells">
        {row.cells.length ? <ul className="majordomo-cells">{row.cells.map(cell => {
          const id = cellId(cell.scope);
          const state = cell.doc.status?.state;
          const running = !!state && !unavailableStates.has(state);
          const starting = pending === `start ${id}`;
          return <li key={id}>
            <a className="resource-name mono-id" href={workspaceLink(cell.scope)} title={cell.scope.join(" / ")}>{cell.doc.metadata.name}</a>
            <StateBadge state={state} />
            {!running && <Button size="sm" busy={starting} disabled={!!pending} onClick={() => void start(row, cell)}>{starting ? "Starting…" : "Start"}</Button>}
            <SidePanelToggle shown={inPanel.has(id)} name={cell.doc.metadata.name} onToggle={() => onTogglePanel(cell.scope)} />
          </li>;
        })}</ul> : <div className="majordomo-not-enabled">
          <span className="description">Not enabled</span>
          {row.config && (() => {
            const login = harnessLogin(row.config);
            const choices = choicesOf(row);
            return login && choices && <LoginPickField title={login.title || login.connector} choices={choices} picked={picks[row.key]} disabled={!!pending} onPick={ref => setPicks(old => ({ ...old, [row.key]: ref }))} />;
          })()}
          {row.config && <Button size="sm" busy={enabling} disabled={!!pending} onClick={() => void enable(row)}>{enabling ? "Enabling…" : "Enable"}</Button>}
        </div>}
        {failure && <div className="error" role="alert"><strong>{failure.title}</strong><p>{failure.message}</p></div>}
      </div>;
    } },
  ];

  const loading = major.configs.loading && !major.configs.data;
  const failed = !!major.configs.error && !major.configs.data;
  return <div className="resource-sections majordomo-page">
    {dock.question && <Notice title="Waiting to paste" action={<Button onClick={dock.clearQuestion}>Discard</Button>}>
      <p className="majordomo-waiting">{dock.question}</p>
      <p>{major.cells.length ? "It is pasted into majordomo's terminal in the side panel once that terminal is attached, without sending it." : "Enable a majordomo below: the question is pasted into its terminal in the side panel, without sending it."}</p>
    </Notice>}
    <Section title="Configs" label="Majordomo configs">
      <p className="description">Majordomo is kukeon's own assistant: ask it for help, and it changes things only when you ask. Each Config runs it on one harness. Enable creates and starts a cell from it, named {majordomoCellName} for the first and after its Config for a further one, and the cell joins the side panel.</p>
      {loading ? <CollectionState state="loading" noun="majordomo configs" rows={1} />
        : failed ? <ErrorNotice error={major.configs.error!} kind="Configs" />
          : <>
            {!major.pairs.length && <div className="initialize-empty"><p className="description" role="status"><strong>Majordomo is not installed on this host.</strong> Initialize applies its configs.</p><InitializePrompt onChanged={onChanged} subject="majordomo and the agent templates" /></div>}
            {rows.length > 0 && <DataTable label="Majordomo configs" className="majordomo-configs" columns={columns} rows={rows} rowKey={row => row.key} rowLabel={row => row.config?.metadata.name ?? "Cells without a listed Config"} />}
          </>}
      <p className="description">The health-sweep Configs, their schedule and their reports are on <a className="text-link" href={healthLink()}>Daemon › Health</a>.</p>
    </Section>
  </div>;
}
