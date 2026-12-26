import { type ComponentType, type KeyboardEvent, useId } from "react";
import { Activity } from "./Activity";
import type { Api, Plug } from "./api";
import { Console } from "./Console";
import { Device } from "./Device";
import { Energy } from "./Energy";
import { LockIcon } from "./icons";
import { Overview } from "./Overview";
import { PlugState, PowerSwitch } from "./PowerSwitch";

const tabs = { overview: "Overview", energy: "Energy", activity: "Activity", device: "Device", console: "Console" } as const;
export type Tab = keyof typeof tabs;
export const isTab = (value: string | undefined): value is Tab => value !== undefined && Object.hasOwn(tabs, value);

const views: Record<Tab, ComponentType<{ api: Api; plug: Plug }>> = {
  overview: Overview,
  energy: Energy,
  activity: Activity,
  device: Device,
  console: Console,
};

interface Props {
  api: Api;
  plug: Plug;
  tab: Tab;
  onTab: (tab: Tab) => void;
  onProblem: (problem: string) => void;
}

export function PlugView({ api, plug, tab, onTab, onProblem }: Props) {
  const id = useId();
  const names = Object.keys(tabs) as Tab[];
  const View = views[tab];

  const move = (event: KeyboardEvent<HTMLDivElement>) => {
    const step = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
    if (!step) return;
    event.preventDefault();
    const next = names[(names.indexOf(tab) + step + names.length) % names.length];
    if (!next) return;
    onTab(next);
    event.currentTarget.querySelector<HTMLElement>(`[data-tab="${next}"]`)?.focus();
  };

  return (
    <main className="view">
      <header className="view-top">
        <div>
          <h1>{plug.name}</h1>
          <p className="states">
            <PlugState plug={plug} outlined />
            {plug.locked && (
              <span className="state outlined">
                <LockIcon /> Locked
              </span>
            )}
          </p>
        </div>
        <PowerSwitch api={api} plug={plug} onProblem={onProblem} />
      </header>
      <div className="tabs" role="tablist" aria-label={plug.name} onKeyDown={move}>
        {names.map((name) => (
          <button
            type="button"
            key={name}
            role="tab"
            id={`${id}-${name}`}
            data-tab={name}
            aria-selected={name === tab}
            aria-controls={`${id}-panel`}
            tabIndex={name === tab ? 0 : -1}
            onClick={() => onTab(name)}
          >
            {tabs[name]}
          </button>
        ))}
      </div>
      <div className="tab-body" role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-${tab}`}>
        <View key={plug.topic} api={api} plug={plug} />
      </div>
    </main>
  );
}
