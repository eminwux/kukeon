import { FactList } from "@kukeon/ui";
import { DateTime } from "./date-time";
import type { Inventory } from "./inventory";
import { resourceLink } from "./routes";
import { targetScope } from "./connectors.mjs";
import { concurrencyText, deadlineText, scheduleText, validTime, type Schedule, type ScheduleStatus } from "./schedule-format.mjs";

// when renders a timestamp, or "—" for an unset or zero one.
export function when(value?: string) {
  return validTime(value) ? <DateTime value={value} /> : "—";
}

// CellName names a cell a schedule fired: a link while the inventory still has it, else plain text
// marked deleted — scheduled cells delete themselves when they end.
function CellName({ name, cellLink }: { name: string; cellLink: (name: string) => string | undefined }) {
  const href = cellLink(name);
  return href ? <a className="resource-name mono-id" href={href}>{name}</a> : <span className="mono-id">{name} <span className="description">(deleted)</span></span>;
}

// cellLinker links the cells a Config's schedule fired: they land in the Config's target scope, and
// only a cell the inventory still has gets a link.
export function cellLinker(inventory: Inventory | undefined, config: { metadata: { realm?: string; space?: string; stack?: string } }): (name: string) => string | undefined {
  const target = targetScope(config.metadata);
  return name => {
    const scope = [target.realm, target.space, target.stack, name];
    return inventory?.rows[3].some(row => JSON.stringify(row.scope) === JSON.stringify(scope)) ? resourceLink(scope) : undefined;
  };
}

// ScheduleDetails is the definition list of one schedule (#1630): its definition from spec.schedule and
// what kukeond's scheduler reports in status.schedule. Shared by a Config's page and the Health page.
// Nothing here edits a schedule. A caller that already badges the state passes state={false}.
export function ScheduleDetails({ schedule, status, cellLink, state = true }: { schedule: Schedule; status?: ScheduleStatus; cellLink: (name: string) => string | undefined; state?: boolean }) {
  const deadline = deadlineText(schedule);
  const active = status?.activeCells ?? [];
  return <FactList className="schedule-details" facts={[
    ...state ? [{ term: "State", value: <span className={`state-badge tone-${schedule.suspend ? "stopped" : "ok"}`}><span className="state-dot" aria-hidden="true" />{schedule.suspend ? "Suspended" : "Scheduled"}</span> }] : [],
    { term: "Cron", value: scheduleText(schedule), mono: true },
    { term: "Concurrency policy", value: concurrencyText(schedule) },
    ...deadline ? [{ term: "Starting deadline", value: deadline }] : [],
    { term: "Next fire", value: schedule.suspend ? "— (suspended)" : when(status?.nextScheduleTime) },
    { term: "Last fire", value: when(status?.lastScheduleTime) },
    { term: "Last cell", value: status?.lastCell ? <CellName name={status.lastCell} cellLink={cellLink} /> : "—" },
    { term: "Active cells", value: active.length ? active.map((name, i) => <span key={name}>{i > 0 && ", "}<CellName name={name} cellLink={cellLink} /></span>) : "None" },
    { term: "Skipped fires", value: status ? status.skippedFires ?? 0 : "—" },
    { term: "Last error", value: status?.lastError ? <span className="health-last-error">{status.lastError}</span> : "None" },
  ]} />;
}
