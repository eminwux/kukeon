import type { ReactNode } from "react";
import { Radio, Section, Select, Switch } from "@kukeon/ui";
import type { InventoryResource } from "./inventory";
import { clearGroupings } from "./cell-filter";
import { configLabel, groupingKeys } from "./cells.mjs";
import { cellListStyleLabels, cellListStyles, profileGroups, settingDefinitions, useSettings, type SettingName, type Settings, type SwitchName } from "./settings";
import {
  gridScreenIntervals, parseGridScreenSeconds, parseRefreshSeconds, parseTerminalLimit, parseUnreadPollSeconds, parseUnreadQuietSeconds,
  refreshIntervals, terminalLimits, unreadPollIntervals, unreadQuietOptions,
} from "./settings-values.mjs";

// SettingsPage is the full-page Settings screen (#1686), in place of the dialog of #1652. Its one section,
// Profile, holds every setting in its groups (#1745). Every change applies at once and is stored in this
// browser only. Each row leads with its label and note, and its control sits at the row's end (#1953).
export function SettingsPage({ inventory }: { inventory: InventoryResource }) {
  const [settings, set] = useSettings();
  // Default Group by offers every label key Group by can offer across the whole inventory, stopped cells
  // included, and always kukeon.io/config and the current value.
  const current = settings.defaultGroupBy;
  const keys = [...new Set([...groupingKeys(inventory.data?.rows[3] ?? [], current), configLabel, ...(current ? [current] : [])])].sort();
  const switchRow = (name: SwitchName) => {
    const { label, note } = settingDefinitions[name];
    return <div className="settings-row" key={name}><Switch label={label} hint={note} checked={settings[name]} onChange={on => set(name, on)} /></div>;
  };
  // A select row: its label and note, then the select at the row's end.
  const selectRow = (name: SettingName, control: (id: string, describedBy?: string) => ReactNode) => {
    const { label, note } = settingDefinitions[name];
    return <div className="settings-row settings-select" key={name}>
      <span className="settings-label"><label htmlFor={`setting-${name}`}>{label}</label>{note && <span className="field-hint" id={`setting-${name}-note`}>{note}</span>}</span>
      {control(`setting-${name}`, note ? `setting-${name}-note` : undefined)}
    </div>;
  };
  // A select of offered numbers, shown as seconds unless optionLabel says otherwise. parse returns
  // undefined for anything not offered; 0 (Off) is a value, so the check is against undefined, not truthiness.
  type NumberName = "refreshSeconds" | "unreadPollSeconds" | "gridScreenSeconds" | "unreadQuietSeconds" | "terminalLimit";
  const seconds = (value: number) => value === 0 ? "Off" : `${value} s`;
  const numberRow = <K extends NumberName>(name: K, offered: readonly Settings[K][], parse: (raw: string) => Settings[K] | undefined, optionLabel: (value: number) => string = seconds) =>
    selectRow(name, (id, describedBy) => <Select id={id} value={settings[name]} aria-describedby={describedBy} onChange={event => { const value = parse(event.target.value); if (value !== undefined) set(name, value); }}>
      {offered.map(value => <option key={value} value={value}>{optionLabel(value)}</option>)}
    </Select>);
  const control = (name: SettingName) => {
    switch (name) {
      case "cellListStyle": return <fieldset className="settings-row settings-choice" key={name}>
        <legend>{settingDefinitions.cellListStyle.label}</legend>
        <span className="settings-choices">{cellListStyles.map(style => <Radio key={style} name="cell-list-style" value={style} checked={settings.cellListStyle === style} onChange={() => set("cellListStyle", style)} label={cellListStyleLabels[style]} />)}</span>
      </fieldset>;
      // A new default replaces each list's own choice, so it shows in both lists at once.
      case "defaultGroupBy": return selectRow(name, (id, describedBy) => <Select id={id} value={current} aria-describedby={describedBy} onChange={event => { set("defaultGroupBy", event.target.value); clearGroupings(); }}>
        <option value="">None</option>
        {keys.map(key => <option key={key} value={key}>{key}</option>)}
      </Select>);
      case "refreshSeconds": return numberRow(name, refreshIntervals, parseRefreshSeconds);
      case "unreadPollSeconds": return numberRow(name, unreadPollIntervals, parseUnreadPollSeconds);
      case "gridScreenSeconds": return numberRow(name, gridScreenIntervals, parseGridScreenSeconds);
      case "unreadQuietSeconds": return numberRow(name, unreadQuietOptions, parseUnreadQuietSeconds);
      case "terminalLimit": return numberRow(name, terminalLimits, parseTerminalLimit, String);
      default: return switchRow(name);
    }
  };
  return <div className="settings-page">
    <p className="description settings-storage">Stored in this browser only.</p>
    <Section title="Profile" className="settings-section">
      {profileGroups.map(group => <section className="settings-group" key={group.title} aria-label={group.title}>
        <h3>{group.title}</h3>
        {group.settings.map(control)}
      </section>)}
    </Section>
  </div>;
}
