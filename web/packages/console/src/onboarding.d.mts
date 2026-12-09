import type { Connector, LoginIdentity, SecretRef } from "./connectors.mjs";

export const defaultTeam: string;
export const stepInitialize: string;
export const stepLogin: string;
export const stepGit: string;
export const stepMajordomo: string;
export const stepAgent: string;
export const kindRequired: string;
export const kindRecommended: string;
export const kindOptional: string;

export type Step = { id: string; kind: string; title: string; description: string; done: boolean };
export type AgentTemplateRef = { harness: string; name: string; realm?: string; space?: string; stack?: string; exists: boolean };
export type ChecklistInput = {
  teams?: Array<{ name: string }>;
  connectors?: Connector[];
  secrets?: unknown[];
  logins?: unknown[];
  templates?: AgentTemplateRef[];
  cells?: unknown[];
  configs?: unknown[];
  majordomoCells?: number;
};

export function teamsInitialized(teams: Array<{ name: string }> | undefined): boolean;
export function harnessConnectors(connectors: Connector[] | undefined): Connector[];
export function gitConnectors(connectors: Connector[] | undefined): Connector[];
export function gitIdentityConnector(connectors: Connector[] | undefined): Connector | undefined;
export function connectorSetUp(connector: Connector | undefined, secrets: unknown[] | undefined, logins: unknown[] | undefined): boolean;
export function recommendedFor(description: string | undefined): string;
export function notSetUpText(connector: { description?: string } | undefined): string;
export function harnessLoggedIn(connector: Connector | undefined, secrets: unknown[] | undefined, logins: unknown[] | undefined): boolean;
export type HarnessState = "logged-in" | "token" | "unknown" | "none";
export function harnessState(connector: Connector | undefined, secrets: unknown[] | undefined, login?: LoginIdentity, template?: AgentTemplateRef): HarnessState;
export type TemplateLogin = { connector: Connector; template?: AgentTemplateRef; login?: LoginIdentity };
export function templateReady(entry: TemplateLogin | undefined, secrets: unknown[] | undefined): boolean;
// A login found in this host's home (GET /api/connectors/host-logins, #1878).
export type HostLogin = { connector: string; harness: string; title?: string; identity: string; found: boolean; path?: string; login?: string; reason?: string };
export type HostLoginTeam = { team: string; role: string; config: string; state: "changed" | "unchanged" | "skipped" | "failed"; detail?: string };
export type HostLoginResult = { connector: string; mode: string; identity: string; path?: string; linked: boolean; teams: HostLoginTeam[]; error?: string };
export function hostLoginFor(hostLogins: HostLogin[] | undefined, connector: { name: string } | undefined): HostLogin | undefined;
export function usesHostLogin(entry: TemplateLogin | undefined): boolean;
export function kukeonLogin(entry: TemplateLogin | undefined, logins: unknown[] | undefined): { volume: SecretRef; identity?: LoginIdentity } | undefined;
export function hostChoiceSummary(result: Partial<HostLoginResult> | undefined): { lines: string[]; failed: boolean; changed: boolean };
export function configLogin(logins: unknown[] | undefined, connector: { name: string } | undefined, config: { name: string; realm?: string } | undefined): LoginIdentity | undefined;
export function harnessConnector(connectors: Connector[] | undefined, harness: string | undefined): Connector | undefined;
export function templateLogins(connectors: Connector[] | undefined, logins: unknown[] | undefined, templates: AgentTemplateRef[] | undefined): TemplateLogin[];
export function hasAgentCell(rows: unknown[] | undefined, configs: unknown[] | undefined): boolean;
export function checklist(input?: ChecklistInput): Step[];
export function requiredOpen(items: Step[] | undefined): Step[];
export function progress(items: Step[] | undefined): { done: number; total: number };
export function stepState(item: Step | undefined): string;
export function firstRun(items: Step[] | undefined): boolean;
export function nextStep(items: Step[] | undefined): string;
export function loginSessionEnded(input?: { seen?: boolean; found?: boolean; state?: string }): boolean;
export function loginOutcome(logins: unknown[] | undefined, connector: string, volume: Partial<SecretRef> | undefined): { kind: "failed" | "logged-in" | "empty"; message: string };
