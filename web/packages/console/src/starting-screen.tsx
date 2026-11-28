import { useEffect, useRef, useState } from "react";
import { apiSocket } from "@kukeon/api-client";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { apiPath } from "./routes";
import type { Doc } from "./inventory";
import { terminalThemeFor, type Theme } from "./terminal";

// The supervisor phases before a container's workload starts (#1786).
const setupPhases = new Set(["Config", "Repos", "Stages"]);

// settingUp reports whether a container status says its setup (repos, setup stages) is still running.
export function settingUp(container: { supervisor?: { phase?: string; exit?: unknown } } | undefined) {
  return !!container?.supervisor && !container.supervisor.exit && setupPhases.has(container.supervisor.phase ?? "");
}

export function prefersReducedMotion() {
  return typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

// The starting screen (#1786): a read-only terminal fed by the screen route while the cell or its
// container is still starting, or, with skipBoot, while its setup runs. It takes the terminal session's
// place and classes, so the terminal area keeps its size. When the server reports the container no
// longer waits, onDone receives the cell it read and the workspace attaches as usual.
export function StartingScreen({ scope, container, theme, skipBoot, active, onDone }: { scope: string[]; container: string; theme: Theme; skipBoot: boolean; active: boolean; onDone: (cell: Doc) => void }) {
  const mount = useRef<HTMLDivElement>(null);
  const done = useRef(onDone);
  done.current = onDone;
  const [message, setMessage] = useState("");
  const terminal = useRef<Terminal | null>(null);
  useEffect(() => { if (terminal.current) terminal.current.options.theme = terminalThemeFor(theme); }, [theme]);
  useEffect(() => {
    if (!mount.current) return;
    const term = new Terminal({ disableStdin: true, cursorBlink: false, convertEol: false, scrollback: 0,
      fontFamily: "ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, 'Liberation Mono', monospace", fontSize: 14,
      theme: terminalThemeFor(theme) });
    const fit = new FitAddon();
    terminal.current = term;
    term.loadAddon(fit);
    term.open(mount.current);
    const query = new URLSearchParams({ scene: "starting", motion: prefersReducedMotion() ? "reduced" : "full" });
    if (skipBoot) query.set("skipBoot", "true");
    let socket: WebSocket | null = null;
    try {
      socket = apiSocket(`${apiPath(scope)}/containers/${encodeURIComponent(container)}/screen?${query}`);
    } catch {
      setMessage("Starting screen unavailable.");
    }
    let sent = "";
    let frame = 0;
    const resize = () => {
      if (frame) cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        frame = 0;
        if (!mount.current?.clientWidth || !mount.current.clientHeight) return;
        fit.fit();
        const size = `${term.cols}x${term.rows}`;
        if (socket?.readyState !== WebSocket.OPEN || size === sent) return;
        sent = size;
        socket.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
      });
    };
    const observer = new ResizeObserver(resize);
    observer.observe(mount.current);
    if (socket) {
      socket.binaryType = "arraybuffer";
      socket.onopen = resize;
      socket.onmessage = event => {
        if (event.data instanceof ArrayBuffer) { term.write(new Uint8Array(event.data)); return; }
        try {
          const response = JSON.parse(event.data);
          if (response.type === "done" && response.cell) done.current(response.cell as Doc);
          else if (response.type === "error") setMessage(typeof response.message === "string" ? response.message : "Starting screen unavailable.");
        } catch { /* Ignore a malformed message; the inventory refresh still moves the terminal on. */ }
      };
    }
    return () => {
      observer.disconnect();
      if (frame) cancelAnimationFrame(frame);
      if (socket) { socket.onopen = socket.onmessage = null; socket.close(); }
      term.dispose();
      terminal.current = null;
    };
  }, [scope.join("/"), container, skipBoot]);
  return <div className="terminal-session terminal-starting" hidden={!active} aria-hidden={!active}>
    <div className="terminal-screen" role="status" aria-label={`Starting screen for ${scope.join(" / ")} / ${container}`} aria-description={message || undefined}>
      <div ref={mount} className="terminal-mount" />
    </div>
  </div>;
}
