import { Icon } from "@kukeon/ui";

// SidePanelToggle (#2005) is Show in side panel, pressed while the cell is in the side panel: on the cell
// toolbar, on the Majordomo page and on each Workbench grid tile. name, where one page lists several cells,
// names the cell in the accessible name. The tooltip says what a press does.
export function SidePanelToggle({ shown, name, className = "", onToggle }: { shown: boolean; name?: string; className?: string; onToggle: () => void }) {
  const tooltip = shown ? "Remove from side panel" : "Show in side panel";
  return <button type="button" className={`icon-button side-panel-toggle${className ? ` ${className}` : ""}`} aria-label={name ? `Show ${name} in side panel` : "Show in side panel"} aria-pressed={shown} data-tooltip={tooltip} onClick={onToggle}><Icon name="sidePanel" /></button>;
}
