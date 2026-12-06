import { useState } from "react";
import { canConfirmDestructiveAction, disruptsDaemon } from "./lifecycle-policy.js";
import { Checkbox, ConfirmDialog, DocumentRowLink, Field, Input, Menu, Notice, RowAction, RowActions, type MenuItem } from "@kukeon/ui";
import { kinds, resourceLink, titles } from "./routes";
import type { LifecycleFeedback, PurgeOptions } from "./lifecycle";

export type ParentAction = "delete" | "purge";

const childNoun = (depth: number, count: number) => {
  const title = titles[depth].toLowerCase();
  return count === 1 ? title.slice(0, -1) : title;
};

// Confirmation for deleting or purging a realm, space or stack (#1495), generalized from
// CellActionConfirmation. cascade and force map to the CLI flags and start off. The confirm button names the
// action ("Delete realm") and is the dialog's one filled, red button (#1952).
function ParentActionConfirmation({
  action,
  scope,
  counts,
  onCancel,
  onConfirm,
}: {
  action: ParentAction;
  scope: string[];
  counts: number[];
  onCancel: () => void;
  onConfirm: (options: PurgeOptions) => void;
}) {
  const [acknowledged, setAcknowledged] = useState(false);
  const [typedScope, setTypedScope] = useState("");
  const [force, setForce] = useState(false);
  const [cascade, setCascade] = useState(false);
  const kind = kinds[scope.length - 1];
  const fullScope = scope.join(" / ");
  const verb = action === "delete" ? "Delete" : "Purge";
  const children = counts.map((count, index) => `${count} ${childNoun(scope.length + index, count)}`).join(", ");
  const hasChildren = counts.some(count => count > 0);

  const consequence = action === "delete"
    ? `Delete removes this ${kind}'s metadata and cgroup when kukeond validation permits. It does not perform Purge's broader cleanup.`
    : `Purge requests the CLI's comprehensive ${kind} cleanup, including daemon-managed resources such as CNI networks and orphaned containers. Cleanup can be partial, and Purge may not be reversible.`;
  const enabled = canConfirmDestructiveAction(action, acknowledged, typedScope, fullScope);

  return <ConfirmDialog
    title={`${verb} ${kind}`}
    className={action === "purge" ? "is-purge" : ""}
    description={<>{consequence} The {kind} stays listed until a fresh daemon read confirms its removal.</>}
    facts={[{ term: "Exact target", value: <code>{fullScope}</code> }, { term: "Contains (current inventory)", value: children }]}
    confirm={`${verb} ${kind}`}
    enabled={enabled}
    onCancel={onCancel}
    onConfirm={() => onConfirm({ force, cascade })}
  >
    {disruptsDaemon(scope) && <Notice tone="warning"><p>This {kind} is inside the <code>kuke-system</code> realm, where kukeond runs. This action can stop kukeond and disconnect this UI. Recover with <code>kuke init</code>.</p></Notice>}
    {hasChildren && <p>Without <code>--cascade</code> or <code>--force</code>, kukeond refuses to {action} a {kind} that has children.</p>}
    <Checkbox checked={cascade} onChange={event => setCascade(event.target.checked)} label={<>Pass <code>--cascade</code> ({action} child resources first)</>} />
    <Checkbox checked={force} onChange={event => setForce(event.target.checked)} label={<>Pass <code>--force</code> (skip validation)</>} />
    {action === "delete" && <Checkbox checked={acknowledged} onChange={event => setAcknowledged(event.target.checked)} label={`I understand Delete removes this ${kind} but does not perform Purge cleanup.`} />}
    {action === "purge" && <Field label="Type the full target above to enable Purge"><Input autoComplete="off" spellCheck={false} value={typedScope} onChange={event => setTypedScope(event.target.value)} /></Field>}
  </ConfirmDialog>;
}

type ParentActionsProps = {
  scope: string[];
  counts: number[];
  allowed: boolean;
  operation?: LifecycleFeedback;
  onAction: (scope: string[], action: ParentAction, options: PurgeOptions) => void;
};

// The Delete and Purge of one scope, which both always confirm first, as a row and a page offer them.
function useParentActions({ scope, counts, allowed, operation, onAction }: ParentActionsProps) {
  const [confirming, setConfirming] = useState<ParentAction | null>(null);
  const pending = operation?.phase === "pending";
  const actions = (allowed ? ["delete", "purge"] as const : []).map(action => ({
    action,
    verb: action === "delete" ? "Delete" : "Purge",
    busy: pending && operation?.action === action,
    start: () => { if (!pending) setConfirming(action); },
  }));
  const dialog = confirming && <ParentActionConfirmation
    action={confirming}
    scope={scope}
    counts={counts}
    onCancel={() => setConfirming(null)}
    onConfirm={options => { setConfirming(null); onAction(scope, confirming, options); }}
  />;
  return { pending, actions, dialog };
}

// The icons of one Realms, Spaces or Stacks row, in the guideline's order: open, edit, delete, purge.
export function ParentRowActions(props: ParentActionsProps) {
  const { pending, actions, dialog } = useParentActions(props);
  const target = props.scope.join(" / ");
  const kind = kinds[props.scope.length - 1];
  return <>
    <RowActions busy={pending}>
      <DocumentRowLink href={resourceLink(props.scope, true)} label={target} />
      <RowAction icon="edit" href={resourceLink(props.scope, false, true)} label={`Edit document of ${kind} ${target}`} title="Edit document" />
      {actions.map(({ action, verb, busy, start }) => <RowAction key={action} icon={action} label={`${verb} ${kind} ${target}`} title={`${verb}…`} danger disabled={pending} busy={busy} onClick={start} />)}
    </RowActions>
    {dialog}
  </>;
}

// The Delete and Purge of a Realm's, Space's or Stack's page, in its header's More actions menu (#1952). The
// kuke-system realm keeps them, disabled, with the reason as their tooltip; its page says why in a notice.
export function ParentPageActions(props: ParentActionsProps) {
  const { pending, actions, dialog } = useParentActions(props);
  const items: MenuItem[] = props.allowed
    ? actions.map(({ action, verb, busy, start }) => ({ label: busy ? action === "delete" ? "Deleting…" : "Purging…" : `${verb}…`, danger: true, disabled: pending, onSelect: start }))
    : (["Delete…", "Purge…"]).map(label => ({ label, danger: true, disabled: true, title: "kukeond runs in this realm", onSelect: () => undefined }));
  return <>
    <Menu label="More actions" icon="more" items={items} />
    {dialog}
  </>;
}
