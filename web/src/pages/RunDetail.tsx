import { useEffect, useState } from "react";
import type { RunBundle } from "../types";
import {
  formatTime,
  formatTokens,
  formatUSD,
  formatWh,
  friendlyModelName,
  sceneFriendlyName,
} from "../types";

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

  useEffect(() => {
    setBundle(null);
    setErr("");
    fetch(`/api/v1/runs/${runID}`)
      .then(async (r) => {
        const d = await r.json();
        if (!r.ok) throw new Error(d.error || "Not found");
        return d as RunBundle;
      })
      .then(setBundle)
      .catch((e) => setErr(String(e)));
  }, [runID]);

  if (err && !bundle) {
    return (
      <div>
        <button className="btn" onClick={onBack}>← Back to Rankings</button>
        <div className="card" style={{ marginTop: 16 }}>
          <div className="empty-state">{err}</div>
        </div>
      </div>
    );
  }
  if (!bundle) {
    return <div className="empty-state">Loading video…</div>;
  }

  const { meta, eval: ev, judge, score } = bundle;
  const masterURL = ev?.video_file ? `/media/${meta.id}/${ev.video_file}` : "";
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
            ← Back to Rankings
          </button>
          <h1>
            {friendlyModelName(meta.model, meta.effort)} — {sceneFriendlyName(meta.task)}
          </h1>
          <p className="subtitle">
            Built from pure code in {formatTime(meta.wall_s)}
            {ev?.avg_fps ? ` · Plays at ${Math.round(ev.avg_fps)} fps` : ""}
          </p>
        </div>
        {score && (
          <div className="stat-pill" style={{ fontSize: 15 }}>
            Score <strong>{score.total.toLocaleString()}</strong> / 10,000
          </div>
        )}
      </div>

      <div className="detail-grid">
        <div className="card">
          {masterURL ? (
            <video key={masterURL} className="video-el" src={masterURL} controls autoPlay loop muted playsInline />
          ) : (
            <div className="empty-state">No video recorded for this scene yet.</div>
          )}
        </div>

        <div className="card">
          <div className="video-head">
            <strong>Summary</strong>
            {ev && (
              <span className={`badge ${ev.passed ? "good" : "bad"}`}>
                {ev.passed ? "✓ Passed All Rules" : "✕ Failed Rules"}
              </span>
            )}
          </div>
          <div className="kv-list">
            <div className="kv-item">
              <span className="muted">Overall Score</span>
              <strong>{score ? `${score.total.toLocaleString()} / 10,000` : "—"}</strong>
            </div>
            <div className="kv-item">
              <span className="muted">Human Rating</span>
              <strong>
                {score && (score.tier_votes ?? 0) > 0
                  ? `${score.avg_realism_tier?.toFixed(1)} / 5`
                  : "Not rated yet"}
              </strong>
            </div>
            <div className="kv-item">
              <span className="muted">Looked Like Real Camera</span>
              <strong>
                {score && score.reality_votes > 0
                  ? `${score.fooling_rate.toFixed(0)}% (${score.reality_votes} checks)`
                  : "0%"}
              </strong>
            </div>
            <div className="kv-item">
              <span className="muted">Time to Build</span>
              <strong>{formatTime(meta.wall_s)}</strong>
            </div>
            <div className="kv-item">
              <span className="muted">{meta.energy?.energy_wh ? "Local Power Used" : "Cost"}</span>
              <strong>
                {meta.energy?.energy_wh
                  ? `⚡ ${formatWh(meta.energy.energy_wh)} (${Math.round(meta.energy.avg_watts ?? 0)}W)`
                  : meta.usage?.cost_usd
                    ? formatUSD(meta.usage.cost_usd)
                    : "—"}
              </strong>
            </div>
            <div className="kv-item">
              <span className="muted">Video Smoothness</span>
              <strong>
                {ev?.avg_fps ? `${Math.round(ev.avg_fps)} fps${ev.realtime ? " (Smooth)" : ""}` : "—"}
              </strong>
            </div>
            {(meta.suite_version === "2.0" || (meta.orchestration?.subagents_spawned ?? 0) > 0) && (
              <div className="kv-item">
                <span className="muted">Parallel Teamwork</span>
                <strong>
                  {(meta.orchestration?.max_parallel_subagents ?? 0) > 0
                    ? `${meta.orchestration?.max_parallel_subagents} parallel helpers · ${meta.orchestration?.modular_files_created ?? 0} modules`
                    : "Single agent"}
                </strong>
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Deep technical verification tucked away cleanly for researchers & engineers */}
      <details className="tech-drawer">
        <summary>Technical Details &amp; Verification Proof</summary>
        <div className="tech-drawer-body">
          <div className="kv-list">
            <div className="kv-item">
              <span className="muted">Run ID</span>
              <strong className="mono" style={{ fontSize: 12 }}>{meta.id}</strong>
            </div>
            <div className="kv-item">
              <span className="muted">Harness / Model</span>
              <strong className="mono" style={{ fontSize: 12 }}>{meta.harness} / {meta.model}</strong>
            </div>
            <div className="kv-item">
              <span className="muted">Files / Source LOC</span>
              <strong className="mono">{meta.files_changed} / {meta.source_loc}</strong>
            </div>
            <div className="kv-item">
              <span className="muted">Tokens</span>
              <strong className="mono">{formatTokens(meta.usage?.total_tokens)}</strong>
            </div>
            {meta.orchestration && (
              <>
                <div className="kv-item">
                  <span className="muted">Subagents (Peak)</span>
                  <strong className="mono">
                    {meta.orchestration.subagents_spawned ?? 0} ({meta.orchestration.max_parallel_subagents ?? 0})
                  </strong>
                </div>
                <div className="kv-item">
                  <span className="muted">Modules / Tok/s</span>
                  <strong className="mono">
                    {meta.orchestration.modular_files_created ?? 0} /{" "}
                    {meta.orchestration.effective_tok_per_s ? `${meta.orchestration.effective_tok_per_s.toFixed(1)}` : "—"}
                  </strong>
                </div>
              </>
            )}
            <div className="kv-item" style={{ gridColumn: "1 / -1" }}>
              <span className="muted">Hardware</span>
              <strong className="mono" style={{ fontSize: 12 }}>
                {ev?.gpu_adapter || meta.hardware.gpu || `${meta.hardware.os}/${meta.hardware.arch}`}
              </strong>
            </div>
            {ev?.build_sha256 && (
              <div className="kv-item" style={{ gridColumn: "1 / -1" }}>
                <span className="muted">Build SHA-256 / Seed</span>
                <strong className="mono" style={{ fontSize: 11.5 }}>
                  {ev.build_sha256.slice(0, 24)}… · seed={ev.eval_seed}
                </strong>
              </div>
            )}
          </div>

          {ev && (
            <div className="gate-grid" style={{ borderTop: "1px solid var(--border)" }}>
              <GatePill label="Zero-Asset" ok={ev.zero_asset_ok} />
              <GatePill label="Camera Rail" ok={ev.rail_ok} />
              <GatePill label="Determinism" ok={ev.determinism_ok} />
              <GatePill label="Reload Stable" ok={ev.reload_ok} />
              <GatePill label="Seed Sensitive" ok={ev.seed_sensitive_ok} />
              <GatePill label="Live Parity" ok={ev.parity_ok} />
              {ev.counterfactual_ok !== undefined && ev.counterfactual_ok !== null && (
                <GatePill label="Counterfactual" ok={ev.counterfactual_ok} />
              )}
              <GatePill label="Motion" ok={ev.motion_ok} />
              <GatePill label="Off-Rail 3D" ok={ev.offrail_ok} />
            </div>
          )}

          {violations.length > 0 && (
            <div style={{ padding: "12px 16px", borderTop: "1px solid var(--border)" }}>
              <strong style={{ color: "var(--bad)" }}>Policy Violations ({violations.length})</strong>
              <ul style={{ margin: "6px 0 0", paddingLeft: 20, color: "var(--bad)", fontFamily: "var(--mono)", fontSize: 12 }}>
                {violations.map((v, i) => <li key={i}>{v}</li>)}
              </ul>
            </div>
          )}

          {ev?.offrail_shots && ev.offrail_shots.length > 0 && (
            <div style={{ borderTop: "1px solid var(--border)" }}>
              <div className="video-head">
                <strong>Extra Camera Angles (3D Proof)</strong>
              </div>
              <div className="shots-grid">
                {ev.offrail_shots.map((rel) => (
                  <div key={rel}>
                    <img className="shot-img" src={`/media/${meta.id}/${rel}`} alt={rel} />
                  </div>
                ))}
              </div>
            </div>
          )}

          {judge && (
            <div style={{ padding: 16, borderTop: "1px solid var(--border)" }}>
              <strong>Automated Rubric Notes ({judge.overall.toFixed(0)} / 100)</strong>
              <p className="muted" style={{ marginTop: 6 }}>{judge.summary}</p>
            </div>
          )}
        </div>
      </details>
    </div>
  );
}
