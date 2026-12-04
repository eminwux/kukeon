import { useCallback, useEffect, useMemo, useState } from "react";
import { useResource } from "./request";
import type { InventoryResource } from "./inventory";
import type { Connector } from "./connectors.mjs";
import type { TeamSummary } from "./teams.mjs";
import { checklist, firstRun, gitIdentityConnector, templateLogins, type AgentTemplateRef, type HostLogin, type Step, type TemplateLogin } from "./onboarding.mjs";

// The onboarding state of the host (#1694), read once by the app: the Get
// started card shows it, and the shell hides the sidebar and majordomo while
// the host is in its first run (firstRun). Every input is data the web UI
// already reads; nothing is stored.

export type Onboarding = {
  items: Step[];
  // ready: every input answered, with data or an error.
  ready: boolean;
  // loading: an input is being read (again); its last data stays meanwhile.
  loading: boolean;
  // firstRun: the host is not initialized yet (onboarding.mjs firstRun). Until
  // its inputs load it is what this browser last saw, so a set-up host does
  // not flash a hidden sidebar; when an input fails it is false, so a daemon
  // error never hides the sidebar.
  firstRun: boolean;
  teamsLoaded: boolean;
  harnesses: TemplateLogin[];
  // hostLogins: the logins found in this host's home (#1878), and the access
  // warning to accept before one is used. A failed read offers none.
  hostLogins: HostLogin[] | undefined;
  hostWarning: string;
  git: Connector | undefined;
  logins: unknown[] | undefined;
  secrets: unknown[] | undefined;
  // relogin re-reads the login identities.
  relogin: () => void;
};

// The last first-run state this browser saw; a browser that never saw one
// starts in first run.
const firstRunKey = "kukeon-first-run";
function storedFirstRun(): boolean {
  try { return localStorage.getItem(firstRunKey) !== "false"; } catch { return true; }
}

export function useOnboarding(revision: number, inventory: InventoryResource, configs: unknown[] | undefined, majordomoCells: number): Onboarding {
  const teams = useResource<{ teams: TeamSummary[] }>("/teams", revision);
  const catalog = useResource<Connector[]>("/connectors", revision);
  const secrets = useResource<unknown[]>("/catalog/secrets", revision);
  const templates = useResource<{ templates: AgentTemplateRef[] }>("/agents/templates", revision);
  const hostLogins = useResource<{ logins: HostLogin[]; warning: string }>("/connectors/host-logins", revision);
  // While a login session runs the login identities are re-read, so the Log in
  // step completes in place when the identity cell ends.
  const [tick, setTick] = useState(0);
  const relogin = useCallback(() => setTick(value => value + 1), []);
  const logins = useResource<unknown[]>("/connectors/logins", revision + tick);
  const loginRunning = (logins.data ?? []).some(item => !!(item as { session?: unknown } | null)?.session);
  useEffect(() => {
    if (!loginRunning) return undefined;
    const timer = window.setInterval(() => setTick(value => value + 1), 3000);
    return () => window.clearInterval(timer);
  }, [loginRunning]);
  const cells = inventory.data?.rows[3];
  const items = useMemo(() => checklist({ teams: teams.data?.teams, connectors: catalog.data, secrets: secrets.data, logins: logins.data, templates: templates.data?.templates, cells, configs, majordomoCells }),
    [teams.data, catalog.data, secrets.data, logins.data, templates.data, cells, configs, majordomoCells]);
  const ready = [teams, catalog, secrets, templates, logins].every(resource => !!resource.data || !!resource.error) && !!inventory.data && !!configs;
  // firstRun is decided by the teams (Initialize). It waits for the checklist reads it always waited for, so a
  // failed one still shows the sidebar.
  const deciding = [teams, catalog, secrets, logins, templates];
  const known = deciding.every(resource => !!resource.data);
  const failed = deciding.some(resource => !resource.data && !!resource.error);
  const [cached] = useState(storedFirstRun);
  const setup = known ? firstRun(items) : failed ? false : cached;
  useEffect(() => {
    if (!known) return;
    try { localStorage.setItem(firstRunKey, String(setup)); } catch { /* per-browser convenience only */ }
  }, [known, setup]);
  const harnesses = useMemo(() => templateLogins(catalog.data, logins.data, templates.data?.templates), [catalog.data, logins.data, templates.data]);
  return {
    items, ready, loading: [teams, catalog, secrets, templates, logins].some(resource => resource.loading), firstRun: setup, teamsLoaded: !!teams.data,
    harnesses, git: gitIdentityConnector(catalog.data), logins: logins.data, secrets: secrets.data,
    hostLogins: hostLogins.data?.logins, hostWarning: hostLogins.data?.warning ?? "",
    relogin,
  };
}
