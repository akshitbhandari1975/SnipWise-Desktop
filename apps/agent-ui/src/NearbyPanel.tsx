import { useEffect, useRef, useState } from "react";
import { create, fromJson, toJson } from "@bufbuild/protobuf";
import { ArrowUpRight, Check, Copy, Radio, Search, X } from "lucide-react";
import { NearbyRequestSchema, NearbyStatusSchema, PeerListSchema, type NearbyStatus, type Peer } from "../../../packages/api-client/src/generated/snipwise/nearby/v1/nearby_pb";
import type { DemoSnip } from "./demo";
import { copyText } from "./native";

async function api(path: string, body?: ReturnType<typeof create<typeof NearbyRequestSchema>>) {
  const response = await fetch(`/v1/nearby${path}`, {
    method: body ? "POST" : "GET",
    headers: { Authorization: `Bearer ${window.__SNIPWISE__?.token ?? ""}`, ...(body ? { "Content-Type": "application/json" } : {}) },
    body: body ? JSON.stringify(toJson(NearbyRequestSchema, body)) : undefined,
    cache: "no-store",
  });
  if (!response.ok) throw new Error((await response.text()).trim() || "Nearby sharing unavailable");
  return response.json();
}

export function NearbyPanel({ snips, initialId, onClose }: { snips: DemoSnip[]; initialId: string; onClose: () => void }) {
  const [mode, setMode] = useState<"send" | "receive">(initialId ? "send" : "receive");
  const [clip, setClip] = useState(initialId || snips[0]?.id || "");
  const [address, setAddress] = useState("");
  const [peers, setPeers] = useState<Peer[]>([]);
  const [status, setStatus] = useState<NearbyStatus>(() => create(NearbyStatusSchema));
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const live = useRef(true);
  const completed = useRef(false);
  const session = useRef("");
  useEffect(() => {
    live.current = true;
    let polling = false;
    const refresh = async () => {
      if (polling) return;
      polling = true;
      try {
        const next = fromJson(NearbyStatusSchema, await api(""));
        if (live.current) {
          setStatus(next); session.current = next.sessionId;
          if (next.phase === "completed" && !completed.current) { completed.current = true; window.dispatchEvent(new Event("snipwise-captured")); }
        }
      } catch (e) { if (live.current) setError(e instanceof Error ? e.message : "Connection unavailable"); }
      finally { polling = false; }
    };
    void refresh();
    const timer = window.setInterval(() => void refresh(), 750);
    return () => { live.current = false; window.clearInterval(timer); void api("/stop", create(NearbyRequestSchema, { sessionId: session.current })).catch(() => {}); };
  }, []);
  const active = status.receiving || status.sending || ["verify", "waiting", "transferring", "connecting"].includes(status.phase);
  const action = async (name: string, accept = false) => {
    setBusy(true); setError(""); completed.current = false;
    try {
      const next = fromJson(NearbyStatusSchema, await api(`/${name}`, create(NearbyRequestSchema, { address: address.trim(), snipId: clip, accept, sessionId: status.sessionId })));
      if (live.current) { setStatus(next); session.current = next.sessionId; }
      else if (next.sessionId) { void api("/stop", create(NearbyRequestSchema, { sessionId: next.sessionId })).catch(() => {}); }
    } catch (e) { if (live.current) setError(e instanceof Error ? e.message : "Could not start sharing"); }
    finally { if (live.current) setBusy(false); }
  };
  const scan = async () => {
    setBusy(true); setError("");
    try { const list = fromJson(PeerListSchema, await api("/peers")); if (live.current) setPeers(list.peers); }
    catch (e) { if (live.current) setError(e instanceof Error ? e.message : "Could not search"); }
    finally { if (live.current) setBusy(false); }
  };
  return <div className="folder-dialog-scrim" onMouseDown={onClose}>
    <section className="folder-dialog nearby-dialog" role="dialog" aria-modal="true" aria-labelledby="nearby-title" onMouseDown={e => e.stopPropagation()} onKeyDown={e => { if (e.key === "Escape") { e.stopPropagation(); onClose(); } }}>
      <div className="folder-dialog-top"><span className="folder-dialog-icon"><Radio size={19} /></span><button className="icon-button" aria-label="Close nearby sharing" onClick={onClose}><X size={18} /></button></div>
      <h2 id="nearby-title">Nearby snips</h2><p>Share one clip directly over the same Wi-Fi or Ethernet network. Both devices need SnipWise open.</p>
      <div className="nearby-tabs"><button disabled={active || busy} aria-pressed={mode === "send"} onClick={() => setMode("send")}>Send a clip</button><button disabled={active || busy} aria-pressed={mode === "receive"} onClick={() => setMode("receive")}>Receive</button></div>
      {!active && mode === "send" && <div className="nearby-fields">
        <label htmlFor="nearby-clip">Clip to send</label><select id="nearby-clip" value={clip} onChange={e => setClip(e.target.value)}>{snips.map(s => <option key={s.id} value={s.id}>{s.title.slice(0, 90)}</option>)}</select>
        <button className="button-secondary" disabled={busy} onClick={() => void scan()}><Search size={15} />{busy ? "Working…" : "Find receiving devices"}</button>
        {peers.map(peer => <button className={`nearby-peer ${address === peer.address ? "is-selected" : ""}`} key={peer.address} onClick={() => setAddress(peer.address)}><Radio size={15} /><span>{peer.name}<small>{peer.address}</small></span>{address === peer.address && <Check size={15} />}</button>)}
        <label htmlFor="nearby-address">Receiver address</label><input id="nearby-address" value={address} maxLength={64} placeholder="192.168.1.20:51234" onChange={e => setAddress(e.target.value)} />
        <p className="nearby-note">If discovery finds nothing, enter the address shown on the receiving device. Allow SnipWise through the firewall on your private network.</p>
        <button className="button-primary" disabled={busy || !clip || !address.trim()} onClick={() => void action("send")}><ArrowUpRight size={15} />Connect to receiver</button>
      </div>}
      {!active && mode === "receive" && <div className="nearby-fields"><p className="nearby-note">Become available for two minutes. You will confirm a matching code before receiving any clip content.</p><button className="button-primary" disabled={busy} onClick={() => void action("receive")}><Radio size={15} />Receive nearby</button></div>}
      {status.receiving && status.address && <div className="nearby-address"><span>Receiver address<strong>{status.address}</strong></span><button className="icon-button" aria-label="Copy receiver address" onClick={() => void copyText(status.address).catch(() => setError("Could not copy address"))}><Copy size={16} /></button></div>}
      {status.phase === "verify" && <div className="nearby-verification"><span>Compare this code on both devices</span><strong>{status.verification}</strong><p className="nearby-note">Confirm only if every digit matches. {status.snipType} · {(status.size / 1024).toFixed(1)} KB</p><div className="folder-dialog-actions"><button className="button-secondary" disabled={busy} onClick={() => void action("confirm", false)}>Decline</button><button className="button-primary" disabled={busy} onClick={() => void action("confirm", true)}><Check size={15} />Codes match{mode === "receive" ? " · Accept" : " · Send"}</button></div></div>}
      <div className="nearby-result" role="status">{status.phase === "receiving" ? "Waiting for a nearby sender…" : status.phase === "connecting" ? "Connecting securely…" : status.phase === "waiting" ? "Waiting for confirmation on the other device…" : status.phase === "transferring" ? "Transferring the clip…" : status.phase === "completed" ? (mode === "receive" ? "Received and saved to your local clips." : "The receiver saved your clip.") : status.phase === "expired" ? "Receiving timed out. Start again when both devices are ready." : ""}</div>
      {(error || status.error) && <p className="nearby-error" role="alert">{error || status.error}</p>}
      {active && <button className="button-secondary" disabled={busy} onClick={() => void action("stop")}>Stop sharing</button>}
      <p className="nearby-note nearby-footer">Received clips stay local. Sending creates a copy on the other device that you cannot recall.</p>
    </section>
  </div>;
}
