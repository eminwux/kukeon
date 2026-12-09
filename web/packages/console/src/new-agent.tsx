import { useEffect, useState } from "react";
import { LoginButton } from "./connector-ui";
import { loginEmpty, loginPick, sameRef, type Connector, type SecretRef } from "./connectors.mjs";
import { LoginPickField, pickedLogin } from "./login-pick";
import { configLogin, harnessConnector } from "./onboarding.mjs";
import { displayNameError, harnessTitle, ownDisplayName } from "./cells.mjs";
import type { Doc } from "./inventory";
import { agentPayload, nextName } from "./new-entry.mjs";
import { SourcePicker } from "./source-picks";
import { ChoiceCards, StepFrame } from "./new-steps";
import { useFailureReport } from "./notifications";
import { ErrorNotice, useResource } from "./request";
import { catalogPageLink, teamsLink } from "./routes";
import { InitializePrompt } from "./initialize";
import { apiFetch } from "@kukeon/api-client";
import { Badge, Field, Input, Notice } from "@kukeon/ui";
import { hereLink } from "./router";

// The Standalone agent path of the New page (#1692, #1854): pick a harness, the stored Sources it clones
// (#1916) and a name, and kukeon copies that harness's template Config (default-agent-<harness>, from the
// default team) into a new Config, with the Sources in its spec.sources, and starts its first cell. The page
// then opens the cell's terminal.

export type AgentTemplate = { harness: string; name: string; realm: string; space?: string; stack?: string; exists: boolean };
type Coordinates = { name: string; realm: string; space?: string; stack?: string };
export type CreatedAgent = { config: Coordinates & { labels?: Record<string, string>; annotations?: Record<string, string> }; cell: Coordinates };
// unconfirmed: the request got no answer, so the agent may have been created all the same (#1880).
type AgentFailure = { code?: string; message?: string; step?: string; config?: Coordinates; cell?: Coordinates; unconfirmed?: boolean };
// name is undefined until the operator types: the field then follows the default name.
// sources are the picked stored Sources, in the order picked, and project the one of them the agent starts in.
export type AgentAnswers = { step: number; harness: string; name?: string; sources?: string[]; project?: string };

const scopeOf = (c: Coordinates) => [c.realm, c.space, c.stack, c.name].filter((part): part is string => !!part);
const failureHeading = (failure: AgentFailure) => failure.step && failure.config ? "Agent stored, but not started" : failure.code === "template_not_found" ? "Template missing" : failure.unconfirmed ? "Agent creation not confirmed" : "Agent not created";
const stepText: Record<string, string> = { "create-cell": "creating its first cell", "start-cell": "starting its first cell" };

export function NewAgentPage({ revision, answers, onAnswers, onCreated, onChanged }: {
  revision: number;
  answers: AgentAnswers;
  onAnswers: (patch: Partial<AgentAnswers>) => void;
  // shown says whether the form was still on screen when the create ended.
  onCreated: (agent: CreatedAgent, shown: boolean) => void;
  onChanged: () => void;
}) {
  const templates = useResource<{ templates: AgentTemplate[] }>("/agents/templates", revision);
  const list = templates.data?.templates ?? [];
  const available = list.filter(template => template.exists);
  // The names in use: the display names of the stored agents. A failed read leaves the numbering at 1;
  // display names need not be unique.
  const configs = useResource<Doc[]>("/catalog/configs", revision);
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<AgentFailure>();
  const { shown, report } = useFailureReport();
  const harness = available.some(template => template.harness === answers.harness) ? answers.harness : available[0]?.harness ?? "";
  const defaultName = nextName(harness, (configs.data ?? []).map(ownDisplayName));
  const name = answers.name ?? defaultName;
  // The login the chosen harness's template logs in through (#1694): while it is empty, Log in first is
  // offered next to Create. The list is re-read while a login session runs.
  const catalog = useResource<Connector[]>("/connectors", revision);
  const [tick, setTick] = useState(0);
  const logins = useResource<unknown[]>("/connectors/logins", revision + tick);
  const loginRunning = (logins.data ?? []).some(item => !!(item as { session?: unknown } | null)?.session);
  useEffect(() => {
    if (!loginRunning) return undefined;
    const timer = window.setInterval(() => setTick(value => value + 1), 3000);
    return () => window.clearInterval(timer);
  }, [loginRunning]);
  const connector = harnessConnector(catalog.data, harness);
  const login = configLogin(logins.data, connector, available.find(template => template.harness === harness));
  // With both a kukeon login and this host's login for the harness (#2008), the first cell's login is picked:
  // the kukeon login preselected. It is sent only when it is not the template's own.
  const choices = connector ? loginPick(logins.data, connector.name) : undefined;
  const [picks, setPicks] = useState<Record<string, SecretRef>>({});
  const chosen = choices ? pickedLogin(choices, picks[harness]) : undefined;
  const connectors = connector && chosen && !sameRef(chosen, login?.volume) ? { [connector.name]: chosen } : undefined;
  const loginFirst = !choices && connector && login && (login.state === loginEmpty || login.session) ? login : undefined;
  const nameError = displayNameError(name);
  const named = !!configs.data || !!configs.error;
  async function create() {
    if (!harness || pending || nameError || !named) return;
    setPending(true); setFailure(undefined);
    const displayName = name.trim() || defaultName;
    const fail = (failed: AgentFailure) => {
      const message = failed.message ?? "Request failed.";
      const stored = failed.step ? failed.config : undefined;
      report({ message: stored ? `Config ${stored.name} was stored; ${stepText[failed.step!] ?? failed.step} failed: ${message}` : message },
        { key: `agent-create:${displayName}`, title: `${failureHeading(failed)}: ${displayName}`, ...(stored ? { link: { href: catalogPageLink("configs", scopeOf(stored)), label: "View Config" } } : {}) },
        () => setFailure(failed));
    };
    try {
      const response = await apiFetch("/agents", { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(agentPayload({ harness, displayName, sources: answers.sources, project: answers.project, connectors })) });
      let body: { error?: AgentFailure } & Partial<CreatedAgent> = {};
      try { body = await response.json(); } catch { /* Use the HTTP status below. */ }
      if (!response.ok) { fail(body.error ?? { message: `Request failed (HTTP ${response.status})` }); return; }
      if (!body.config || !body.cell) { fail({ message: "The server created the agent but returned no cell. Refresh the inventory to find it." }); return; }
      onCreated(body as CreatedAgent, shown.current);
    } catch (error) {
      fail({ message: `The creation outcome could not be confirmed. Refresh the inventory before retrying. ${error instanceof Error ? error.message : ""}`.trim(), unconfirmed: true });
    } finally { setPending(false); }
  }
  const steps = [
    { title: "Harness", ready: !!harness, content: <>
      {templates.loading && !templates.data && <p role="status">Loading agent templates…</p>}
      {templates.error && <ErrorNotice error={templates.error} kind="Agent template" />}
      {templates.data && !available.length && <div className="new-agent-missing"><Notice tone="warning" title="No agent templates"><p>Agents are copied from the templates of the <code>default</code> team, and none is stored yet. Initialize stores them; see also <a className="text-link" href={teamsLink()}>Teams</a>.</p><InitializePrompt onChanged={onChanged} subject="the agent templates of the default team" /></Notice></div>}
      {list.length > 0 && <ChoiceCards legend="Harness" name="agent-harness" value={harness} disabled={pending} onChange={value => onAnswers({ harness: value })} options={list.map(template => ({
        value: template.harness, title: harnessTitle(template.harness), detail: template.name, missing: !template.exists,
        badge: <Badge tone={template.exists ? "success" : "warning"}>{template.exists ? "Template ready" : "Template missing"}</Badge>,
      }))} />}
    </> },
    { title: "Sources", ready: true, content: <SourcePicker revision={revision} disabled={pending} value={{ sources: answers.sources ?? [], project: answers.project ?? "" }} onChange={picks => onAnswers(picks)} /> },
    { title: "Name", ready: named && !nameError, content: <>
      <Field label="Name" hint={<>Any name, spaces included. Empty uses {named ? <code>{defaultName}</code> : "the default"}.</>} error={nameError || undefined}>
        <Input type="text" value={named ? name : ""} maxLength={63} placeholder={named ? defaultName : undefined} disabled={pending || !named} onChange={event => onAnswers({ name: event.target.value })} />
      </Field>
      {connector && choices && <LoginPickField title={connector.title || connector.name} choices={choices} picked={picks[harness]} disabled={pending} onPick={ref => setPicks(old => ({ ...old, [harness]: ref }))} />}
      {connector && loginFirst && <p className="description new-agent-login" role="note">{connector.title || connector.name} is not logged in for agents yet. Log in first, or create the agent and log in from its terminal.</p>}
    </> },
  ];
  return <StepFrame label="Standalone agent" steps={steps} step={answers.step} onStep={step => onAnswers({ step })} pending={pending} onCreate={() => void create()}
    intro="An agent that knows it runs in kukeon. Pick the stored Sources it clones and the one that is its project, or none and clone what you need in its terminal."
    actions={connector && loginFirst && <LoginButton connector={connector.name} title={connector.title || connector.name} volume={loginFirst.volume} state={loginFirst.state} running={!!loginFirst.session} method={loginFirst.method || undefined} idle="Log in first" disabled={pending} returnTo={hereLink()} />}>
    {failure && <Notice tone="danger" title={failureHeading(failure)}>
      <p>{failure.step && failure.config ? <>Config <a className="resource-name" href={catalogPageLink("configs", scopeOf(failure.config))}>{failure.config.name}</a> was stored; {stepText[failure.step] ?? failure.step} failed: {failure.message}</> : failure.message}</p>
    </Notice>}
  </StepFrame>;
}
