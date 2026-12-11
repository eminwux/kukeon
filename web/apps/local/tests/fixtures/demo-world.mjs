// The demo world of the docs screenshots (#1965): a small, invented kukeon host the screenshot spec
// (screenshots.spec.mjs) answers the API from. Like the other browser tests it runs the packaged
// `kuke serve` against a missing daemon socket (server.mjs) and answers every request with page.route,
// so no daemon is reached and no terminal session is real.
//
// Everything here is fake and safe to publish: no token, password, key, email address, IP address or
// real hostname. Identities carry a name only, terminal text is invented, and an address that must be a
// URL uses the reserved .test domain.
import { startServer, signIn } from "../server.mjs";

export { startServer, signIn };

// The scope every demo cell lives in.
export const scope = { realm: "default", space: "default", stack: "default" };
const scopeParts = [scope.realm, scope.space, scope.stack];

// The fixed moment the screenshots are taken at, so dates, ages and "Next fire" never move.
export const now = new Date("2026-12-01T09:30:00Z");
const minutesAgo = minutes => new Date(now.getTime() - minutes * 60_000).toISOString();

// The harness labels of a team Config (cells.mjs, majordomo.tsx).
const labels = (team, role, harness, extra = {}) => ({ "kukeon.io/team": team, "kukeon.io/role": role, "kukeon.io/harness": harness, ...extra });

// The connectors the demo host offers: the Claude and Codex harnesses, each logging in through a state
// volume, and the git identity cells clone and sign with.
const harnessConnector = (name, title) => ({
  name, title, description: `How a ${title} agent authenticates.`, group: `${name}-auth`, harness: name, scopes: ["realm", "space", "stack"], secretTypes: ["opaque"], fields: [],
  methods: [
    { name: "login", component: `${name}-login`, delivery: "stateVolume", login: true, default: true, description: `The ${title} login kept in the state volume.` },
    { name: "api-key", component: `${name}-key`, delivery: "env", slot: `${name}-key`, envName: `${name.toUpperCase()}_API_KEY`, description: "An API key." },
  ],
});
const gitConnector = {
  name: "git", title: "Git", description: "The identity a cell clones and signs with.", delivery: "git", optional: true, scopes: ["realm", "space", "stack"], secretTypes: ["ssh-key", "basic-auth"], methods: [],
  fields: [{ name: "author", type: "person", help: "Commit author." }, { name: "hosts", type: "list", required: true, help: "Hosts the secret authenticates." }],
};

// A CellConfig document.
const config = (name, { labels: own, annotations, blueprint, values, schedule, status } = {}) => ({
  apiVersion: "v1beta1", kind: "CellConfig",
  metadata: { name, ...scope, ...(own ? { labels: own } : {}), ...(annotations ? { annotations } : {}) },
  spec: { blueprint: { name: blueprint ?? name, realm: "default" }, ...(values ? { values } : {}), ...(schedule ? { schedule } : {}) },
  ...(status ? { status } : {}),
});

// A Cell document. containers are the cell's attachable containers.
function cell(name, { labels: own, annotations, provenance, image, container = "shell", state = "Ready", createdAt = minutesAgo(90) } = {}) {
  return {
    apiVersion: "v1beta1", kind: "Cell",
    metadata: { name, ...(own ? { labels: own } : {}), ...(annotations ? { annotations } : {}) },
    spec: { realmId: scope.realm, spaceId: scope.space, stackId: scope.stack, containers: [{ id: container, image, attachable: true }], ...(provenance ? { provenance } : {}) },
    status: { state, createdAt },
  };
}
const agentCell = (name, configName, harness) => cell(name, {
  labels: { "kukeon.io/config": configName, "kukeon.io/role": "agent", "kukeon.io/harness": harness },
  provenance: { bindingKind: "config", bindingRef: { name: configName, ...scope } },
  image: `kukeon.internal/${harness}:demo`, container: "agent",
});

// The terminal screens the Workbench tiles poll and the cell terminals attach to. The text is invented,
// short and plausible; it does not reproduce a vendor's interface.
const prompt = "root@debian-1:~# ";
export const terminals = {
  "debian-1": [
    `${prompt}uname -sr`,
    "Linux 6.12.0-kukeon",
    `${prompt}apt list --installed | head -4`,
    "Listing...",
    "apt/stable 3.0.3 amd64",
    "base-files/stable 13.8 amd64",
    "bash/stable 5.2.37 amd64",
    prompt,
  ],
  "kubectl-1": [
    "$ kubectl version --client",
    "Client Version: v1.34.2",
    "Kustomize Version: v5.7.1",
    "$ kubectl config current-context",
    "demo",
    "$ ",
  ],
  claude: [
    "> Add a --dry-run flag to",
    "  the release script",
    "",
    "  Read scripts/release.sh",
    "  Edit scripts/release.sh +14 -2",
    "  Ran release.sh --dry-run: ok",
    "",
    "> ",
  ],
  codex: [
    "> Fix the broken docs anchor",
    "",
    "  docs/guide.md links to",
    "  #getting-started; the heading",
    "  is \"Get started\".",
    "  Updated the link.",
    "",
    "> ",
  ],
};
const terminalOf = name => name.startsWith("default-agent-claude") ? terminals.claude : name.startsWith("default-agent-codex") ? terminals.codex : terminals[name];

// The screens of the console world (demoWorld({ console: true })), the six cells the frame shots show. A
// Shell's prompt is the shell harness's own, `shell> `, as in the live terminal shots. debian-1 is the cell
// the side panel holds, so its screen is longer than a tile's eight rows.
const consoleTerminals = {
  "debian-1": [
    "shell> uname -sr",
    "Linux 6.12.0-kukeon",
    "shell> cat /etc/os-release | head -2",
    'PRETTY_NAME="Debian GNU/Linux 13 (trixie)"',
    'NAME="Debian GNU/Linux"',
    "shell> echo $SHELL",
    "/bin/bash",
    "shell> ls docs",
    "README.md  guide.md  scripts",
    "shell> wc -l docs/guide.md",
    "212 docs/guide.md",
    "shell> ",
  ],
  "kali-1": [
    "shell> grep ^ID /etc/os-release",
    "ID=kali",
    "ID_LIKE=debian",
    "shell> uname -sr",
    "Linux 6.12.0-kukeon",
    "shell> apt --version",
    "apt 3.0.3 (amd64)",
    "shell> ",
  ],
  "alpine-1": [
    "shell> head -2 /etc/os-release",
    'NAME="Alpine Linux"',
    "ID=alpine",
    "shell> uname -sr",
    "Linux 6.12.0-kukeon",
    "shell> apk --version",
    "apk-tools 2.14.9",
    "shell> ",
  ],
  "docs-writer-claude-9c1e44": [
    "> Check the links in",
    "  docs/guide.md",
    "",
    "  Read docs/guide.md",
    "  Ran scripts/check-links.sh",
    "  14 links, 1 broken",
    "",
    "> ",
  ],
};
// What each console-world cell uses, in the order of world.cells: memory in MiB, and CPUs. The host's
// totals (GET /api/usage) are larger: they count the kuke-system realm too.
const consoleUsage = [[640, 0.42], [598, 0.31], [512, 0.24], [180, 0.02], [264, 0.05], [96, 0.01]];
const consoleTotalCPUs = 1.2;
// The seconds between two usage reads, as the server's clock tells them.
const usageReadSeconds = 5;

// demoWorld is the daemon state the API answers from. onboarding picks the host's first-run state:
// "done" (every required Get started step done) or "login" (initialized, no harness logged in, no agent).
// console picks the six cells of the frame shots (console, console-narrow and manage): the two Standalone
// agents, an agent of the docs team and three Shells, whose usage has a CPU figure from the second read on.
export function demoWorld({ onboarding = "done", console: frame = false } = {}) {
  const done = onboarding === "done";
  const world = {
    connectors: [harnessConnector("claude", "Claude"), harnessConnector("codex", "Codex"), gitConnector],
    blueprints: ["claude-host", "codex-host", "docs-writer-claude"].map(name => ({ apiVersion: "v1beta1", kind: "CellBlueprint", metadata: { name, realm: "default" }, spec: {} })),
    teams: [
      { name: "kuke", realm: "default", system: true, roles: ["majordomo"], rolesInherited: false, harnesses: ["claude", "codex"], harnessesInherited: false, configs: ["kuke-majordomo-claude", "kuke-majordomo-codex"] },
      { name: "default", realm: "default", system: true, roles: ["agent"], rolesInherited: false, harnesses: ["claude", "codex"], harnessesInherited: false, configs: ["default-agent-claude", "default-agent-codex"] },
      ...(done ? [{ name: "docs", realm: "default", roles: ["writer", "reviewer"], rolesInherited: false, harnesses: ["claude"], harnessesInherited: false, configs: ["docs-writer-claude", "docs-reviewer-claude", "docs-writer-claude-link-check"] }] : []),
    ],
    configs: [
      config("kuke-majordomo-claude", { labels: labels("kuke", "majordomo", "claude"), blueprint: "claude-host" }),
      config("kuke-majordomo-codex", { labels: labels("kuke", "majordomo", "codex"), blueprint: "codex-host" }),
      config("default-agent-claude", { labels: labels("default", "agent", "claude", { "kukeon.io/template": "true" }), blueprint: "claude-host" }),
      config("default-agent-codex", { labels: labels("default", "agent", "codex", { "kukeon.io/template": "true" }), blueprint: "codex-host" }),
    ],
    secrets: [],
    logins: [],
    cells: [],
  };
  // Each agent template logs in through its own state volume: logged in once the host is set up.
  const login = harness => ({
    connector: harness, method: "login", volume: { name: `default-agent-${harness}-state`, ...scope }, exists: true, tagged: false,
    login: { state: done ? "logged in" : "empty" }, usedBy: [{ name: `default-agent-${harness}`, ...scope, role: "default/agent" }],
  });
  world.logins = [login("claude"), login("codex")];
  if (done) {
    world.secrets.push({ apiVersion: "v1beta1", kind: "Secret", metadata: { name: "git-ssh", realm: "default" }, spec: { type: "ssh-key", connector: "git", identity: { author: "Demo identity" } } });
    world.configs.push(
      config("default-agent-claude-7f3a2c", { labels: { "kukeon.io/role": "agent", "kukeon.io/harness": "claude" }, annotations: { "kukeon.io/agent-template": "default-agent-claude" }, blueprint: "claude-host" }),
      config("default-agent-codex-4b9e1d", { labels: { "kukeon.io/role": "agent", "kukeon.io/harness": "codex" }, annotations: { "kukeon.io/agent-template": "default-agent-codex" }, blueprint: "codex-host" }),
      config("docs-writer-claude", { labels: labels("docs", "writer", "claude"), blueprint: "docs-writer-claude", values: { STATE_VOLUME: "docs-writer-claude-state", PROJECT: "docs" } }),
      config("docs-reviewer-claude", { labels: labels("docs", "reviewer", "claude"), blueprint: "docs-writer-claude", values: { STATE_VOLUME: "docs-reviewer-claude-state", PROJECT: "docs" } }),
      config("docs-writer-claude-link-check", {
        labels: labels("docs", "writer", "claude", { "kukeon.io/task": "link-check" }), blueprint: "docs-writer-claude",
        values: { STATE_VOLUME: "docs-writer-claude-state", PROJECT: "docs" },
        schedule: { cron: "0 6 * * *" },
        status: { schedule: { lastScheduleTime: "2026-12-01T06:00:00Z", nextScheduleTime: "2026-12-02T06:00:00Z", skippedFires: 0, lastError: "" } },
      }),
    );
    world.cells.push(
      cell("debian-1", { image: "docker.io/library/debian:stable-slim", createdAt: minutesAgo(42) }),
      cell("kubectl-1", { image: "bitnami/kubectl:latest", createdAt: minutesAgo(35) }),
      agentCell("default-agent-claude-7f3a2c-1a2b3c", "default-agent-claude-7f3a2c", "claude"),
      agentCell("default-agent-codex-4b9e1d-5d6e7f", "default-agent-codex-4b9e1d", "codex"),
    );
  }
  if (done && frame) {
    world.console = true;
    world.cells = [
      agentCell("default-agent-claude-7f3a2c-1a2b3c", "default-agent-claude-7f3a2c", "claude"),
      agentCell("default-agent-codex-4b9e1d-5d6e7f", "default-agent-codex-4b9e1d", "codex"),
      cell("docs-writer-claude-9c1e44", {
        labels: { "kukeon.io/config": "docs-writer-claude", ...labels("docs", "writer", "claude") },
        provenance: { bindingKind: "config", bindingRef: { name: "docs-writer-claude", ...scope } },
        image: "kukeon.internal/claude:demo", container: "agent", createdAt: minutesAgo(50),
      }),
      cell("debian-1", { image: "docker.io/library/debian:stable-slim", createdAt: minutesAgo(42) }),
      cell("kali-1", { image: "docker.io/kalilinux/kali-rolling:latest", createdAt: minutesAgo(35) }),
      cell("alpine-1", { image: "docker.io/library/alpine:latest", createdAt: minutesAgo(28) }),
    ];
  }
  world.templates = ["claude", "codex"].map(harness => ({ harness, name: `default-agent-${harness}`, ...scope, exists: true }));
  // The docs team's page (teams-page.tsx): its roles, its scheduled task and its Configs.
  world.teamView = {
    project: { alias: "project", stored: "docs", url: "git.example.test/demo/docs", ref: "branch main", clonePath: "/home/user/docs", identity: "git-ssh", declared: true },
    sources: { inherited: true, items: [{ alias: "roles", stored: "roles", url: "git.example.test/demo/roles", ref: "branch main", clonePath: "/home/user/roles", declared: false }] },
    roles: { inherited: false, items: [
      { name: "writer", source: "roles", path: "writer", harnesses: ["claude"], harnessesFrom: "team", image: ["go"], secrets: [], allTasks: true, selected: [] },
      { name: "reviewer", source: "roles", path: "reviewer", harnesses: ["claude"], harnessesFrom: "team", image: [], secrets: [], allTasks: true, selected: [] },
    ] },
    harnesses: { inherited: false, items: [{ name: "claude" }] },
    connectors: { inherited: true, items: [] },
    tasks: [{ role: "writer", task: "link-check", config: "docs-writer-claude-link-check", scope: scopeParts, schedule: { cron: "0 6 * * *", suspend: false }, status: { lastScheduleTime: "2026-12-01T06:00:00Z", nextScheduleTime: "2026-12-02T06:00:00Z", skippedFires: 0, lastError: "" } }],
    configs: [
      { name: "docs-writer-claude", scope: scopeParts, role: "writer" },
      { name: "docs-reviewer-claude", scope: scopeParts, role: "reviewer" },
      { name: "docs-writer-claude-link-check", scope: scopeParts, role: "writer", task: "link-check" },
    ],
  };
  world.terminalOf = world.console ? name => consoleTerminals[name] ?? terminalOf(name) : terminalOf;
  return world;
}

const json = value => ({ json: value });
const notFound = message => ({ status: 404, json: { error: { code: "not_found", message } } });
const ready = name => ({ apiVersion: "v1beta1", metadata: { name }, status: { state: "Ready" } });

// The screen a tile polls (GET …/screenshot).
const screenOf = lines => ({ container: "shell", cols: 80, rows: 24, cursorX: 0, cursorY: lines.length - 1, cursorVisible: true, altScreen: false, text: lines.join("\n") });

// mockDemoAPI answers every API route the screenshots reach from the world. Requests nothing answers are
// recorded in world.unhandled, and get the daemon-unavailable answer the missing socket would give.
export async function mockDemoAPI(page, world) {
  world.unhandled = [];
  const named = name => world.cells.find(item => item.metadata.name === name);
  await page.route("**/api/**", route => {
    const request = route.request();
    const url = new URL(request.url());
    // The session is signIn's (or the sign-in shot's) to answer.
    if (url.pathname === "/api/session") return route.fallback();
    world.unhandled.push(`${request.method()} ${url.pathname}${url.search}`);
    return route.fulfill({ status: 503, json: { error: { code: "unavailable", message: "demo: not mocked" } } });
  });
  await page.route("**/api/realms**", route => {
    const url = new URL(route.request().url());
    const parts = url.pathname.split("/").filter(Boolean).slice(1).map(decodeURIComponent);
    // realms, spaces and stacks: the one default scope.
    if (parts.length === 1 || parts.length === 3 || parts.length === 5) return route.fulfill(json([ready("default")]));
    if (parts.length === 2 || parts.length === 4 || parts.length === 6) return route.fulfill(json({ ...ready(parts.at(-1)), spec: parts.length === 2 ? { namespace: `${parts[1]}.kukeon.io` } : {} }));
    if (parts.length === 7) return route.fulfill(json(world.cells));
    const found = named(parts[7]);
    if (!found) return route.fulfill(notFound("cell not found"));
    if (parts.length === 8) return route.fulfill(json(found));
    const tail = parts.slice(8);
    if (tail[0] === "screenshot") { const lines = world.terminalOf(found.metadata.name); return route.fulfill(lines ? json(screenOf(lines)) : { status: 404, json: { error: { code: "screen_unavailable", message: "no screen" } } }); }
    if (tail[0] === "containers" && tail.length === 1) return route.fulfill(json(found.spec.containers.map(item => ({ id: item.id, attachable: true, image: item.image }))));
    if (tail.at(-1) === "recording") return route.fulfill(json({ format: "asciicast", segments: [] }));
    if (tail.at(-1) === "log") return route.fulfill({ status: 404, json: { error: { code: "log_unavailable", message: "container log stream unavailable" } } });
    return route.fulfill(json(ready(parts.at(-1))));
  });
  await page.route(url => url.pathname.startsWith("/api/catalog/"), route => {
    const url = new URL(route.request().url());
    const [, , , kind, name] = url.pathname.split("/");
    const list = { configs: world.configs, blueprints: world.blueprints, secrets: world.secrets, volumes: [] }[kind] ?? [];
    if (!name) return route.fulfill(json(list));
    const found = list.find(item => item.metadata.name === decodeURIComponent(name));
    return route.fulfill(found ? json(found) : notFound(`${kind} not found`));
  });
  await page.route(url => url.pathname === "/api/teams" || url.pathname.startsWith("/api/teams/"), route => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/teams") return route.fulfill(json({ teams: world.teams }));
    const team = world.teams.find(item => item.name === decodeURIComponent(path.split("/")[3]));
    if (!team) return route.fulfill(notFound("team not found"));
    return route.fulfill(json({ summary: team, document: `apiVersion: v1beta1\nkind: Team\nmetadata:\n  name: ${team.name}\n  realm: default\n`, view: team.name === "docs" ? world.teamView : { ...world.teamView, roles: { inherited: false, items: [] }, tasks: [], configs: [] } }));
  });
  await page.route(url => url.pathname === "/api/sources", route => route.fulfill(json({ sources: [], defaultRoles: [], defaultHarnesses: [], installedHarnesses: ["claude", "codex"] })));
  await page.route(url => url.pathname === "/api/agents/templates", route => route.fulfill(json({ templates: world.templates })));
  await page.route(url => url.pathname === "/api/health/reports", route => route.fulfill(json([])));
  // The Workbench's resource usage (#2023): a modest host, and each cell's memory. The clock is fixed, so the
  // strip and the tiles show one read: memory alone, CPU measuring. The console world answers each read a
  // few seconds after the one before, with the CPU time its cells used meanwhile, so the strip and the
  // tiles show a CPU figure from the second read on.
  let usageReads = 0;
  await page.route(url => url.pathname === "/api/usage", route => {
    const value = bytes => ({ state: "set", raw: String(bytes), value: bytes });
    if (world.console) {
      usageReads += 1;
      const cpuUsec = cpus => value(Math.round(cpus * usageReadSeconds * 1_000_000 * usageReads));
      return route.fulfill(json({
        readAt: new Date(now.getTime() + usageReads * usageReadSeconds * 1000).toISOString(),
        host: { cpus: 8, memoryBytes: 32 * 1024 ** 3, source: "host", cpusSource: "host", memorySource: "host" },
        total: { cgroupPath: "/kukeon", exists: true, memoryCurrent: value(Math.round(3.4 * 1024 ** 3)), cpuUsageUsec: cpuUsec(consoleTotalCPUs) },
        realms: [],
        cells: world.cells.map((cell, i) => ({ scope: { kind: "cell", ...scope, cell: cell.metadata.name }, cgroupPath: `/kukeon/${scopeParts.join("/")}/${cell.metadata.name}`, exists: true, memoryCurrent: value(consoleUsage[i][0] * 1024 ** 2), cpuUsageUsec: cpuUsec(consoleUsage[i][1]) })),
      }));
    }
    return route.fulfill(json({
      readAt: now.toISOString(),
      host: { cpus: 8, memoryBytes: 32 * 1024 ** 3, source: "host", cpusSource: "host", memorySource: "host" },
      total: { cgroupPath: "/kukeon", exists: true, memoryCurrent: value(Math.round(3.4 * 1024 ** 3)), cpuUsageUsec: value(912_500_000) },
      realms: [],
      cells: world.cells.map((cell, i) => ({ scope: { kind: "cell", ...scope, cell: cell.metadata.name }, cgroupPath: `/kukeon/${scopeParts.join("/")}/${cell.metadata.name}`, exists: true, memoryCurrent: value((180 + 64 * i) * 1024 ** 2), cpuUsageUsec: value(4_000_000 * (i + 1)) })),
    }));
  });
  // The connection footer stays collapsed, so neither the socket nor the version is in a shot.
  await page.route(url => url.pathname === "/api/connection", route => route.fulfill(json({ endpoint: "unix:///run/kukeon/kukeond.sock", version: "v0.0.0-demo", daemonVersion: "v0.0.0-demo" })));
  // No terminal has output nobody read: no unread dot on a tile or in the sidebar.
  await page.route(url => url.pathname === "/api/terminal-activity", route => {
    const asked = new URL(route.request().url()).searchParams.getAll("cell");
    return route.fulfill(json({ cells: asked.map(cell => ({ scope: cell.split("/"), container: "shell", startedAt: minutesAgo(60), bytesOut: 0, bytesIn: 0, idleMs: 60_000 })) }));
  });
  await page.route(url => url.pathname === "/api/connectors" || url.pathname.startsWith("/api/connectors/"), route => {
    const parts = new URL(route.request().url()).pathname.split("/").filter(Boolean);
    if (parts.length === 2) return route.fulfill(json(world.connectors));
    if (parts[2] === "logins") return route.fulfill(json(world.logins));
    if (parts[2] === "host-logins") return route.fulfill(json({ logins: [], warning: "" }));
    if (parts[2] === "status") return route.fulfill(json(world.connectors.map(connector => ({ connector: connector.name, configs: 0, missing: [] }))));
    if (parts[2] === "defaults") return route.fulfill(json([]));
    return route.fulfill(json([]));
  });
}

// attachTerminals answers every attach with the cell's invented screen, as the terminal's first output.
export async function attachTerminals(page, world) {
  await page.routeWebSocket("**/attach", socket => {
    const cellName = decodeURIComponent(new URL(socket.url()).pathname.split("/")[9] ?? "");
    const lines = world.terminalOf(cellName) ?? ["$ "];
    socket.send(JSON.stringify({ type: "ready" }));
    socket.send(Buffer.from(lines.join("\r\n")));
  });
}
