import { StrictMode, useState, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import {
  Badge, Button, Checkbox, CollectionState, Count, DataTable, Dialog, Disclosure, FactList, Field, Icon, Input, Menu, Notice, PageHeader,
  Pagination, Radio, ScopePath, Section, Segmented, Select, Stepper, Switch, Tabs, Tag, Textarea, Tile, Toast, Toolbar, Well,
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
    <Example name="ScopePath"><div className="gallery-narrow"><ScopePath parts={["kuke-system", "a-very-long-space-name", "a-very-long-stack-name"]} /></div></Example>
    <Example name="Disclosure"><Disclosure title="Network" summary="10.88.0.4, 2 ports" open={open} onToggle={setOpen}><FactList facts={[{ term: "Address", value: "10.88.0.4", mono: true }]} /></Disclosure></Example>
    <Example name="Icon"><span className="gallery-icons"><Icon name="kill" /><Icon name="delete" /><Icon name="purge" /></span></Example>
  </main>;
}

const root = document.getElementById("root");
if (!root) throw new Error("Missing gallery root");
createRoot(root).render(<StrictMode><Gallery /></StrictMode>);
