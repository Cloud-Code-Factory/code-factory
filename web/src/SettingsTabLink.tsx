import type { MouseEvent, ReactNode } from "react";
import { type SettingsTab, selectSettingsTab, settingsTabId } from "./hash";

// SettingsTabLink is a link in Settings to another of its tabs, opened in place as the tab bar does,
// focus going to its button there: the link is hidden with its own tab.
export function SettingsTabLink({ tab, children }: { tab: SettingsTab; children: ReactNode }) {
  const click = (e: MouseEvent) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    selectSettingsTab(tab);
    document.getElementById(settingsTabId(tab))?.focus();
  };
  return (
    <a href={`#/settings/${tab}`} onClick={click}>
      {children}
    </a>
  );
}
