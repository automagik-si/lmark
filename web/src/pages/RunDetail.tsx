import { useEffect, useState } from "react";
import type { RunBundle } from "../types";
import { formatTime, formatTokens, formatUSD, formatWh } from "../types";

interface Props {
  runID: string;
  onBack: () => void;
}

function GatePill({ label, ok }: { label: string; ok?: boolean | null }) {
  if (ok === undefined || ok === null) {
    return <span className="badge">{label}: —</span>;
  }
  return (
    <span className={`badge ${ok ? "good" : "bad"}`}>
      {ok ? "✓" : "✕"} {label}
    </span>
  );
}

export function RunDetail({ runID, onBack }: Props) {
  const [bundle, setBundle] = useState<RunBundle | null>(null);
  const [err, setErr] = useState("");
  const [liveURL, setLiveURL] = useState("");
  const [startingLive, setStartingLive] = useState(false);
  const [selectedVideo, setSelectedVideo] = useState("master");

  useEffect(() => {
    setBundle(null);
    setErr("");
    setLiveURL("");
    setSelectedVideo("master");
    fetch(`/api/v1/runs/${runID}`)
      .then(async (r) => {
        const d = await r.json();
        if (!r.ok) throw new Error(d.error || "Not found");
        return d as RunBundle;
      })
      .then(setBundle)
      .catch((e) => setErr(String(e)));
  }, [runID]);

  async function launchLive() {
    setStartingLive(true);
    try {
      const resp = await fetch(`/api/v1/preview/${runID}`, { method: "POST" });
      const d = await resp.json();
      if (!resp.ok) throw new Error(d.error || "Live preview unavailable");
      setLiveURL(d.url);
    } catch (e) {
      setErr(String(e));
    } finally {
      setStartingLive(false);
    }
  }

  if (err && !bundle) {
    return (
      <div>
        <button className="btn" onClick={onBack}>← Back</button>
        <div className="card" style={{ marginTop: 16 }}>
          <div className="empty-state">{err}</div>
        </div>
      </div>
    );
  }
  if (!bundle) {
    return <div className="empty-state">Loading run details…</div>;
  }

  const { meta, eval: ev, judge, score } = bundle;
  const masterURL = ev?.video_file ? `/media/${meta.id}/${ev.video_file}` : "";
  const activeVideoURL =
    selectedVideo === "master"
      ? masterURL
      : `/media/${meta.id}/${selectedVideo}`;

  const violations = [
    ...(ev?.dep_violations || []).map((v) => `Dependency: ${v}`),
    ...(ev?.import_violations || []).map((v) => `Import: ${v}`),
    ...(ev?.zero_asset_violations || []).map((v) => `Zero-Asset: ${v}`),
    ...(ev?.runtime_hook_hits || []).map((v) => `Runtime Hook: ${v}`),
    ...(ev?.disallowed_requests || []).map((v) => `Network: ${v}`),
  ];

  return (
    <div>
      <div className="header-row">
        <div>
          <button className="btn" onClick={onBack} style={{ marginBottom: 10 }}>
            ← Back to Leaderboard
          </button>
          <h1 className="mono" style={{ fontSize: 21 }}>{meta.id}</h1>
          <p className="subtitle">
            {meta.user} · <span className="badge cyan">{meta.harness}</span>{" "}
            <strong className="mono">{meta.model}</strong>
            {meta.effort ? ` (${meta.effort})` : ""} · Suite v{meta.suite_version || "1.0"} · {meta.task}
          </p>
        </div>
        <div style={{ display: "flex", gap: 10, flexWrap: "wrap", alignItems: "center" }}>
          {ev && (
            <span className={`badge ${ev.passed ? "good" : "bad"}`}>
              GATE {ev.passed ? "PASS" : "FAIL"}
            </span>
          )}
          {ev?.avg_fps ? (
            <span className={`badge ${ev.realtime ? "good" : ""}`}>
              {ev.realtime ? "Real-Time ✓" : "Offline"} · {ev.avg_fps.toFixed(1)} FPS
            </span>
          ) : null}
          <button className="btn primary" disabled={startingLive} onClick={launchLive}>
            {startingLive ? "Starting local app…" : liveURL ? "Live Preview Running" : "Launch Local Preview"}
          </button>
        </div>
      </div>

      {score && (
        <div className="score-hero">
          <div className="score-hero-big">
            <span className="muted mono" style={{ textTransform: "uppercase", letterSpacing: "0.06em" }}>
              Realism Score
            </span>
            <span className="score-hero-val">{score.total.toLocaleString()}</span>
            <span className="muted mono">out of 10,000 pts</span>
          </div>
          <div className="score-hero-bars">
            <div className="axis-meter">
              <div className="axis-meter-head">
                <strong style={{ color: "var(--accent)" }}>Human Realism</strong>
                <span className="mono">{score.human.toLocaleString()} / 6,000</span>
              </div>
              <div className="axis-track">
                <div className="axis-fill seg-human" style={{ width: `${(score.human / 6000) * 100}%` }} />
              </div>
              <span className="muted mono">
                {(score.tier_votes ?? 0) > 0 || score.reality_votes > 0
                  ? `Craft ${(score.craft ?? 0).toLocaleString()}/3k · Turing ${(score.turing ?? 0).toLocaleString()}/3k${score.avg_realism_tier ? ` · ${score.avg_realism_tier.toFixed(2)}/5` : ""} · ${score.fooling_rate.toFixed(1)}% fooled (n=${score.reality_votes})`
                  : "Rate this clip on Human Eval or A/B Compare to unlock"}
              </span>
            </div>

            <div className="axis-meter">
              <div className="axis-meter-head">
                <strong style={{ color: "var(--good)" }}>Conformance Gate</strong>
                <span className="mono">{score.gate.toLocaleString()} / 2,500</span>
              </div>
              <div className="axis-track">
                <div className="axis-fill seg-gate" style={{ width: `${(score.gate / 2500) * 100}%` }} />
              </div>
              <span className="muted mono">
                Zero-Asset · Rail · 4-Probe Det. · Counterfactual · 3D
              </span>
            </div>

            <div className="axis-meter">
              <div className="axis-meter-head">
                <strong style={{ color: "var(--cyan)" }}>Real-Time Graphics</strong>
                <span className="mono">{score.perf.toLocaleString()} / 1,500</span>
              </div>
              <div className="axis-track">
                <div className="axis-fill seg-perf" style={{ width: `${(score.perf / 1500) * 100}%` }} />
              </div>
              <span className="muted mono">
                {ev?.avg_fps ? `${ev.avg_fps.toFixed(1)} FPS · p95 ${ev.p95_frame_ms?.toFixed(1) ?? "—"} ms` : "No FPS measured"}
              </span>
            </div>
          </div>
        </div>
      )}

      {liveURL && (
        <div className="card" style={{ marginBottom: 18 }}>
          <div className="video-head">
            <strong>Live Interactive Preview (SPACE toggles Rail ↔ Free-Cam)</strong>
            <a href={liveURL} target="_blank" rel="noreferrer" className="mono">
              Open {liveURL} ↗
            </a>
          </div>
          <iframe src={liveURL} style={{ width: "100%", height: 540, border: 0, background: "#000" }} />
        </div>
      )}

      <div className="detail-grid">
        <div className="card">
          <div className="video-head">
            <strong>Master Capture (Seek-Stepped BT.709)</strong>
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
              {masterURL && (
                <button
                  className={`tab ${selectedVideo === "master" ? "active" : ""}`}
                  style={{ padding: "3px 10px", fontSize: 12 }}
                  onClick={() => setSelectedVideo("master")}
                >
                  Master
                </button>
              )}
              {(ev?.segment_videos || []).map((seg, i) => (
                <button
                  key={seg}
                  className={`tab ${selectedVideo === seg ? "active" : ""}`}
                  style={{ padding: "3px 10px", fontSize: 12 }}
                  onClick={() => setSelectedVideo(seg)}
                >
                  Seg {i + 1}
                </button>
              ))}
            </div>
          </div>
          {activeVideoURL ? (
            <video key={activeVideoURL} className="video-el" src={activeVideoURL} controls autoPlay loop muted playsInline />
          ) : (
            <div className="empty-state">No showcase.mp4 recorded for this run.</div>
          )}

          {ev && (
            <div style={{ borderTop: "1px solid var(--border)" }}>
              <div className="video-head">
                <strong>Conformance Gate Probes (Axis 1)</strong>
                {ev.parallax_flag && <span className="badge bad">⚠ 2D Billboard Parallax Flag</span>}
              </div>
              <div className="gate-grid">
                <GatePill label="Zero-Asset" ok={ev.zero_asset_ok} />
                <GatePill label="Camera Rail" ok={ev.rail_ok} />
                <GatePill label="Order Det." ok={ev.determinism_ok} />
                <GatePill label="Reload Det." ok={ev.reload_ok} />
                <GatePill label="Seed Sens." ok={ev.seed_sensitive_ok} />
                <GatePill label="Live Parity" ok={ev.parity_ok} />
                {ev.counterfactual_ok !== undefined && ev.counterfactual_ok !== null && (
                  <GatePill label="Counterfactual" ok={ev.counterfactual_ok} />
                )}
                <GatePill label="Motion" ok={ev.motion_ok} />
                <GatePill label="Off-Rail 3D" ok={ev.offrail_ok} />
              </div>
            </div>
          )}
        </div>

        <div className="card">
          <div className="video-head">
            <strong>Provenance, Hardware &amp; Telemetry</strong>
            {ev?.three_version && <span className="badge mono">three@{ev.three_version}</span>}
          </div>
          <div className="kv-list">
            <div className="kv-item">
              <span className="muted">Wall / Build</span>
              <strong className="mono">
                {formatTime(meta.wall_s)} / {ev ? `${ev.build_s}s` : "—"}
              </strong>
            </div>
            <div className="kv-item">
              <span className="muted">{meta.energy?.energy_wh ? "Local Energy / Power" : "Cost / Tokens"}</span>
              <strong className="mono">
                {meta.energy?.energy_wh ? (
                  <>
                    ⚡ {formatWh(meta.energy.energy_wh)} ({meta.energy.avg_watts?.toFixed(0) ?? "—"}W · {formatUSD(meta.energy.electricity_usd)})
                  </>
                ) : meta.usage?.cost_usd ? (
                  <>
                    {formatUSD(meta.usage.cost_usd)} ({meta.usage.cost_source || "measured"})
                    {meta.usage.total_tokens ? ` · ${formatTokens(meta.usage.total_tokens)} tok` : ""}
                  </>
                ) : meta.usage?.total_tokens ? (
                  <>{formatTokens(meta.usage.total_tokens)} tok ({meta.usage.is_local ? "local" : "cloud"})</>
                ) : (
                  "—"
                )}
              </strong>
            </div>
            <div className="kv-item">
              <span className="muted">Files / Source LOC</span>
              <strong className="mono">{meta.files_changed} / {meta.source_loc}</strong>
            </div>
            <div className="kv-item">
              <span className="muted">Measured FPS (p95)</span>
              <strong className="mono">
                {ev?.avg_fps ? `${ev.avg_fps} fps (${ev.p95_frame_ms} ms)` : "—"}
              </strong>
            </div>
            <div className="kv-item">
              <span className="muted">Seek Step p95 / Max Tile Err</span>
              <strong className="mono">
                {ev?.seek_step_ms_p95 ? `${ev.seek_step_ms_p95}ms` : "—"} / {ev?.max_tile_error ?? "—"}
              </strong>
            </div>
            <div className="kv-item">
              <span className="muted">Opaque / Array Literals</span>
              <strong className="mono">
                {ev?.literal_opaque_bytes ?? 0} B / {ev?.literal_array_elements ?? 0} elems
              </strong>
            </div>
            <div className="kv-item">
              <span className="muted">Console / Page Errors</span>
              <strong className="mono">
                {ev ? `${ev.console_errors?.length ?? 0} / ${ev.page_errors?.length ?? 0}` : "—"}
              </strong>
            </div>
            <div className="kv-item" style={{ gridColumn: "1 / -1" }}>
              <span className="muted">Eval GPU Adapter</span>
              <strong className="mono" style={{ fontSize: 12 }}>
                {ev?.gpu_adapter || meta.hardware.gpu || `${meta.hardware.os}/${meta.hardware.arch}`}
                {ev?.software_gl ? " (SOFTWARE GL — RT VOID)" : ""}
              </strong>
            </div>
            {ev?.build_sha256 && (
              <div className="kv-item" style={{ gridColumn: "1 / -1" }}>
                <span className="muted">Build SHA-256 / Hidden Eval Seed</span>
                <strong className="mono" style={{ fontSize: 11.5, wordBreak: "break-all" }}>
                  {ev.build_sha256.slice(0, 24)}… · seed={ev.eval_seed}
                </strong>
              </div>
            )}
            {ev?.failure_reason && (
              <div className="kv-item" style={{ gridColumn: "1 / -1" }}>
                <span className="muted">Failure Reason</span>
                <span style={{ color: "var(--bad)" }}>{ev.failure_reason}</span>
              </div>
            )}
          </div>

          {ev?.fps_windows && ev.fps_windows.length > 0 && (
            <div style={{ borderTop: "1px solid var(--border)" }}>
              <div className="video-head">
                <strong>Per-Act Uncapped FPS Windows (Axis 2)</strong>
              </div>
              <table>
                <thead>
                  <tr>
                    <th>Window</th>
                    <th>Avg FPS</th>
                    <th>p95 ms</th>
                    <th>Stalls</th>
                    <th>Sim/Wall</th>
                  </tr>
                </thead>
                <tbody>
                  {ev.fps_windows.map((w, i) => (
                    <tr key={i}>
                      <td className="mono">{w.start_s}–{w.end_s}s</td>
                      <td className="mono">{w.avg_fps}</td>
                      <td className="mono">{w.p95_frame_ms}</td>
                      <td className="mono">{w.stalls}</td>
                      <td className="mono">{w.sim_s_per_wall_s}x</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </div>

      {violations.length > 0 && (
        <div className="card" style={{ marginTop: 18, borderColor: "rgba(248, 113, 113, 0.4)" }}>
          <div className="video-head">
            <strong style={{ color: "var(--bad)" }}>Anti-Cheat / Policy Violations ({violations.length})</strong>
          </div>
          <ul style={{ margin: 0, padding: "14px 28px", color: "var(--bad)", fontFamily: "var(--mono)", fontSize: 12.5 }}>
            {violations.map((v, i) => <li key={i}>{v}</li>)}
          </ul>
        </div>
      )}

      {ev?.checkpoint_shots && ev.checkpoint_shots.length > 0 && (
        <div className="card" style={{ marginTop: 18 }}>
          <div className="video-head">
            <strong>Rail Checkpoint Filmstrip</strong>
            <span className="muted">{ev.checkpoint_shots.length} checkpoints</span>
          </div>
          <div className="shots-grid">
            {ev.checkpoint_shots.map((rel) => (
              <div key={rel}>
                <div className="muted mono" style={{ marginBottom: 6 }}>{rel}</div>
                <img className="shot-img" src={`/media/${meta.id}/${rel}`} alt={rel} />
              </div>
            ))}
          </div>
        </div>
      )}

      {ev?.offrail_shots && ev.offrail_shots.length > 0 && (
        <div className="card" style={{ marginTop: 18 }}>
          <div className="video-head">
            <strong>4-Angle Off-Rail 3D Geometry Proof (Left · Right · High · Reverse)</strong>
            <span className="muted">{ev.offrail_shots.length} frames</span>
          </div>
          <div className="shots-grid">
            {ev.offrail_shots.map((rel) => (
              <div key={rel}>
                <div className="muted mono" style={{ marginBottom: 6 }}>{rel}</div>
                <img className="shot-img" src={`/media/${meta.id}/${rel}`} alt={rel} />
              </div>
            ))}
          </div>
        </div>
      )}

      {judge && (
        <div className="card" style={{ marginTop: 18 }}>
          <div className="video-head">
            <strong>Independent Agent Rubric Judge ({judge.judge_harness} / {judge.judge_model})</strong>
            <span className="badge good">{judge.overall.toFixed(1)} / 100</span>
          </div>
          <div style={{ padding: 16 }}>
            <p style={{ marginTop: 0 }}>{judge.summary}</p>
            <table>
              <thead>
                <tr>
                  <th>Criterion</th>
                  <th>Score</th>
                  <th>Notes</th>
                </tr>
              </thead>
              <tbody>
                {judge.criteria.map((c) => (
                  <tr key={c.id}>
                    <td className="mono">{c.id}</td>
                    <td className="mono"><strong>{c.score.toFixed(1)}</strong> / 10</td>
                    <td>{c.notes}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
