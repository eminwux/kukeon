import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { checkSessionAfterSocketFailure } from "./auth";
import { apiSocket } from "@kukeon/api-client";
import { createPortal } from "react-dom";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { ErrorNotice, useResource } from "./request";
import { apiPath } from "./routes";
import type { InventoryResource } from "./inventory";
import { Button, Icon } from "@kukeon/ui";
import { ContainerLog } from "./container-log";
import { ExecButton, ExecPanel } from "./exec";
import { ReplayButton, ReplayPanel } from "./replay";
import { SidePanelToggle } from "./side-panel-toggle";
import { availableLifecycleActions } from "./lifecycle-policy.js";
import type { LifecycleAction, LifecycleFeedback } from "./lifecycle";
import { terminalFont, terminalPalette } from "./terminal-palette.js";
import { useSettings } from "./settings";
import { StartingScreen, settingUp } from "./starting-screen";
import { registerAttach } from "./attach-registry";

type Container = { id: string; attachable?: boolean; root?: boolean };
export type TerminalState = "connecting" | "attached" | "disconnected" | "interrupted";
// The view a session is shown in (#1777): the main cell screen or the side panel. One cell can be
// attached in both at once, each over its own WebSocket; both count against the terminal limit.
export type TerminalView = "main" | "panel";
// An action of the cell toolbar's session group, as its "more" menu lists it (#1951).
export type SessionAction = { id: string; label: string; disabled?: boolean; onSelect: () => void };
// reattach marks an interrupted session that auto-attach may open again by itself: one whose cell
// restarted into a new process (#1745). Every other interruption waits for Reconnect or a start.
export type Session = { id: string; scope: string[]; container: string; view: TerminalView; state: TerminalState; message: string; generation: number; reattach?: boolean };
// A paste waiting for its session: delivered once, when the session is attached and on screen.
type PendingPaste = { text: string; nonce: number };
// A queued paste waits until the output received so far has been parsed and has been quiet this
// long, so xterm has seen the program's bracketed-paste request (\x1b[?2004h) before it pastes.
const pasteSettleMs = 150;
// A program that prints nothing still gets its paste, this long after it became deliverable.
const pasteMaxWaitMs = 2000;
// Auto-attach retries a dropped connection after each of these delays, then leaves Reconnect (#1745). A
// session that stayed attached this long earns the retries again.
const reattachDelays = [1000, 2000, 5000];
const reattachResetMs = 10_000;
export const cellId = (scope: string[]) => JSON.stringify(scope);
export const sessionId = (scope: string[], container: string, view: TerminalView = "main") => JSON.stringify([...scope, container, view]);
// The Terminal limit setting (#1919) caps both counts: the live connections (attached or connecting,
// in either view) and every session the tab keeps, dropped ones included until they are detached.
// Lowering it closes nothing; attaches and Reconnects wait until the count is below it.
const isLive = (session: Session) => session.state === "attached" || session.state === "connecting";
const liveConnections = (sessions: readonly Session[]) => sessions.filter(isLive).length;
export const unavailableStates = new Set(["Stopped", "Stopping", "Exited", "Deleted", "Failed", "Error", "Pending", "Unknown"]);
// The terminal's palette and font are tokens (tokens.css, #1950), read when a terminal starts.
export function terminalThemeFor() {
  return terminalPalette(getComputedStyle(document.documentElement));
}
export function terminalFontFamily() {
  return terminalFont(getComputedStyle(document.documentElement));
}

// This hook lives in App, above both the cell terminal and Resources routes.
export function useTerminalSessions(inventory: InventoryResource) {
  const [sessions, setSessions] = useState<Session[]>([]);
  const [selection, setSelection] = useState<Record<string, string>>({});
  // Read when an attach runs, so a changed Terminal limit applies at once without changing attach.
  const [{ terminalLimit }] = useSettings();
  const limit = useRef(terminalLimit);
  limit.current = terminalLimit;
  const retainedCells = useRef(new Set<string>());
  const [pastes, setPastes] = useState<Record<string, PendingPaste>>({});
  const pasteNonce = useRef(0);
  // Queue text for a session's terminal. It is pasted, never typed: no Enter is sent, so the
  // program in the container receives it without submitting it.
  const paste = useCallback((id: string, text: string) => {
    pasteNonce.current += 1;
    const nonce = pasteNonce.current;
    setPastes(old => ({ ...old, [id]: { text, nonce } }));
  }, []);
  const pasteDelivered = useCallback((id: string, nonce: number) => {
    setPastes(old => {
      if (old[id]?.nonce !== nonce) return old;
      const next = { ...old };
      delete next[id];
      return next;
    });
  }, []);
  // The latest selection, written in step with the state: an effect scheduled by an earlier render
  // reads it to see a choice made since that render (#1675).
  const picked = useRef<Record<string, string>>({});
  const forget = (keep: (key: string) => boolean) => {
    const next = Object.fromEntries(Object.entries(picked.current).filter(([key]) => keep(key)));
    if (Object.keys(next).length !== Object.keys(picked.current).length) picked.current = next;
  };
  const select = useCallback((scope: string[], container: string) => {
    picked.current = { ...picked.current, [cellId(scope)]: container };
    setSelection(old => ({ ...old, [cellId(scope)]: container }));
  }, []);
  // Only the main view's attach chooses the cell's container: the panel follows that choice and never
  // changes it, so attaching in the panel cannot cancel the main view's effect-driven attach.
  const attach = useCallback((scope: string[], container: string, view: TerminalView = "main") => {
    const id = sessionId(scope, container, view);
    setSessions(old => {
      const existing = old.find(item => item.id === id);
      if (existing && isLive(existing)) return old;
      if (liveConnections(old) >= limit.current) return old;
      if (!existing && old.length >= limit.current) return old;
      if (existing) return old.map(item => item.id === id ? { ...item, generation: item.generation + 1, state: "connecting", message: "Connecting…" } : item);
      return [...old, { id, scope: [...scope], container, view, state: "connecting", message: "Connecting…", generation: 0 }];
    });
    if (view === "main") select(scope, container);
  }, [select]);
  // The effect-driven attach. `seen` is the selection of the render that scheduled the effect; a
  // different one now means a container was chosen since, so the effect neither opens a session for
  // its stale container nor undoes the choice. User actions call attach.
  const autoAttach = useCallback((scope: string[], container: string, seen: string | undefined) => {
    if (picked.current[cellId(scope)] !== seen) return;
    attach(scope, container);
  }, [attach]);
  const detach = useCallback((id: string) => setSessions(old => old.filter(item => item.id !== id)), []);
  // Close every session of a cell in one view (a cell taken out of the side panel); the other view's stay.
  const detachView = useCallback((scope: string[], view: TerminalView) => {
    const key = cellId(scope);
    setSessions(old => old.some(item => item.view === view && cellId(item.scope) === key) ? old.filter(item => item.view !== view || cellId(item.scope) !== key) : old);
  }, []);
  const removeCell = useCallback((scope: string[]) => {
    const key = cellId(scope);
    retainedCells.current.delete(key);
    setSessions(old => old.filter(item => cellId(item.scope) !== key));
    forget(id => id !== key);
    setSelection(old => {
      if (!(key in old)) return old;
      const next = { ...old };
      delete next[key];
      return next;
    });
  }, []);
  const interruptCell = useCallback((scope: string[], message: string, reattach = false) => {
    const key = cellId(scope);
    setSessions(old => old.map(item => cellId(item.scope) === key
      ? { ...item, generation: item.generation + 1, state: "interrupted", message, reattach }
      : item));
  }, []);
  // After a successful start the previous sessions are gone for good; dropping them lets the auto-attach
  // effect open a fresh terminal once the cell is Ready. Detached containers stay detached.
  const dropInterrupted = useCallback((scope: string[]) => {
    const key = cellId(scope);
    setSessions(old => old.filter(item => cellId(item.scope) !== key || item.state !== "interrupted"));
  }, []);
  const holdCell = useCallback((scope: string[]) => { retainedCells.current.add(cellId(scope)); }, []);
  const releaseCell = useCallback((scope: string[]) => { retainedCells.current.delete(cellId(scope)); }, []);
  const update = useCallback((id: string, generation: number, state: TerminalState, message: string) => {
    setSessions(old => old.map(item => item.id === id && item.generation === generation ? { ...item, state, message } : item));
  }, []);

  // A partial/failed refresh must not discard an attachment whose cell was omitted.
  useEffect(() => {
    if (!inventory.data || inventory.loading || inventory.error || inventory.data.failures.length) return;
    const states = new Map(inventory.data.rows[3].map(row => [cellId(row.scope), row.doc.status?.state ?? ""]));
    setSessions(old => old.filter(item => {
      const key = cellId(item.scope);
      const state = states.get(key);
      if (state === undefined) return false;
      if (retainedCells.current.has(key)) return true;
      return !unavailableStates.has(state) || item.state === "interrupted";
    }));
    forget(key => states.has(key));
    setSelection(old => {
      let changed = false;
      const next = { ...old };
      for (const key of Object.keys(next)) {
        if (!states.has(key)) {
          delete next[key];
          changed = true;
        }
      }
      return changed ? next : old;
    });
  }, [inventory.data, inventory.loading, inventory.error]);

  const cellStates = useMemo(() => {
    const result: Record<string, TerminalState> = {};
    for (const session of sessions) {
      const key = cellId(session.scope);
      if (session.state === "attached" || (session.state === "connecting" && result[key] !== "attached") || !result[key]) result[key] = session.state;
    }
    return result;
  }, [sessions]);
  return { sessions, selection, select, attach, autoAttach, detach, detachView, removeCell, interruptCell, dropInterrupted, holdCell, releaseCell, update, cellStates, pastes, paste, pasteDelivered };
}

export type TerminalManager = ReturnType<typeof useTerminalSessions>;
type Manager = TerminalManager;

// useReattach opens a session again by itself while auto-attach is on (#1745): an interrupted session
// marked reattach at once, and a dropped connection after each of reattachDelays, then no more until
// the session stays attached for reattachResetMs or the cell restarts. `enabled` carries the caller's guards; reset forgets a
// session's retries when the user reconnects.
export function useReattach(current: Session | undefined, enabled: boolean, attach: (session: Session) => void) {
  const tries = useRef<Record<string, { count: number; attachedAt?: number }>>({});
  const attachNow = useRef(attach);
  attachNow.current = attach;
  useEffect(() => {
    if (!current) return;
    const entry = tries.current[current.id] ??= { count: 0 };
    if (current.state === "attached") { entry.attachedAt ??= Date.now(); return; }
    if (current.state === "connecting") return;
    if (entry.attachedAt !== undefined) {
      if (Date.now() - entry.attachedAt >= reattachResetMs) entry.count = 0;
      entry.attachedAt = undefined;
    }
    // A restart's interruption reattaches to a new process, so the dropped-connection retries start over.
    if (current.state === "interrupted" && current.reattach) entry.count = 0;
    if (!enabled || (current.state === "interrupted" && !current.reattach) || entry.count >= reattachDelays.length) return;
    const session = current;
    const timer = window.setTimeout(() => { entry.count += 1; attachNow.current(session); }, current.state === "interrupted" ? 0 : reattachDelays[entry.count]);
    return () => window.clearTimeout(timer);
  }, [current?.id, current?.state, current?.generation, current?.reattach, enabled]);
  return useCallback((id: string) => { delete tries.current[id]; }, []);
}
// A session that is not an attach (#1432, the exec terminal): the WebSocket path it opens and the
// label of its screen. Its process ends for good, so the server's `exit` message closes the session
// with the exit code and nothing offers to reconnect to it.
export type SessionEndpoint = { path: string; label: string };

export function TerminalSession({ session, active, expanded, update, pending, onPasted, endpoint }: { session: Session; active: boolean; expanded: boolean; update: Manager["update"]; pending?: PendingPaste; onPasted?: Manager["pasteDelivered"]; endpoint?: SessionEndpoint }) {
  const mount = useRef<HTMLDivElement>(null);
  const terminal = useRef<Terminal | null>(null);
  const socket = useRef<WebSocket | null>(null);
  // fitNow(true) sends the size even when it equals the last one sent.
  const fitNow = useRef<(force?: boolean) => void>(() => {});
  // Only a real size change reaches the container; a repeated fit must not SIGWINCH its process again.
  // The terminal has one size shared by every attach (#1777): another view may have changed it since, so
  // becoming the shown terminal or taking focus sends the size again (force), and the last size sent wins.
  const sentSize = useRef("");
  const activeNow = useRef(active);
  const wasInterrupted = useRef(false);
  // Output frames received on the current connection, and how many of them xterm has parsed.
  const frames = useRef({ received: 0, parsed: 0 });
  const [drained, setDrained] = useState(0); // bumps when xterm has parsed every frame received so far
  activeNow.current = active;

  useEffect(() => {
    if (!mount.current) return;
    const term = new Terminal({ cursorBlink: true, cursorStyle: "underline", cursorInactiveStyle: "outline", convertEol: false,
      fontFamily: terminalFontFamily(), fontSize: 14, scrollback: 2000,
      theme: terminalThemeFor() });
    const fit = new FitAddon();
    terminal.current = term;
    term.loadAddon(fit);
    term.open(mount.current);
    let resizeFrame = 0;
    // A forced send waits in the frame with any other fit, so activation and the focus it gives send once.
    let forced = false;
    const resize = (force = false) => {
      if (!activeNow.current) return;
      forced ||= force;
      if (resizeFrame) cancelAnimationFrame(resizeFrame);
      resizeFrame = requestAnimationFrame(() => {
        resizeFrame = 0;
        if (!activeNow.current || !mount.current?.clientWidth || !mount.current.clientHeight) return;
        fit.fit();
        const size = `${term.cols}x${term.rows}`;
        if (socket.current?.readyState !== WebSocket.OPEN || (size === sentSize.current && !forced)) return;
        forced = false;
        sentSize.current = size;
        socket.current.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
      });
    };
    fitNow.current = resize;
    const onLayout = () => resize();
    const onFocus = () => resize(true);
    const observer = new ResizeObserver(onLayout);
    observer.observe(mount.current);
    if (mount.current.parentElement) observer.observe(mount.current.parentElement);
    window.addEventListener("resize", onLayout);
    window.visualViewport?.addEventListener("resize", onLayout);
    // Taking focus (a click into the terminal, or the focus activation gives it) sends the size again.
    const focusTarget = mount.current;
    focusTarget.addEventListener("focusin", onFocus);
    const input = term.onData(data => {
      if (activeNow.current && socket.current?.readyState === WebSocket.OPEN) socket.current.send(new TextEncoder().encode(data));
    });
    return () => {
      observer.disconnect(); window.removeEventListener("resize", onLayout);
      window.visualViewport?.removeEventListener("resize", onLayout);
      focusTarget.removeEventListener("focusin", onFocus);
      if (resizeFrame) cancelAnimationFrame(resizeFrame);
      input.dispose(); term.dispose(); terminal.current = null;
      fitNow.current = () => {};
    };
  }, []);

  useEffect(() => {
    if (session.state === "interrupted") {
      terminal.current?.reset();
      terminal.current?.write(session.reattach ? "\r\nPrevious terminal session ended. Attaching to the current process…\r\n" : "\r\nPrevious terminal session ended. Reconnect to attach to the current process.\r\n");
      wasInterrupted.current = true;
    } else if (session.state === "connecting" && wasInterrupted.current) {
      terminal.current?.reset();
      wasInterrupted.current = false;
    }
  }, [session.state, session.generation]);

  useEffect(() => {
    if (session.state === "disconnected" || session.state === "interrupted") return;
    let connection: WebSocket;
    try {
      connection = apiSocket(endpoint?.path ?? `${apiPath(session.scope)}/containers/${encodeURIComponent(session.container)}/attach`);
    } catch {
      update(session.id, session.generation, "disconnected", "Terminal connection failed. Check the server and retry.");
      return;
    }
    socket.current = connection;
    frames.current = { received: 0, parsed: 0 };
    connection.binaryType = "arraybuffer";
    let failure = "";
    let ready = false;
    let receivedOutput = false;
    let opened = false;
    // An attach counts as this browser's own while it is open (#1787): its system notices are shown,
    // and its own attach and detach are not.
    let release = () => {};
    connection.onopen = () => {
      opened = true;
      if (!endpoint) release = registerAttach(session.scope, session.container);
      sentSize.current = "";
      fitNow.current();
    };
    connection.onmessage = event => {
      if (event.data instanceof ArrayBuffer) {
        const counts = frames.current;
        counts.received += 1;
        terminal.current?.write(new Uint8Array(event.data), () => {
          counts.parsed += 1;
          if (frames.current === counts && counts.parsed === counts.received) setDrained(count => count + 1);
        });
        if (!receivedOutput) {
          receivedOutput = true;
          if (ready) update(session.id, session.generation, "attached", endpoint ? "Connected" : "Attached");
        }
      }
      else if (typeof event.data === "string") {
        try {
          const response = JSON.parse(event.data);
          if (response.type === "ready") {
            ready = true;
            update(session.id, session.generation, "attached", endpoint ? "Connected" : receivedOutput ? "Attached" : "Attached — waiting for container output. A prompt appears when the container runs an interactive shell.");
          }
          else if (response.type === "exit" && endpoint) {
            // The process is gone: the message is the session's last state, shown in the terminal too.
            failure = `Process exited with code ${typeof response.code === "number" ? response.code : "unknown"}`;
            terminal.current?.write(`\r\n${failure}\r\n`);
          }
          else if (response.type === "error") failure = typeof response.message === "string" ? response.message : "Terminal server error.";
          else failure = "Invalid terminal response.";
        } catch { failure = "Invalid terminal response."; }
        if (failure) { update(session.id, session.generation, "disconnected", failure); connection.close(); }
      }
    };
    // A refused upgrade hides its status code; ask the session route so a 401 signs the UI out (#1652).
    const checkSession = () => { if (!opened) { opened = true; checkSessionAfterSocketFailure(); } };
    connection.onerror = () => { release(); checkSession(); failure ||= "Terminal connection failed. Check the server and retry."; update(session.id, session.generation, "disconnected", failure); connection.close(); };
    connection.onclose = () => { release(); checkSession(); update(session.id, session.generation, "disconnected", failure || (endpoint ? "Terminal connection closed." : "Terminal connection closed. Reconnect to attach again.")); };
    return () => {
      release();
      connection.onopen = connection.onmessage = connection.onerror = connection.onclose = null;
      connection.close();
      if (socket.current === connection) socket.current = null;
    };
  }, [session.id, session.generation, session.scope, session.container, update, endpoint?.path]);

  useEffect(() => {
    if (!active) { terminal.current?.blur(); return; }
    // A session activated from a tab list (the majordomo tabs) leaves focus on the tab, so the arrow keys
    // keep moving between tabs instead of typing into the terminal. Becoming the shown terminal sends the
    // size even when unchanged here: another view of the same terminal may have set its own since.
    const frame = requestAnimationFrame(() => { fitNow.current(true); if (!document.activeElement?.closest('[role="tablist"]')) terminal.current?.focus(); });
    return () => cancelAnimationFrame(frame);
  }, [active]);

  // Deliver a queued paste once the session is attached and on screen. xterm wraps it in
  // bracketed-paste markers only when it has already parsed the program's request for them, and
  // the server sends "ready" before any output frame, so the paste also waits for output: until
  // every frame received so far is parsed and none has arrived for pasteSettleMs, or at most
  // pasteMaxWaitMs for a program that prints nothing. It is sent once, as one write, never submitted.
  const waitingSince = useRef<{ nonce: number; at: number } | null>(null);
  useEffect(() => {
    if (!pending || !active || session.state !== "attached" || socket.current?.readyState !== WebSocket.OPEN) return;
    if (waitingSince.current?.nonce !== pending.nonce) waitingSince.current = { nonce: pending.nonce, at: Date.now() };
    const { received, parsed } = frames.current;
    const settled = received > 0 && parsed === received;
    const remaining = Math.max(0, waitingSince.current.at + pasteMaxWaitMs - Date.now());
    const timer = setTimeout(() => {
      terminal.current?.paste(pending.text);
      terminal.current?.focus();
      onPasted?.(session.id, pending.nonce);
    }, settled ? Math.min(pasteSettleMs, remaining) : remaining);
    return () => clearTimeout(timer);
  }, [pending, active, session.state, session.id, onPasted, drained]);

  useEffect(() => {
    if (!active || !expanded) return;
    const frame = requestAnimationFrame(() => { fitNow.current(); terminal.current?.focus(); });
    return () => cancelAnimationFrame(frame);
  }, [active, expanded]);

  return <div className="terminal-session" hidden={!active} aria-hidden={!active}>
    <div className="terminal-screen" aria-label={endpoint?.label ?? `Terminal for ${session.scope.join(" / ")} / ${session.container}`}>
      {/* FitAddon sizes from the xterm parent's computed box; keep padding off it so rows/cols never spill under the panel border. */}
      <div ref={mount} className="terminal-mount" />
    </div>
  </div>;
}

// The main view's terminal of a cell. A cell that is also in the side panel (#1777) is attached here as
// well, over its own session: this workspace renders and attaches only the main view's sessions.
// autoAttach is the Profile's Auto-attach terminals setting (#1745): on, the selected attachable container
// attaches whenever the cell is started and nothing is attached or connecting; off, only Attach does.
// inPanel says whether the cell is in the side panel; onTogglePanel, when given, offers the Show in side
// panel toggle (#2005), which adds the cell to the side panel or removes it.
export function TerminalWorkspace({ scope, revision, inventory, manager, autoAttach = true, visible = true, controlsHost, onExpandedChange, inPanel = false, onTogglePanel, operation, onLifecycleAction, onSessionActions }: { scope: string[] | null; revision: number; inventory: InventoryResource; manager: Manager; autoAttach?: boolean; visible?: boolean; controlsHost: HTMLDivElement | null; onExpandedChange: (expanded: boolean) => void; inPanel?: boolean; onTogglePanel?: (scope: string[]) => void; operation?: LifecycleFeedback; onLifecycleAction?: (scope: string[], action: LifecycleAction, state?: string) => void; onSessionActions?: (actions: SessionAction[]) => void }) {
  const [expanded, setExpanded] = useState(false);
  const [{ attachScreens, skipBootScreen, terminalLimit }] = useSettings();
  const [skipAutoAttachFor, setSkipAutoAttachFor] = useState("");
  // The session id of the container whose Exec panel is open (#1432); "" when none is.
  const [execFor, setExecFor] = useState("");
  // The session id of the container whose Replay panel is open (#1783); "" when none is. Opening one
  // panel closes the other.
  const [replayFor, setReplayFor] = useState("");
  const expandButton = useRef<HTMLButtonElement>(null);
  const screens = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!scope) {
      setExpanded(false);
      onExpandedChange(false);
    }
  }, [scope, onExpandedChange]);
  useEffect(() => {
    if (!visible && expanded) {
      setExpanded(false);
      onExpandedChange(false);
    }
  }, [visible, expanded, onExpandedChange]);
  useEffect(() => {
    if (!expanded) return;
    const escape = (event: KeyboardEvent) => {
      // An open disclosure (the Advanced actions menu above the terminal) takes its own Escape first.
      if (event.key !== "Escape" || screens.current?.contains(event.target as Node) || (event.target as Element | null)?.closest?.("details[open]")) return;
      event.preventDefault();
      event.stopPropagation();
      setExpanded(false);
      onExpandedChange(false);
      requestAnimationFrame(() => expandButton.current?.focus());
    };
    window.addEventListener("keydown", escape, true);
    return () => window.removeEventListener("keydown", escape, true);
  }, [expanded]);
  const path = scope?.length === 4 ? `${apiPath(scope)}/containers` : null;
  const containers = useResource<Container[]>(path, revision);
  const workloads = containers.data?.filter(container => !container.root) ?? [];
  const eligible = workloads.filter(container => container.attachable);
  // Containers without a terminal are still listed: their output shows in the log view.
  const logOnly = workloads.filter(container => !container.attachable);
  const key = scope ? cellId(scope) : "";
  const mainSessions = manager.sessions.filter(item => item.view === "main");
  const openInCell = mainSessions.filter(item => cellId(item.scope) === key);
  // Attachable first, then log-only, then retained sessions whose container is gone: the default stays the first attachable one.
  const options = [
    ...eligible.map(container => container.id),
    ...logOnly.map(container => container.id),
    ...openInCell.map(item => item.container).filter(id => !workloads.some(container => container.id === id)),
  ];
  const selected = options.includes(manager.selection[key]) ? manager.selection[key] : options[0] ?? "";
  const currentId = scope && selected ? sessionId(scope, selected) : "";
  const current = mainSessions.find(item => item.id === currentId);
  const selectedEligible = eligible.some(container => container.id === selected);
  // The limit counts every view's sessions: a cell attached in both views holds two connections.
  const connections = liveConnections(manager.sessions);
  const cellStatus = inventory.data?.rows[3].find(row => cellId(row.scope) === key)?.doc.status;
  const cellState = cellStatus?.state;
  const unavailable = cellState && unavailableStates.has(cellState);
  const selectedListed = workloads.some(container => container.id === selected);
  const live = current?.state === "attached" || current?.state === "connecting";
  // The starting screen (#1786) takes the terminal's place while the cell is still starting, or, with
  // Skip the boot screen, while the container's setup runs; attaching waits for it.
  const selectedStatus = cellStatus?.containers?.find(container => container.name === selected || container.id === selected);
  const starting = attachScreens && !!scope && selectedEligible && !live
    && (cellState === "Pending" || (skipBootScreen && settingUp(selectedStatus)));
  // A live terminal needs an attachable container in a live cell; everything else that is listed shows its log.
  const mode: "terminal" | "logs" = scope && selectedListed && (!selectedEligible || unavailable) && !starting ? "logs" : "terminal";
  const logs = mode === "logs";
  // Exec runs in any listed container, attachable or not, of a cell that is running. The panel takes
  // the place of the terminal or log while it is open and closes when its container is deselected.
  const execOpen = !!currentId && execFor === currentId && selectedListed && !unavailable;
  // Replay plays the recording of an attachable container in any cell state. It opens no session, so
  // the attached terminal stays attached behind it and the terminal limit is untouched.
  const replayOpen = !execOpen && !!currentId && replayFor === currentId && selectedEligible;
  const panelOpen = execOpen || replayOpen;
  const atLimit = !current && (connections >= terminalLimit || manager.sessions.length >= terminalLimit);
  const reconnectLimited = (current?.state === "disconnected" || current?.state === "interrupted") && connections >= terminalLimit;
  useEffect(() => { setSkipAutoAttachFor(""); }, [key]);
  // Wait for the inventory: it is what tells whether the cell is available.
  // Only cellTerminal attaches: cellRead keeps this workspace mounted so existing sessions
  // survive, but inspecting a cell must not open a new terminal session (#1566). Nothing attaches
  // while a lifecycle action on the cell is still running.
  const canAutoAttach = autoAttach && visible && !!scope && !logs && !!inventory.data && !containers.loading && !containers.error && !!selected && selectedEligible && !unavailable && operation?.phase !== "pending" && skipAutoAttachFor !== currentId && !starting;
  useEffect(() => {
    if (!canAutoAttach || atLimit || current) return;
    manager.autoAttach(scope!, selected, manager.selection[key]);
  }, [canAutoAttach, key, selected, atLimit, current, manager.autoAttach]);
  // A session that ended — the cell restarted, or its connection dropped — attaches again.
  const forgetReattach = useReattach(current, canAutoAttach && !reconnectLimited, session => manager.attach(session.scope, session.container));
  // With auto-attach off, an attachable container with no session waits for Attach.
  const idle = !!currentId && !current && (skipAutoAttachFor === currentId || !autoAttach);
  const headerState = logs ? "Logs" : current?.state === "attached" ? "Attached" : starting ? "Starting…"
    : current?.message || (skipAutoAttachFor === currentId && currentId ? "Detached" : atLimit ? "Connection limit reached" : unavailable ? `Unavailable: ${cellState}` : containers.loading ? "Loading containers…" : containers.error ? "Container list unavailable" : !eligible.length ? "No attachable containers" : !selectedEligible ? "Container unavailable" : autoAttach ? "Connecting…" : "Detached");
  // With nothing to attach to, the terminal area carries the only (neutral) message.
  const empty = !!scope && !containers.loading && !containers.error && !workloads.length && !options.length;
  const limitMessage = "Terminal limit reached. Detach another terminal to free a connection or retained slot, or raise Terminal limit in Settings.";
  const staleContainers = containers.error && containers.data ? "Container list is stale. Refresh before attaching." : "";
  // The title row never carries these messages: the state dot's tooltip does, and the terminal area
  // shows an overlay (which cannot change the terminal's size) only while nothing is attached.
  const tooltip = logs ? unavailable ? `Cell is ${cellState}. Showing the last output of ${selected}.` : `Showing the output of ${selected}.`
    : atLimit || reconnectLimited ? limitMessage
    : unavailable && !live ? `Terminal unavailable: cell is ${cellState}.`
      : containers.error && !live ? `${headerState}: ${containers.error.message}`
        : staleContainers && !live ? staleContainers
          : current?.message || headerState;
  // An unavailable cell's one Start (#1951) is in the terminal's notice, labelled; the toolbar has none.
  // Any other state that allows Start (Degraded) shows no notice, so its Start stays in the toolbar.
  const startButton = scope && availableLifecycleActions(cellState).includes("start") && onLifecycleAction
    ? <Button variant="primary" size="sm" className="terminal-start" busy={operation?.phase === "pending" && operation.action === "start"} disabled={operation?.phase === "pending"} onClick={() => onLifecycleAction(scope, "start", cellState)}>Start</Button>
    : null;
  const overlay = !scope || empty || live || logs || panelOpen || starting ? null
    : atLimit || reconnectLimited ? <p className="terminal-limit" role="status">{limitMessage}</p>
      : unavailable ? <div className="terminal-unavailable"><p role="status">Terminal unavailable: cell is {cellState}.</p>{startButton}</div>
        : containers.error ? <><ErrorNotice error={containers.error} kind="Containers" />{staleContainers && <p className="stale">{staleContainers}</p>}</>
          : containers.loading && !containers.data ? <p role="status">Loading containers…</p>
            : null;
  const headerTone = logs ? "logs" : current?.state ?? (starting ? "connecting" : skipAutoAttachFor === currentId && currentId || atLimit || unavailable || containers.error || !eligible.length || !selectedEligible || !autoAttach ? "disconnected" : "connecting");
  const toggleExpanded = () => { const next = !expanded; setExpanded(next); onExpandedChange(next); };
  const resume = () => { setSkipAutoAttachFor(""); forgetReattach(currentId); manager.attach(scope!, selected); };
  // Attach, Detach and Reconnect swap within one slot. A dropped session also keeps Detach so its retained slot can be released.
  const connectButton = (label: "Attach" | "Detach" | "Reconnect", disabled: boolean, onClick: () => void) =>
    <button type="button" className="icon-button" aria-label={label} data-tooltip={label} disabled={disabled} onClick={onClick}><Icon name={label === "Attach" ? "attach" : label === "Detach" ? "detach" : "reconnect"} /></button>;
  const connectSlot = current?.state === "attached" || current?.state === "connecting" ? connectButton("Detach", false, () => { setSkipAutoAttachFor(current.id); manager.detach(current.id); })
    : current ? <>{connectButton("Reconnect", reconnectLimited || !selectedEligible || !!unavailable || !!containers.error, resume)}{connectButton("Detach", false, () => { setSkipAutoAttachFor(current.id); manager.detach(current.id); })}</>
    : idle ? connectButton("Attach", !!atLimit || !selectedEligible || !!unavailable || !!containers.error, resume) : null;
  const optionLabel = (id: string) => eligible.some(container => container.id === id) ? id : logOnly.some(container => container.id === id) ? `${id} (logs)` : `${id} (unavailable)`;
  const controls = scope && <div className="terminal-workspace-tools">
    {!empty && <span className={`terminal-connection-state ${headerTone}`} role="status" tabIndex={0} title={tooltip} data-tooltip={tooltip}><span className="state-dot" aria-hidden="true" /><span className="sr-only">{headerState}</span></span>}
    <div className="terminal-controls">
      {!!options.length && <><label htmlFor="terminal-container" className="sr-only">Container</label><select id="terminal-container" className="mono-id" value={selected} onChange={event => manager.select(scope, event.target.value)}>{options.map(id => <option key={id} value={id}>{optionLabel(id)}</option>)}</select>
        {!logs && connectSlot}
        {selectedEligible && <ReplayButton container={selected} open={replayOpen} onToggle={() => { setExecFor(""); setReplayFor(replayOpen ? "" : currentId); }} />}
        {selectedListed && <ExecButton container={selected} open={execOpen} reason={unavailable ? `Exec unavailable: cell is ${cellState}.` : ""} onToggle={() => { setReplayFor(""); setExecFor(execOpen ? "" : currentId); }} />}</>}
      {onTogglePanel && <SidePanelToggle shown={inPanel} onToggle={() => onTogglePanel(scope)} />}
      {!empty && <button ref={expandButton} type="button" className="icon-button" aria-label={expanded ? "Collapse terminal" : "Expand terminal"} data-tooltip={expanded ? "Collapse terminal" : "Expand terminal"} aria-expanded={expanded} aria-controls="terminal-screens" onClick={toggleExpanded}><Icon name={expanded ? "collapse" : "expand"} /></button>}
    </div>
  </div>;
  // The session group's actions as menu items (#1951): when the cell toolbar is too narrow for its icons it
  // folds them into its "more" menu, which runs the same handlers. Each item's handler is read when it is
  // chosen, so the menu never holds a stale one.
  const detach = () => { if (current) { setSkipAutoAttachFor(current.id); manager.detach(current.id); } };
  const items: (Omit<SessionAction, "onSelect"> & { run: () => void })[] = [];
  if (scope && options.length && !logs) {
    if (current?.state === "attached" || current?.state === "connecting") items.push({ id: "detach", label: "Detach", run: detach });
    else if (current) items.push({ id: "reconnect", label: "Reconnect", disabled: reconnectLimited || !selectedEligible || !!unavailable || !!containers.error, run: resume }, { id: "detach", label: "Detach", run: detach });
    else if (idle) items.push({ id: "attach", label: "Attach", disabled: !!atLimit || !selectedEligible || !!unavailable || !!containers.error, run: resume });
  }
  if (scope && options.length && selectedEligible) items.push({ id: "replay", label: replayOpen ? "Close Replay" : "Replay", run: () => { setExecFor(""); setReplayFor(replayOpen ? "" : currentId); } });
  if (scope && options.length && selectedListed) items.push({ id: "exec", label: execOpen ? "Close Exec" : "Exec", disabled: !!unavailable, run: () => { setReplayFor(""); setExecFor(execOpen ? "" : currentId); } });
  if (scope && onTogglePanel) items.push({ id: "panel", label: inPanel ? "Remove from side panel" : "Show in side panel", run: () => onTogglePanel(scope) });
  if (scope && !empty) items.push({ id: "expand", label: expanded ? "Collapse terminal" : "Expand terminal", run: toggleExpanded });
  const handlers = useRef<Record<string, () => void>>({});
  handlers.current = Object.fromEntries(items.map(item => [item.id, item.run]));
  const signature = visible ? JSON.stringify(items.map(({ id, label, disabled }) => [id, label, !!disabled])) : "[]";
  useEffect(() => {
    const listed: [string, string, boolean][] = JSON.parse(signature);
    onSessionActions?.(listed.map(([id, label, disabled]) => ({ id, label, disabled, onSelect: () => handlers.current[id]?.() })));
  }, [signature, onSessionActions]);
  return <>
    {controls && controlsHost && createPortal(controls, controlsHost)}
    <section className={`panel terminal-workspace${expanded ? " is-expanded" : ""}${empty ? " is-empty" : ""}`} id="cell-terminal" hidden={!scope} aria-label="Terminal workspace">
      {empty && <div className="empty-state terminal-empty"><p role="status">No containers are available.</p>{unavailable && startButton}</div>}
      {overlay && <div className="terminal-overlay">{overlay}</div>}
      {logs && unavailable && <div className="terminal-log-status" role="status">
        <span>Cell is {cellState}. Showing the last output of <code>{selected}</code>.</span>
        {startButton}
      </div>}
      <div className="terminal-screens" id="terminal-screens" ref={screens}>
        {mainSessions.map(session => <TerminalSession key={session.id} session={session} active={!!scope && visible && !logs && !panelOpen && session.id === currentId} expanded={expanded} update={manager.update} pending={manager.pastes[session.id]} onPasted={manager.pasteDelivered} />)}
        {starting && visible && <StartingScreen key={currentId} scope={scope!} container={selected} skipBoot={skipBootScreen} active={!panelOpen} onDone={cell => inventory.upsertCell(cell)} />}
        {/* Not mounting the log while hidden is what keeps cellRead free of log requests (#1566). */}
        {visible && logs && !panelOpen && <ContainerLog key={sessionId(scope!, selected)} scope={scope!} container={selected} attachable={selectedEligible} live={!unavailable} cellState={cellState} revision={revision} expanded={expanded} />}
        {/* Unmounting the panel closes its terminal's WebSocket, which is what kills the exec process. */}
        {execOpen && <ExecPanel key={currentId} scope={scope!} container={selected} visible={visible} expanded={expanded} onClose={() => setExecFor("")} />}
        {/* Replay reads the recording over HTTP only; hidden while the workspace is, so cellRead stays request-free. */}
        {replayOpen && visible && <ReplayPanel key={currentId} scope={scope!} container={selected} live={!unavailable} expanded={expanded} onClose={() => setReplayFor("")} />}
      </div>
    </section>
  </>;
}
