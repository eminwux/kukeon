import { useCallback, useSyncExternalStore } from "react";
import { configLabel } from "./cells.mjs";
import {
  defaultGridScreenSeconds, defaultRefreshSeconds, defaultTerminalLimit, defaultUnreadPollSeconds, defaultUnreadQuietSeconds,
  parseGridScreenSeconds, parseRefreshSeconds, parseShowGetStarted, parseSwitch, parseTerminalLimit, parseUnreadPollSeconds, parseUnreadQuietSeconds,
  type GridScreenSeconds, type RefreshSeconds, type TerminalLimit, type UnreadPollSeconds, type UnreadQuietSeconds,
} from "./settings-values.mjs";

// Per-browser UI preferences (#1652, #1686, #1745, #1770, #1817, #1919). Each setting is one row of
// this table: a localStorage key, a label, and a default. A missing or unreadable
// key reads as the default, and a failed write keeps the value for this page
// only. Nothing is stored in kukeond.

// The console is dark only (#1950). The Appearance setting is gone; a value an older console stored is
// ignored and removed, once, when this module loads.
try { localStorage.removeItem("kukeon-theme"); } catch { /* Preferences are optional. */ }

// How the Workbench sidebar, rail and grid list cells: as agents (Configs)
// and their instances, or as the flat or label-grouped list (#1686).
export type CellListStyle = "agent" | "default";
export const cellListStyles: readonly CellListStyle[] = ["agent", "default"];
export const cellListStyleLabels: Record<CellListStyle, string> = { agent: "Agent", default: "Default" };

type SettingTypes = {
  cellListStyle: CellListStyle;
  defaultGroupBy: string;
  showCellScope: boolean;
  showTerminalStatus: boolean;
  showUnreadBytes: boolean;
  showSidebarSearch: boolean;
  showSidebarGroupBy: boolean;
  showStoppedCells: boolean;
  groupAgentsByTeam: boolean;
  showGridSearch: boolean;
  showGridGroupBy: boolean;
  showGridUsage: boolean;
  autoAttach: boolean;
  attachScreens: boolean;
  skipBootScreen: boolean;
  systemNotices: boolean;
  terminalLimit: TerminalLimit;
  refreshSeconds: RefreshSeconds;
  unreadPollSeconds: UnreadPollSeconds;
  gridScreenSeconds: GridScreenSeconds;
  unreadQuietSeconds: UnreadQuietSeconds;
  showGetStarted: boolean;
};
export type SettingName = keyof SettingTypes;
export type Settings = { [K in SettingName]: SettingTypes[K] };
export type SwitchName = { [K in SettingName]: SettingTypes[K] extends boolean ? K : never }[SettingName];

type Definition<T> = {
  key: string;
  label: string;
  defaultValue: T;
  // Shown next to the control: when the setting has no effect.
  note?: string;
  parse: (raw: string) => T | undefined;
  format: (value: T) => string;
};

const defaultStyleOnly = "Applies to the Default cell list style.";
const agentStyleOnly = "Applies to the Agent cell list style.";

const switchSetting = (key: string, label: string, defaultValue: boolean, note?: string): Definition<boolean> => ({
  key, label, defaultValue, note,
  parse: parseSwitch,
  format: value => String(value),
});

export const settingDefinitions: { [K in SettingName]: Definition<SettingTypes[K]> } = {
  cellListStyle: {
    key: "kukeon-cell-list-style", label: "Cell list style", defaultValue: "agent",
    parse: raw => cellListStyles.includes(raw as CellListStyle) ? raw as CellListStyle : undefined,
    format: value => value,
  },
  // A label key, or the empty string for None.
  defaultGroupBy: {
    key: "kukeon-default-group-by", label: "Default Group by", defaultValue: configLabel, note: defaultStyleOnly,
    parse: raw => raw,
    format: value => value,
  },
  showCellScope: switchSetting("kukeon-sidebar-show-scope", "Show cell scope in sidebar", true),
  showTerminalStatus: switchSetting("kukeon-sidebar-show-terminal-status", "Show terminal status in sidebar", true),
  // The amount of a cell's unread terminal output beside its unread mark (#1696).
  showUnreadBytes: switchSetting("kukeon-show-unread-bytes", "Show unread bytes", false),
  showSidebarSearch: switchSetting("kukeon-sidebar-show-search", "Show search in sidebar", false),
  showSidebarGroupBy: switchSetting("kukeon-sidebar-show-group-by", "Show Group by in sidebar", false, defaultStyleOnly),
  // Stopped and Exited cells in the sidebar and the collapsed rail (#1817). On by default, which reverses the
  // active-only list of #1635; off lists active cells plus the open one, with the Stopped · N link.
  showStoppedCells: switchSetting("kukeon-sidebar-show-stopped", "Show stopped cells in sidebar", true),
  // The sidebar's agents under one heading per team (#1817).
  groupAgentsByTeam: switchSetting("kukeon-sidebar-group-by-team", "Group agents by team", true, agentStyleOnly),
  showGridSearch: switchSetting("kukeon-grid-show-search", "Show search in grid", true),
  showGridGroupBy: switchSetting("kukeon-grid-show-group-by", "Show Group by in grid", true, defaultStyleOnly),
  // The usage strip above the grid and the figures on each tile (#2023); off makes no GET /api/usage request.
  showGridUsage: switchSetting("kukeon-grid-show-usage", "Show resource usage", true),
  // The cell terminal attaches by itself whenever the cell is started and nothing is attached (#1745).
  autoAttach: switchSetting("kukeon-terminal-auto-attach", "Auto-attach terminals", true),
  // The starting screen (#1786): while a cell or its container is still starting, the terminal area
  // shows what it is waiting for instead of the cell's log.
  attachScreens: switchSetting("kukeon-terminal-screens", "Show starting screens", true),
  // Wait on the starting screen through the container's setup instead of watching kuketty's boot screen.
  skipBootScreen: switchSetting("kukeon-terminal-skip-boot-screen", "Skip the boot screen", false,
    "Waits on the starting screen until the container's setup is done. Needs Show starting screens."),
  // System notices (#1787): toasts for the terminals this browser has attached, in place of the overlays
  // kuketty draws for kuke attach.
  systemNotices: switchSetting("kukeon-system-notices", "Show system notices", true,
    "Toasts when another client attaches to or detaches from a terminal you have open, when its cell stops, is killed or restarts, and when it becomes OutOfSync."),
  // How many terminals this tab can hold (#1919). One number caps both the live connections and every
  // session the tab keeps; it is enforced only here, in the browser.
  terminalLimit: {
    key: "kukeon-terminal-limit", label: "Terminal limit", defaultValue: defaultTerminalLimit,
    note: "How many terminals this tab can hold. It counts the main view and the side panel, plus dropped sessions until they are detached.",
    parse: parseTerminalLimit,
    format: value => String(value),
  },
  // How often the inventory is read while the tab is visible.
  refreshSeconds: {
    key: "kukeon-refresh-seconds", label: "Refresh interval", defaultValue: defaultRefreshSeconds,
    note: "How often the inventory is read while this tab is visible.",
    parse: parseRefreshSeconds,
    format: value => String(value),
  },
  // The other Workbench timers (#1770): each is its own setting and does not follow Refresh interval.
  unreadPollSeconds: {
    key: "kukeon-unread-poll-seconds", label: "Unread check interval", defaultValue: defaultUnreadPollSeconds,
    note: "How often terminal output is checked for the unread marks in the sidebar, the collapsed rail and the grid tile badges.",
    parse: parseUnreadPollSeconds,
    format: value => String(value),
  },
  gridScreenSeconds: {
    key: "kukeon-grid-screen-seconds", label: "Thumbnail refresh interval", defaultValue: defaultGridScreenSeconds,
    note: "How often the Workbench grid tiles' terminal thumbnails and the resource usage are read.",
    parse: parseGridScreenSeconds,
    format: value => String(value),
  },
  // 0 is Off: a cell is marked on its first new unread byte.
  unreadQuietSeconds: {
    key: "kukeon-unread-quiet-seconds", label: "Mark unread after quiet for", defaultValue: defaultUnreadQuietSeconds,
    note: "How long a terminal must be quiet before its new output marks the cell. Off marks it on the first new byte.",
    parse: parseUnreadQuietSeconds,
    format: value => String(value),
  },
  // The Workbench's Get started card (#1694): On until dismissed. The key once held a card mode, which
  // parseShowGetStarted still reads.
  showGetStarted: {
    key: "kukeon-get-started", label: "Show Get started", defaultValue: true,
    parse: parseShowGetStarted,
    format: value => String(value),
  },
};

// The Settings page: its groups and their settings, in order.
export const profileGroups: readonly { title: string; settings: readonly SettingName[] }[] = [
  { title: "Terminal", settings: ["autoAttach", "attachScreens", "skipBootScreen", "systemNotices", "terminalLimit"] },
  { title: "Refresh", settings: ["refreshSeconds", "unreadPollSeconds", "gridScreenSeconds", "unreadQuietSeconds"] },
  { title: "Workbench", settings: ["showGetStarted"] },
  { title: "Cell list", settings: ["cellListStyle", "defaultGroupBy"] },
  { title: "Sidebar", settings: ["showCellScope", "showTerminalStatus", "showUnreadBytes", "showSidebarSearch", "showSidebarGroupBy", "showStoppedCells", "groupAgentsByTeam"] },
  { title: "Workbench grid", settings: ["showGridSearch", "showGridGroupBy", "showGridUsage"] },
];

function read<K extends SettingName>(name: K): SettingTypes[K] {
  const definition = settingDefinitions[name];
  try {
    const raw = localStorage.getItem(definition.key);
    return raw === null ? definition.defaultValue : definition.parse(raw) ?? definition.defaultValue;
  } catch { return definition.defaultValue; }
}

// Derived from the table, so a new row cannot be forgotten.
function readAll(): Settings {
  return Object.fromEntries((Object.keys(settingDefinitions) as SettingName[]).map(name => [name, read(name)])) as Settings;
}

let current: Settings = readAll();
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

export function setSetting<K extends SettingName>(name: K, value: SettingTypes[K]) {
  const definition = settingDefinitions[name];
  try { localStorage.setItem(definition.key, definition.format(value)); } catch { /* Preferences are optional. */ }
  current = { ...current, [name]: value };
  for (const listener of listeners) listener();
}

// useSettings returns every setting and a setter; all components share one store.
export function useSettings(): [Settings, <K extends SettingName>(name: K, value: SettingTypes[K]) => void] {
  const settings = useSyncExternalStore(subscribe, () => current);
  const set = useCallback(<K extends SettingName>(name: K, value: SettingTypes[K]) => setSetting(name, value), []);
  return [settings, set];
}
