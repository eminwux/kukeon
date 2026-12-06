import { useState } from "react";
import { HeadingActions } from "./page-heading";
import { newBlueprintDocument, hasTarget, retarget } from "./blueprint-document.mjs";
import { ScopeGroup, ScopePicker, sendJSON } from "./connector-ui";
import { scopeLevels, scopeParts } from "./connectors.mjs";
import type { Scope } from "./connectors.mjs";
import { catalogCreateAPI } from "./catalog-url.mjs";
import { DocumentEditor } from "./document-editor";
import type { InventoryResource } from "./inventory";
import { useNotify } from "./notifications";
import { navigate, routeHref } from "./router";
import { catalogPageLink } from "./routes";

type Created = { name: string; scope: string[]; warnings?: string[] };

// NewBlueprintPage is #/new-blueprint: a name and where the Blueprint is stored, which fill in the document's
// metadata, then the document. Once the metadata is edited by hand, the document decides both.
export function NewBlueprintPage({ inventory, onChanged }: { inventory: InventoryResource; onChanged: () => void }) {
  const [scope, setScope] = useState<Scope>({ realm: "" });
  const [name, setName] = useState("");
  const [text, setText] = useState(() => newBlueprintDocument("", []));
  const { notify } = useNotify();
  const current = { name: name.trim(), scope: scopeParts(scope) };
  const filled = hasTarget(text, current);

  function change(next: { name?: string; scope?: Scope }) {
    const target = { name: (next.name ?? name).trim(), scope: scopeParts(next.scope ?? scope) };
    setText(old => retarget(old, current, target));
    if (next.name !== undefined) setName(next.name);
    if (next.scope) setScope(next.scope);
  }

  async function create(document: string) {
    const created = await sendJSON<Created>(catalogCreateAPI("blueprints"), { document });
    const path = [...created.scope.filter(Boolean), created.name];
    notify({ key: `document:${JSON.stringify(["blueprints", path])}`, tone: created.warnings?.length ? "warning" : "success", title: path.join(" / "), message: ["Blueprint created.", ...created.warnings ?? []].join(" ") });
    onChanged();
    return catalogPageLink("blueprints", path);
  }

  return <>
    <HeadingActions back={<a className="page-back" href={routeHref("/blueprints")}>← Back to blueprints</a>} />
    <section className="create-page" aria-label="New blueprint"><div className="creation-form">
      <label className="schema-field"><span>Name<b aria-label="required"> *</b></span><input className="input" value={name} autoComplete="off" spellCheck={false} onChange={event => change({ name: event.target.value })} /></label>
      <ScopeGroup title="Stored in" description="The Realm, Space or Stack the Blueprint belongs to.">
        <ScopePicker label="Blueprint scope" inventory={inventory} levels={scopeLevels} value={scope} onChange={next => change({ scope: next })} />
      </ScopeGroup>
      {!filled && <p className="description" role="status">The document's metadata was edited. It decides the name and where the Blueprint is stored, not the fields above.</p>}
      <DocumentEditor label="Blueprint document (YAML)" kind="Blueprint" text={text} toast={{ key: "document:new-blueprint", title: "Blueprint not created" }} applyLabel="Create blueprint" disabled={filled && (!current.name || !current.scope.length)} onText={setText} onApply={create} onCancel={() => { navigate(routeHref("/blueprints")); }} />
    </div></section>
  </>;
}
