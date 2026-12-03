import { useEffect, useState } from "react";
import { Clipboard } from "lucide-react";
import { App } from "./App";
import { islandAction, isNative } from "./native";
import "./island.css";

type Mode = "edge" | "peek" | "open";

// The animated shell hosts the real dock, so every clip action stays shared.
export function IslandTray() {
  const [mode, setMode] = useState<Mode>(isNative ? "edge" : "open");
  const [saved, setSaved] = useState(false);
  useEffect(() => {
    const receive = (event: Event) => {
      const detail = (event as CustomEvent<{ mode: Mode; saved: boolean }>).detail;
      setMode(detail.mode); setSaved(detail.saved);
    };
    window.addEventListener("snipwise-island", receive);
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    const updateMotion = () => { void islandAction(motion.matches ? "motion-off" : "motion-on").catch(() => {}); };
    updateMotion(); motion.addEventListener("change", updateMotion);
    void islandAction("ready").catch(() => {});
    return () => { window.removeEventListener("snipwise-island", receive); motion.removeEventListener("change", updateMotion); };
  }, []);
  return <main className="island-root" data-mode={mode}>
    {mode === "open" ? <App /> : <button className="island-handle" aria-label="Open clipboard island" onClick={() => { if (isNative) void islandAction("open"); else setMode("open"); }} onMouseEnter={() => { if (!isNative) setMode("peek"); }}><Clipboard size={15} /><span>{saved ? "Saved to SnipWise" : "SnipWise"}</span><span className={`island-handle-dot ${saved ? "is-saved" : ""}`} /></button>}
  </main>;
}
