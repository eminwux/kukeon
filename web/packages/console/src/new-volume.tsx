import { useState, type FormEvent } from "react";
import { Button, Notice } from "@kukeon/ui";
import { HeadingActions } from "./page-heading";
import { catalogCreateAPI } from "./catalog-url.mjs";
import { ScopeGroup, ScopePicker, sendJSON, toFailure } from "./connector-ui";
import { scopeLevels, scopeParts } from "./connectors.mjs";
import type { Scope } from "./connectors.mjs";
import type { InventoryResource } from "./inventory";
import { useFailureReport, useNotify } from "./notifications";
import { ErrorNotice, type Failure } from "./request";
import { navigate, routeHref } from "./router";
import { catalogPageLink } from "./routes";

// NewVolumePage is #/new-volume: where the Volume is stored — a Realm, Space or Stack from the inventory — its
// name and its reclaim policy. A login identity's Volume is created from the Identities page, not here.
export function NewVolumePage({ inventory, onChanged }: { inventory: InventoryResource; onChanged: () => void }) {
  const [scope, setScope] = useState<Scope>({ realm: "" });
  const [name, setName] = useState("");
  const [reclaimPolicy, setReclaimPolicy] = useState("Delete");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  // A create refused because the name is taken links to the stored Volume.
  const [taken, setTaken] = useState<string[]>();
  const { notify } = useNotify();
  // A create that ends after the person left this page does not navigate.
  const { shown, report } = useFailureReport();
  const clear = () => { setError(undefined); setTaken(undefined); };

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    const path = [...scopeParts(scope), name.trim()];
    const problems = [path.length < 2 && "Choose where the Volume is stored.", !name.trim() && "Enter a name."].filter(Boolean);
    clear();
    if (problems.length) { setError({ code: "invalid_request", message: problems.join(" ") }); return; }
    setPending(true);
    try {
      await sendJSON(catalogCreateAPI("volumes", path), { reclaimPolicy });
      notify({ key: `volume:${JSON.stringify(path)}`, tone: "success", title: path.join(" / "), message: "Volume created." });
      onChanged();
      if (shown.current) navigate(catalogPageLink("volumes", path));
    } catch (caught) {
      const failure = toFailure(caught);
      if (failure.code === "already_exists") setTaken(path);
      report(failure, { key: `volume:${JSON.stringify(path)}`, title: `Volume not created: ${path.join(" / ")}` }, setError);
    } finally { setPending(false); }
  }

  return <>
    <HeadingActions back={<a className="page-back" href={routeHref("/volumes")}>← Back to volumes</a>} />
    <section className="create-page" aria-label="New volume"><div>
      <form className="creation-form" aria-label="New volume" autoComplete="off" aria-busy={pending} onSubmit={submit}>
        <ScopeGroup title="Stored in" description="The Realm, Space or Stack the Volume belongs to. Cells in it can mount the Volume by name.">
          <ScopePicker label="Volume scope" inventory={inventory} levels={scopeLevels} value={scope} disabled={pending} onChange={next => { setScope(next); clear(); }} />
        </ScopeGroup>
        <label className="schema-field"><span>Name<b aria-label="required"> *</b></span><input className="input" value={name} disabled={pending} autoComplete="off" autoCapitalize="off" spellCheck={false} onChange={event => { setName(event.target.value); clear(); }} /></label>
        <label className="schema-field"><span>Reclaim policy</span><select className="select" value={reclaimPolicy} disabled={pending} onChange={event => { setReclaimPolicy(event.target.value); clear(); }}><option>Delete</option><option>Retain</option></select><small>Retain keeps the Volume and its data when its Realm, Space or Stack is purged; Delete removes them with it.</small></label>
        <div className="form-actions">
          <Button type="submit" variant="primary" busy={pending}>{pending ? "Creating…" : "Create volume"}</Button>
          <Button disabled={pending} onClick={() => { navigate(routeHref("/volumes")); }}>Cancel</Button>
        </div>
        {taken ? <Notice tone="danger" title="Volume already exists"><p>A Volume named <code>{taken.at(-1)}</code> is already stored in {taken.slice(0, -1).join(" / ")}. Nothing was written. <a className="text-link" href={catalogPageLink("volumes", taken)}>Open it</a> to edit it.</p></Notice>
          : error && <ErrorNotice error={error} kind="Volume" />}
      </form>
    </div></section>
  </>;
}
