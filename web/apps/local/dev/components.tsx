import { StrictMode, useState, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import {
  Badge, Button, Checkbox, CollectionState, Count, DataTable, Dialog, Disclosure, FactList, Field, Icon, Input, Menu, Meter, MeterState, Notice, PageHeader,
  Pagination, Radio, ScopePath, Section, Segmented, Select, Sparkline, Stepper, Switch, Tabs, Tag, Textarea, Tile, Toast, Toolbar, UsageMeter, Well,
} from "@kukeon/ui";
import "@kukeon/console/style.css";
import "./gallery.css";

// The development-only component gallery (#1950). tests/components.spec.mjs opens it under the Vite dev
// server to check each component at 390px, its focus ring and its hit target; with ?palette=debug it shows
// the test palette on every component.
type Row = { name: string; scope: string[]; state: string; restarts: number };
const rows: Row[] = [
  { name: "api", scope: ["dev", "shared", "services"], state: "Ready", restarts: 0 },
  { name: "worker", scope: ["dev", "shared", "a-rather-long-stack-name-for-truncation"], state: "Stopped", restarts: 12 },
  { name: "migrate", scope: ["prod", "shared", "jobs"], state: "Failed", restarts: 104 },
  // Long enough to wrap when the table stacks at 390px.
  { name: "a-cell-name-long-enough-to-wrap-onto-a-second-line", scope: ["prod", "shared", "jobs"], state: "Ready", restarts: 1 },
];

function Example({ name, children }: { name: string; children: ReactNode }) {
  return <div className="gallery-example" data-component={name}><h2 className="gallery-name">{name}</h2>{children}</div>;
}

function Gallery() {
  const [selected, setSelected] = useState(new Set<string>(["api"]));
  const [mode, setMode] = useState<"workspace" | "manage">("workspace");
  const [on, setOn] = useState(true);
  const [page, setPage] = useState(0);
  const [dialog, setDialog] = useState(false);
  const [toast, setToast] = useState(true);
  const [open, setOpen] = useState(true);
  return <main className="gallery">
    <Example name="PageHeader"><PageHeader title="api" scope={["dev", "shared", "services"]} back={{ href: "#cells", label: "Cells" }} action={<Button variant="primary" icon="create">New cell</Button>} /></Example>
    <Example name="Button"><Toolbar label="Buttons">
      <Button variant="primary">Create</Button><Button>Cancel</Button><Button variant="danger" icon="delete">Delete</Button>
      <Button size="sm">Small</Button><Button size="lg">Large</Button><Button busy icon="restart">Restarting</Button><Button disabled>Disabled</Button>
      <Button icon="kill" label="Kill cell api" variant="danger" /><Button icon="delete" label="Delete cell api" variant="danger" /><Button icon="purge" label="Purge cell api" variant="danger" />
    </Toolbar></Example>
    <Example name="Toolbar"><Toolbar label="Cell actions"><Button icon="start">Start</Button><Button icon="stop">Stop</Button><Menu label="More actions" items={[{ label: "Restart", onSelect: () => {} }, { label: "Kill", onSelect: () => {}, danger: true }, { label: "Purge", onSelect: () => {}, danger: true, disabled: true }]} /></Toolbar></Example>
    <Example name="Menu"><Menu label="Cell menu" items={[{ label: "Attach", onSelect: () => {} }, { label: "Delete", onSelect: () => {}, danger: true }]} /></Example>
    <Example name="Field">
      <Field label="Name" hint="Lowercase letters, digits and dashes." required><Input defaultValue="api" /></Field>
      <Field label="Port" error="Enter a port between 1 and 65535."><Input defaultValue="99999" inputMode="numeric" /></Field>
    </Example>
    <Example name="Input"><Field label="Image"><Input placeholder="ghcr.io/org/image:tag" /></Field></Example>
    <Example name="Select"><Field label="Realm"><Select defaultValue="dev"><option>dev</option><option>prod</option></Select></Field></Example>
    <Example name="Textarea"><Field label="Environment" hint="One NAME=value per line."><Textarea defaultValue={"PORT=8080\nREGION=eu"} /></Field></Example>
    <Example name="Checkbox"><Checkbox label="Start the cell after creating it" defaultChecked /><Checkbox label="Attach a terminal" hint="Needs an attachable container." /><Checkbox label="Unavailable" disabled /></Example>
    <Example name="Radio"><Radio name="policy" label="Delete" defaultChecked /><Radio name="policy" label="Retain" /></Example>
    <Example name="Switch"><Switch label="Show unread bytes" checked={on} onChange={setOn} /></Example>
    <Example name="Tabs"><Tabs label="Cell sections" tabs={[{ id: "o", label: "Overview", href: "#overview", current: true }, { id: "l", label: "Logs", href: "#logs" }, { id: "d", label: "Document", href: "#document" }]} /></Example>
    <Example name="Segmented"><Segmented label="View" value={mode} onChange={setMode} options={[{ value: "workspace", label: "Workspace", icon: "terminal" }, { value: "manage", label: "Manage", icon: "manage" }]} /></Example>
    <Example name="Stepper"><Stepper label="New identity" steps={[{ label: "Kind", state: "done", onSelect: () => {} }, { label: "Value", state: "current" }, { label: "Review", state: "todo" }]} /></Example>
    <Example name="DataTable"><DataTable label="Cells" rows={rows} rowKey={row => row.name} selected={selected} onSelect={setSelected}
      columns={[{ key: "name", header: "Name", cell: row => <a className="resource-name" href={`#${row.name}`}>{row.name}</a> }, { key: "scope", header: "Scope", cell: row => <ScopePath parts={row.scope} /> }, { key: "state", header: "State", cell: row => <Badge state={row.state} /> }, { key: "restarts", header: "Restarts", kind: "numeric", cell: row => row.restarts }]}
      actions={row => <Button icon="delete" label={`Delete cell ${row.name}`} size="sm" variant="danger" />} /></Example>
    <Example name="Pagination"><Pagination page={page} pageSize={25} total={33} onPage={setPage} /></Example>
    <Example name="Section"><Section title="Overview" actions={<Button size="sm">Edit</Button>}><FactList facts={[{ term: "Image", value: "ghcr.io/eminwux/kukeon:v0.10.0", mono: true }, { term: "Restarts", value: 3 }]} /></Section></Example>
    <Example name="FactList"><FactList facts={[{ term: "Digest", value: "sha256:fedcba9876543210", mono: true }, { term: "Size", value: "123.4 MB" }]} /></Example>
    <Example name="Notice"><Notice title="Daemon unreachable" tone="danger" action={<Button size="sm">Retry</Button>}>The inventory is from 2 minutes ago.</Notice><Notice tone="warning">Configuration out of sync.</Notice><Notice>Cells refresh every minute.</Notice></Example>
    <Example name="CollectionState"><CollectionState state="empty" noun="cells" action={<Button variant="primary">New cell</Button>} /><CollectionState state="no-results" noun="cells" action={<Button>Clear filter</Button>} /><CollectionState state="failed" noun="cells" detail="connection refused" action={<Button>Retry</Button>} /><CollectionState state="loading" noun="cells" /></Example>
    <Example name="Badge"><Badge state="Ready" /> <Badge state="Failed" /> <Badge tone="info">Creating a long state</Badge> <Count value={42} label="cells" /></Example>
    <Example name="Tag"><Tag>kukeon.io/team: web</Tag> <Tag>template</Tag></Example>
    <Example name="Dialog"><Button variant="danger" onClick={() => setDialog(true)}>Delete…</Button>
      <Dialog open={dialog} title="Delete cell api?" onClose={() => setDialog(false)} actions={<><Button onClick={() => setDialog(false)}>Cancel</Button><Button variant="danger" onClick={() => setDialog(false)}>Delete</Button></>}>The cell and its containers are removed.</Dialog></Example>
    <Example name="Toast">{toast ? <Toast tone="success" title="api" onDismiss={() => setToast(false)}>Cell started.</Toast> : <Button onClick={() => setToast(true)}>Show toast</Button>}</Example>
    <Example name="Well"><Well label="Log">{"2026-01-02T03:04:05Z listening on :8080\n2026-01-02T03:04:06Z GET /healthz 200 0.4ms"}</Well></Example>
    <Example name="Tile"><div className="gallery-tiles"><Tile label="Cells" value={128} detail="3 failed" href="#cells" /><Tile label="Restarts" value="1,024" /></div></Example>
    <Example name="Meter"><div className="gallery-meters">
      <Meter label="Memory" ratio={0.3} valueText="312 MiB of 1 GiB, 30%" /><span>312 MiB / 1 GiB · 30%</span>
      <Meter label="CPU" ratio={0.8} valueText="1.6 of 2 CPU, 80%" tone="warning" /><span>1.6 / 2 CPU · 80%<MeterState tone="warning" /></span>
      <Meter label="Memory" ratio={1.2} valueText="1.2 GiB of 1 GiB, 120%" tone="danger" /><span>1.2 GiB / 1 GiB · 120%<MeterState tone="danger" /></span>
      <Meter label="CPU" /><span>Measuring…</span>
      <span>Mini <Meter size="mini" label="Memory" ratio={0.3} valueText="30%" /> <Meter size="mini" label="CPU" ratio={0.8} valueText="80%" tone="warning" /> <Meter size="mini" label="PIDs" ratio={0.95} valueText="95%" tone="danger" /></span>
    </div></Example>
    <Example name="Sparkline"><div className="gallery-sparklines">
      <Sparkline label="Memory, last 12 reads" values={[3, 4, 4, 5, 3, 6, 7, 6, 5, 6, 8, 7]} max={10} />
      <Sparkline label="CPU, last 12 reads" values={[1, 3, 2, 5, 6, 7, 6, 8, 7, 8, 8, 9]} max={10} />
      <Sparkline label="Memory near its limit, last 12 reads" values={[7, 8, 8, 9, 9, 9.5, 9, 9.6, 9.8, 9.7, 9.9, 9.9]} max={10} />
      <Sparkline label="CPU, 3 reads: below its minimum of 6" values={[2, 3, 4]} max={10} minPoints={6} />
    </div></Example>
    <Example name="UsageMeter"><div className="gallery-usage">
      <div className="gallery-usage-rows">
        <UsageMeter size="row" label="Memory" ratio={0.3} figure="30%" amounts="312 MiB of 1 GiB · peak 400 MiB" valueText="312 MiB of 1 GiB, 30%" trend={[3, 4, 4, 5, 3, 6, 7, 6, 5, 6, 8, 7]} trendMax={10} trendMinPoints={6} />
        <UsageMeter size="row" label="CPU" ratio={0.8} figure="80%" amounts="1.6 of 2 CPU" valueText="1.6 of 2 CPU, 80%" tone="warning" trend={[1, 3, 2, 5, 6, 7, 6, 8, 7, 8, 8, 9]} trendMax={10} trendMinPoints={6} />
        <UsageMeter size="row" label="PIDs" ratio={0.95} figure="94%" amounts="243 of 256" valueText="243 of 256, 94%" tone="danger" />
        <UsageMeter size="row" label="Memory" figure="2.64 GiB" amounts="No limit · peak 16.9 GiB" trend={[2, 3, 3, 2]} trendMinPoints={6} />
        <UsageMeter size="row" label="CPU" figure="Measuring…" track trend={[]} trendMinPoints={6} />
        <UsageMeter size="row" label="PIDs" figure="" amounts="Unreadable" />
      </div>
      <div className="status-facts">
        <UsageMeter size="fact" label="Memory" ratio={0.3} figure="30%" amounts="312 MiB of 1 GiB" valueText="312 MiB of 1 GiB, 30%" />
        <UsageMeter size="fact" label="CPU" ratio={0.8} figure="80%" amounts="1.6 of 2 CPU" valueText="1.6 of 2 CPU, 80%" tone="warning" />
        <UsageMeter size="fact" label="PIDs" ratio={0.95} figure="94%" amounts="243 of 256" valueText="243 of 256, 94%" tone="danger" />
        <UsageMeter size="fact" label="Memory" figure="2.64 GiB" amounts="No limit · peak 16.9 GiB" />
        <UsageMeter size="fact" label="CPU" ratio={0.4} figure="40%" amounts="Stale" valueText="0.8 of 2 CPU, 40%" stale />
      </div>
      <div className="gallery-usage-strip">
        <UsageMeter size="strip" label="Memory" meterLabel="Memory, all realms" ratio={0.3} figure="4.8 GiB / 16 GiB · 30%" valueText="4.8 GiB of 16 GiB, 30%" trend={[3, 4, 4, 5]} trendMax={10} />
        <UsageMeter size="strip" label="CPU" meterLabel="CPU, all realms" ratio={0.8} figure="6.4 / 8 CPU · 80%" valueText="6.4 of 8 CPU, 80%" tone="warning" trend={[5, 6, 7, 8]} trendMax={10} />
        <UsageMeter size="strip" label="PIDs" meterLabel="PIDs, all realms" ratio={0.92} figure="92%" valueText="92%" tone="danger" trend={[8, 9, 9, 9]} trendMax={10} />
      </div>
    </div></Example>
    <Example name="ScopePath"><div className="gallery-narrow"><ScopePath parts={["kuke-system", "a-very-long-space-name", "a-very-long-stack-name"]} /></div></Example>
    <Example name="Disclosure"><Disclosure title="Network" summary="10.88.0.4, 2 ports" badge={<Badge tone="warning" icon="warning" role="status">Stale</Badge>} open={open} onToggle={setOpen}><FactList facts={[{ term: "Address", value: "10.88.0.4", mono: true }]} /></Disclosure></Example>
    <Example name="Icon"><span className="gallery-icons"><Icon name="kill" /><Icon name="delete" /><Icon name="purge" /><Icon name="warning" /><Icon name="danger" /></span></Example>
  </main>;
}

const root = document.getElementById("root");
if (!root) throw new Error("Missing gallery root");
createRoot(root).render(<StrictMode><Gallery /></StrictMode>);
