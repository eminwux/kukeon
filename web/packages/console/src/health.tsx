import { useEffect, useState, type ReactNode } from "react";
import { Button, CollectionState, DataTable, FactList, Notice, Section } from "@kukeon/ui";
import { systemTeam } from "./teams.mjs";
import { useResource, ErrorNotice } from "./request";
import { AskMajordomo, configScope, harnessLabel, majordomoRole, oneLine, sweepTask, type ConfigDoc, type Majordomo } from "./majordomo";
import { ScheduleDetails, cellLinker, when } from "./schedule";
import type { InventoryResource } from "./inventory";
import { DaemonNav } from "./daemon";
import { identitiesLink } from "./connector-ui";
import { InitializePrompt } from "./initialize";
import { connectorStatuses, stateResolved, type Connector } from "./connectors.mjs";
import { apiFetch } from "@kukeon/api-client";
import { routeHref } from "./router";
import { teamsLink } from "./routes";

// The connector issue filing uses (#1649, D9): kuke health report submit --file-issues reads GH_TOKEN, so
// filing is GitHub-only. This is a fact about kuke health, not about the connector catalog.
export const filingConnector = "github";

// The id of the last health report shown on the Health tab in this browser (#1635): the Manage side of
// the view switch shows a dot for a newer report with findings.
export const healthSeenKey = "kukeon-health-seen";
export function storedHealthSeen(): string | null {
  try { return localStorage.getItem(healthSeenKey); } catch { return null; }
}

type Finding = {
  signature: string; classification: string; severity: string; recurring?: boolean; title?: string; count?: number;
  evidence?: string[]; suggestedCommands?: string[]; issueUrl?: string;
};
type Report = {
  id: string; createdAt: string; since: string; until: string; summary: string; body?: string;
  cell?: { realm: string; space: string; stack: string; name: string }; findings: Finding[];
};
export type Summary = { id: string; createdAt: string; since: string; until: string; summary: string; findings: number; recurring: number; filed: number };

function configLink(scope: string[]): string { return routeHref("/configs/" + scope.map(encodeURIComponent).join("/")); }
const classTone: Record<string, string> = { kukeon: "error", workload: "warning", unclear: "neutral" };

function FindingItem({ finding }: { finding: Finding }) {
  return <li className="health-finding">
    <div className="health-finding-heading">
      <strong>{finding.title || finding.signature}</strong>
      <span className={`state-badge tone-${classTone[finding.classification] ?? "neutral"}`} title="Classification"><span className="state-dot" aria-hidden="true" />{finding.classification}</span>
      <span className="badge" title="Severity">{finding.severity}</span>
      <span className="badge" title="Recurrence">{finding.recurring ? "Recurring" : "New"}</span>
      {finding.issueUrl && <a className="text-link" href={finding.issueUrl} target="_blank" rel="noopener noreferrer">Filed issue</a>}
    </div>
    {finding.title && <p className="mono-id health-signature">{finding.signature}</p>}
    {!!finding.evidence?.length && <details><summary>Evidence ({finding.evidence.length})</summary>{finding.evidence.map((entry, i) => <pre key={i} tabIndex={0}>{entry}</pre>)}</details>}
    {!!finding.suggestedCommands?.length && <div className="health-commands"><span>Suggested commands (not run):</span><ul>{finding.suggestedCommands.map((command, i) => <li key={i}><code>{command}</code></li>)}</ul></div>}
  </li>;
}

function reportQuestion(report: Report): string {
  const kukeon = report.findings.filter(finding => finding.classification === "kukeon").length;
  return oneLine(`About health report ${report.id} (created ${report.createdAt}, window ${report.since} to ${report.until}, ${report.findings.length} findings, ${kukeon} classified kukeon): read it with "kuke health report ${report.id}" and walk me through what needs attention first.`);
}

// Suspended sweeps are turned on in the kuke team's stored declaration (#1568, #1618): kuke team task enable
// (#1668) edits and reapplies it, one harness at a time, as does the Teams page's Edit team screen. Schedules are
// never edited from this page. The notice shows only while every sweep is suspended: a sweep spends model credits on
// each harness it is on, so switching one on is the usual setup.
function EnableSweep({ configs }: { configs: ConfigDoc[] }) {
  const names = configs.map(config => config.metadata.name);
  const all = `kuke team task enable ${systemTeam} ${sweepTask} --role ${majordomoRole}`;
  const harnesses = configs.map(config => config.metadata.labels?.[harnessLabel] ?? "");
  // A Config rendered before the harness label existed falls back to the all-harness command.
  const commands = harnesses.includes("") ? [all] : [...new Set(harnesses)].map(harness => `${all} --harness ${harness}`);
  return <div className="health-enable" role="note">
    <strong>Sweeps are suspended.</strong>
    <p>{names.length === 1 ? `${names[0]} ships` : `These ${names.length} sweep configs ship`} switched off so no install spends model credits unasked. To turn the sweep on for one harness, run {commands.length === 1 ? "this" : "one of these"} on the host, or switch the schedule on for that harness in the <a href={teamsLink(systemTeam, "edit")}>kuke team</a>'s Edit team screen (Tasks and schedules):</p>
    {names.length > 1 && <ul className="health-suspended" aria-label="Suspended sweeps">{names.map((name, index) => <li key={index} className="mono-id">{name}</li>)}</ul>}
    <pre tabIndex={0}>{commands.join("\n")}</pre>
    <p className="description">The schedule cannot be changed from this page.</p>
  </div>;
}

// filingComponents are the blueprint components that deliver the filing connector: one per method, or its
// own name for a connector without methods.
function filingComponents(connector: Connector | undefined): string[] {
  if (!connector) return [filingConnector];
  return connector.methods.length ? connector.methods.map(method => method.component) : [connector.name];
}

// filingCondition says whether a sweep Config can file issues (#1649, AC9): GitHub access off (the component is
// not on the Config), its token missing (the connector does not resolve), or the token it files with.
type FilingCondition = { key: string; tone: "info" | "warning"; body: ReactNode };
function filingCondition(config: ConfigDoc, connector: Connector | undefined): FilingCondition {
  const title = connector?.title || "GitHub";
  const components = Array.isArray(config.spec?.components) ? (config.spec.components as string[]) : [];
  const enabled = filingComponents(connector).some(name => components.includes(name));
  const status = connectorStatuses(config).find(item => item.connector === filingConnector);
  if (!enabled) return { key: "off", tone: "warning", body: <><strong>{title} access is off.</strong> This sweep cannot file issues. Turn it on for the majordomo role in the <a href={teamsLink(systemTeam, "edit")}>kuke team's Edit team screen</a> (Credentials, Per-role access), or run <code>kuke team connector enable {systemTeam} {filingConnector} --role majordomo</code>.</> };
  if (!status || status.state !== stateResolved) return { key: "missing", tone: "warning", body: <><strong>Token missing.</strong> {title} access is on, but no identity fills it. <a href={identitiesLink(filingConnector)}>Add or choose a {title} identity</a>.</> };
  const identity = status.identity?.name ?? "set";
  return { key: `token:${identity}:${status.origin ?? ""}`, tone: "info", body: <><strong>Issue filing has a token:</strong> <code>{identity}</code>{status.origin ? ` (${status.origin})` : ""}.</> };
}

// FilingAccess shows each filing condition once (#1952): sweeps that share one are named in it, not repeated.
function FilingAccess({ configs, connector }: { configs: ConfigDoc[]; connector: Connector | undefined }) {
  const groups = new Map<string, { condition: FilingCondition; names: string[] }>();
  for (const config of configs) {
    const condition = filingCondition(config, connector);
    const group = groups.get(condition.key) ?? { condition, names: [] };
    group.names.push(config.metadata.name);
    groups.set(condition.key, group);
  }
  if (!groups.size) return null;
  return <div className="health-filing">
    {[...groups.values()].map(({ condition, names }) => <Notice key={condition.key} tone={condition.tone}>
      <p>{groups.size > 1 || configs.length > 1 ? <><span className="mono-id">{names.join(", ")}</span>: </> : null}{condition.body}</p>
    </Notice>)}
    <p className="description">A sweep files issues only when its task arguments name <code>--file-issues &lt;owner&gt;/&lt;repo&gt;</code>; set them in the Edit team screen's Tasks and schedules step.</p>
  </div>;
}

function SweepSchedule({ config, onRun, running, inventory }: { config: ConfigDoc; onRun: (config: ConfigDoc) => void; running: boolean; inventory: InventoryResource }) {
  const schedule = config.spec?.schedule;
  const status = config.status?.schedule;
  const scope = [...configScope(config), config.metadata.name];
  return <li className="health-sweep">
    <div className="health-sweep-heading">
      <a className="resource-name" href={configLink(scope)}>{config.metadata.name}</a>
      <span className={`state-badge tone-${!schedule ? "neutral" : schedule.suspend ? "stopped" : "ok"}`}><span className="state-dot" aria-hidden="true" />{!schedule ? "No schedule" : schedule.suspend ? "Suspended" : "Scheduled"}</span>
      <Button size="sm" busy={running} disabled={running} aria-label={`Run sweep now with ${config.metadata.name}`} onClick={() => onRun(config)}>{running ? "Starting sweep…" : "Run sweep now"}</Button>
    </div>
    {schedule ? <ScheduleDetails schedule={schedule} status={status} state={false} cellLink={cellLinker(inventory.data, config)} /> : <p className="description">This Config has no schedule.</p>}
  </li>;
}

export function HealthPage({ revision, major, inventory, onChanged, onSeen }: { revision: number; major: Majordomo; inventory: InventoryResource; onChanged: () => void; onSeen: (id: string) => void }) {
  const [reads, setReads] = useState(0);
  const [selected, setSelected] = useState("latest");
  const [running, setRunning] = useState("");
  const [sweepResult, setSweepResult] = useState<{ tone: "success" | "error"; message: string } | null>(null);
  const list = useResource<Summary[]>("/health/reports", revision + reads);
  const connectors = useResource<Connector[]>("/connectors", 0);
  const filing = connectors.data?.find(connector => connector.name === filingConnector);
  const hasReports = !!list.data?.length;
  const report = useResource<Report>(hasReports ? `/health/reports/${encodeURIComponent(selected)}` : null, revision + reads);
  // A report dropped by retention falls back to the newest one.
  useEffect(() => {
    if (selected !== "latest" && list.data && !list.data.some(item => item.id === selected)) setSelected("latest");
  }, [list.data, selected]);

  async function runSweep(config: ConfigDoc) {
    if (running) return;
    setRunning(config.metadata.name); setSweepResult(null);
    try {
      const response = await apiFetch("/health/sweep", {
        method: "POST", headers: { Accept: "application/json", "Content-Type": "application/json" },
        body: JSON.stringify({ config: { name: config.metadata.name, realm: config.metadata.realm, space: config.metadata.space, stack: config.metadata.stack } }),
      });
      let body: { error?: { message?: string }; cell?: { metadata?: { name?: string } } } = {};
      try { body = await response.json(); } catch { /* Use the HTTP status below. */ }
      if (!response.ok) throw new Error(body.error?.message ?? `HTTP ${response.status}`);
      setSweepResult({ tone: "success", message: `Sweep started in cell ${body.cell?.metadata?.name ?? "(name not reported)"}. It submits a report only if it finds something; refresh to see it.` });
    } catch (error) {
      setSweepResult({ tone: "error", message: error instanceof Error ? error.message : "The request could not reach the web server." });
    } finally { setRunning(""); onChanged(); }
  }

  const current = hasReports ? report.data : undefined;
  // Showing the newest report marks it seen, which clears the Manage dot's report reason.
  const newest = list.data?.[0]?.id;
  const seen = current && current.id === newest ? current.id : undefined;
  useEffect(() => {
    if (!seen) return;
    try { localStorage.setItem(healthSeenKey, seen); } catch { /* Preferences are optional. */ }
    onSeen(seen);
  }, [seen, onSeen]);
  const suspended = major.sweeps.filter(config => config.spec?.schedule?.suspend);
  const cell = current?.cell;
  return <>
    <DaemonNav current="health" />
    <div className="resource-sections">
    <Section title="Sweep schedule" className="health-schedule" actions={<span className="source-note">From the task config</span>}>
        {major.configs.loading && !major.configs.data && <CollectionState state="loading" noun="sweep configs" rows={1} />}
        {major.configs.error && <ErrorNotice error={major.configs.error} kind="Configs" />}
        {major.configs.data && !major.sweeps.length && <div className="initialize-empty"><p className="description" role="status">No health-sweep config found. Initialize applies majordomo and its sweep task.</p><InitializePrompt onChanged={onChanged} subject="majordomo and its sweep task" /></div>}
        {suspended.length > 0 && suspended.length === major.sweeps.length && <EnableSweep configs={suspended} />}
        {major.sweeps.length > 0 && <ul className="health-sweeps">{major.sweeps.map(config => <SweepSchedule key={JSON.stringify([...configScope(config), config.metadata.name])} config={config} onRun={runSweep} running={running === config.metadata.name} inventory={inventory} />)}</ul>}
        <FilingAccess configs={major.sweeps} connector={filing} />
        {sweepResult && (sweepResult.tone === "error" ? <Notice tone="danger" title="Sweep did not start"><p>{sweepResult.message}</p></Notice> : <Notice><p>{sweepResult.message}</p></Notice>)}
    </Section>

    <Section title={selected === "latest" ? "Latest report" : "Report"} label="Health report" className="health-report" actions={<>{current && <AskMajordomo question={reportQuestion(current)} subject={`health report ${current.id}`} />}<Button size="sm" busy={list.loading} disabled={list.loading} onClick={() => setReads(n => n + 1)}>{list.loading ? "Refreshing…" : "Refresh"}</Button></>}>
      <div aria-busy={report.loading || list.loading}>
        {list.error && <ErrorNotice error={list.error} kind="Health reports" />}
        {report.error && hasReports && <ErrorNotice error={report.error} kind="Health report" />}
        {!list.data && list.loading && <CollectionState state="loading" noun="health reports" rows={2} />}
        {list.data && !hasReports && <CollectionState state="empty" noun="health reports" detail="No health report is stored. A sweep submits one only when kukeond's health digest has findings." />}
        {current && <>
          <FactList facts={[
            { term: "Report", value: current.id, mono: true },
            { term: "Created", value: when(current.createdAt) },
            { term: "Window", value: <>{when(current.since)} to {when(current.until)}</> },
            ...cell ? [{ term: "Submitted by", value: `${cell.realm} / ${cell.space} / ${cell.stack} / ${cell.name}`, mono: true }] : [],
          ]} />
          <p className="health-summary">{current.summary}</p>
          {current.findings.length ? <ul className="health-findings" aria-label="Findings">{current.findings.map(finding => <FindingItem key={finding.signature} finding={finding} />)}</ul> : <p className="description">This report has no findings.</p>}
          {current.body && <details className="health-body"><summary>Report text</summary><pre tabIndex={0}>{current.body}</pre></details>}
        </>}
      </div>
    </Section>

    {/* History only when there is a report to list (#1952): the empty state is the report section's. */}
    {hasReports && <Section title="History" label="Report history" actions={<span className="count tabular-nums">{list.data!.length} stored</span>}>
      <DataTable label="Health reports" rows={list.data!} rowKey={item => item.id} className="health-history" columns={[
        { key: "created", header: "Created", cell: item => when(item.createdAt) },
        { key: "findings", header: "Findings", kind: "numeric", cell: item => item.findings },
        { key: "recurring", header: "Recurring", kind: "numeric", cell: item => item.recurring },
        { key: "filed", header: "Filed", kind: "numeric", cell: item => item.filed },
        { key: "summary", header: "Summary", cell: item => item.summary },
        { key: "show", header: "", label: "", cell: (item) => { const shown = selected === item.id || selected === "latest" && item.id === newest; return <Button size="sm" disabled={shown} aria-label={`Show report ${item.id}`} onClick={() => setSelected(item.id)}>{shown ? "Shown" : "Show"}</Button>; } },
      ]} />
    </Section>}
    </div>
  </>;
}
