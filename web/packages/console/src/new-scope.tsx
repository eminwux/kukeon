import { useState, type FormEvent } from "react";
import { Button, Disclosure, Notice } from "@kukeon/ui";
import { HeadingActions } from "./page-heading";
import { ScopeGroup, ScopePicker, sendJSON, toFailure } from "./connector-ui";
import { scopeLevels, scopeParts } from "./connectors.mjs";
import type { Scope } from "./connectors.mjs";
import type { InventoryResource } from "./inventory";
import { useFailureReport, useNotify } from "./notifications";
import { ErrorNotice, type Failure } from "./request";
import { navigate } from "./router";
import { apiPath, kinds, listLink, resourceLink, titles } from "./routes";

const title = (kind: string) => kind[0].toUpperCase() + kind.slice(1);
const parentHelp = ["", "The Realm the Space belongs to.", "The Realm and the Space the Stack belongs to."];

// NewScopePage is #/new-realm, #/new-space and #/new-stack (#1857), by depth: the parent, which a filtered list
// prefills, and a name; a Realm has no parent and can name its containerd namespace.
export function NewScopePage({ depth, parent, inventory, onChanged }: { depth: number; parent: string[]; inventory: InventoryResource; onChanged: () => void }) {
  const kind = kinds[depth];
  const [scope, setScope] = useState<Scope>({ realm: parent[0] ?? "", ...(parent[1] ? { space: parent[1] } : {}) });
  const [name, setName] = useState("");
  const [namespace, setNamespace] = useState("");
  const [advanced, setAdvanced] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  // A create refused because the name is taken links to the stored scope.
  const [taken, setTaken] = useState<string[]>();
  const { notify } = useNotify();
  // A create that ends after the person left this page does not navigate.
  const { shown, report } = useFailureReport();
  const clear = () => { setError(undefined); setTaken(undefined); };

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    const above = depth ? scopeParts(scope) : [];
    const path = [...above, name.trim()];
    const problems = [above.length < depth && `Choose the ${kinds.slice(0, depth).map(title).join(" and the ")} the ${title(kind)} belongs to.`, !name.trim() && "Enter a name."].filter(Boolean);
    clear();
    if (problems.length) { setError({ code: "invalid_request", message: problems.join(" ") }); return; }
    setPending(true);
    try {
      await sendJSON(`${above.length ? apiPath(above) : ""}/${kind}s`, { name: name.trim(), ...(depth === 0 && namespace.trim() ? { namespace: namespace.trim() } : {}) });
      notify({ key: `scope:${JSON.stringify(path)}`, tone: "success", title: path.join(" / "), message: `${title(kind)} created.` });
      onChanged();
      if (shown.current) navigate(resourceLink(path));
    } catch (caught) {
      const failure = toFailure(caught);
      if (failure.code === "already_exists") setTaken(path);
      report(failure, { key: `scope:${JSON.stringify(path)}`, title: `${title(kind)} not created: ${path.join(" / ")}` }, setError);
    } finally { setPending(false); }
  }

  const list = listLink(depth, parent);
  return <>
    <HeadingActions back={<a className="page-back" href={list}>← Back to {titles[depth].toLowerCase()}</a>} />
    <section className="create-page" aria-label={`New ${kind}`}><div>
      <form className="creation-form" aria-label={`New ${kind}`} autoComplete="off" aria-busy={pending} onSubmit={submit}>
        {depth > 0 && <ScopeGroup title="Created in" description={parentHelp[depth]}>
          <ScopePicker label="Parent" inventory={inventory} levels={[scopeLevels[depth - 1]]} value={scope} disabled={pending} onChange={next => { setScope(next); clear(); }} />
        </ScopeGroup>}
        <label className="schema-field"><span>Name<b aria-label="required"> *</b></span><input className="input" value={name} disabled={pending} autoComplete="off" autoCapitalize="off" spellCheck={false} onChange={event => { setName(event.target.value); clear(); }} /><small>Lower-case letters and digits, with - only between them. The name cannot be changed later.</small></label>
        {depth === 0 && <Disclosure title="Advanced" level={3} open={advanced} onToggle={setAdvanced}><div className="disclosure-content creation-form">
          <label className="schema-field"><span>Containerd namespace</span><input className="input" value={namespace} disabled={pending} autoComplete="off" autoCapitalize="off" spellCheck={false} onChange={event => { setNamespace(event.target.value); clear(); }} /><small>Leave empty for the realm name plus this instance's suffix, such as <code>.kukeon.io</code>. Another realm's namespace is refused. Deleting or purging the realm removes every container and image in its namespace.</small></label>
        </div></Disclosure>}
        <div className="form-actions">
          <Button type="submit" variant="primary" busy={pending}>{pending ? "Creating…" : `Create ${kind}`}</Button>
          <Button disabled={pending} onClick={() => { navigate(list); }}>Cancel</Button>
        </div>
        {taken ? <Notice tone="danger" title={`${title(kind)} already exists`}><p>A {title(kind)} named <code>{taken.at(-1)}</code> already exists{taken.length > 1 && ` in ${taken.slice(0, -1).join(" / ")}`}. Nothing was written. <a className="text-link" href={resourceLink(taken)}>Open it</a>.</p></Notice>
          : error && <ErrorNotice error={error} kind={title(kinds[Math.max(depth - 1, 0)])} />}
      </form>
    </div></section>
  </>;
}
