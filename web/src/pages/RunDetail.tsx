import { useEffect, useState } from "react";
import { formatTime, RunBundle } from "../types";

interface Props {
  runID: string;
  onBack: () => void;
}

export function RunDetail({ runID, onBack }: Props) {
  const [bundle, setBundle] = useState<RunBundle | null>(null);
  const [liveURL, setLiveURL] = useState<string | null>(null);
  const [liveErr, setLiveErr] = useState<string | null>(null);
  const [launching, setLaunching] = useState(false);

  useEffect(() => {
    fetch(`/api/v1/runs/${runID}`)
      .then((r) => r.json())
      .then((d: RunBundle) => setBundle(d))
      .catch(() => {});
  }, [runID]);

  const launchLive = async () => {
    setLaunching(true);
    setLiveErr(null);
    try {
      const res = await fetch(`/api/v1/preview/${runID}`, { method: "POST" });
      const d = await res.json();
      if (!res.ok) {
        setLiveErr(d.error || "Unable to launch live preview");
      } else {
        setLiveURL(d.url);
        window.open(d.url, "_blank", "noopener");
      }
    } catch (e) {
      setLiveErr(String(e));
    } finally {
      setLaunching(false);
    }
  };

  if (!bundle) {
    return <div className="card empty-state">Loading run {runID}...</div>;
  }

  const { meta, eval: ev, judge } = bundle;

  return (
    <div>
      <div className="header-row">
        <div>
          <button className="btn" onClick={onBack} style={{ marginBottom: 10 }}>
            ← Back to Leaderboard
          </button>
          <h1>
            {meta.model}{" "}
            <span className="badge accent" style={{ verticalAlign: "middle" }}>
              {meta.harness}
            </span>
          </h1>
          <p className="subtitle">
            Run <span className="mono">{meta.id}</span> · built by <span className="mono">@{meta.user}</span>
            {meta.effort ? ` · effort: ${meta.effort}` : ""}
          </p>
        </div>
        <div className="stats-strip">
          <button className="btn primary" disabled={launching} onClick={() => void launchLive()}>
            {launching ? "Starting..." : "Launch Live Output"}
          </button>
          {liveURL && (
            <a className="btn" href={liveURL} target="_blank" rel="noreferrer">
              Open {liveURL}
            </a>
          )}
        </div>
      </div>

      {liveErr && (
        <div className="card" style={{ padding: 12, marginBottom: 16, borderColor: "var(--bad)", color: "var(--bad)" }}>
          {liveErr}
        </div>
      )}

      <div className="detail-grid">
        <div style={{ display: "flex", flexDirection: "column", gap: 18 }}>
          {ev?.video_file && (
            <div className="video-panel">
              <div className="video-head">
                <strong>Full Showcase Video</strong>
                <span className="mono muted">{ev.video_file}</span>
              </div>
              <video
                className="video-el"
                src={`/media/${meta.id}/${ev.video_file}`}
                controls
                playsInline
              />
            </div>
          )}

          {ev?.screenshots && ev.screenshots.length > 0 && (
            <div className="card">
              <div className="video-head">
                <strong>Captured Screenshots</strong>
              </div>
              <div className="shots-grid">
                {ev.screenshots.map((s) => (
                  <div key={s}>
                    <img className="shot-img" src={`/media/${meta.id}/${s}`} alt={s} />
                    <div className="muted mono" style={{ marginTop: 4 }}>
                      {s}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          {judge && (
            <div className="card">
              <div className="video-head">
                <strong>Independent Harness Judge ({judge.judge_harness} / {judge.judge_model})</strong>
                <span className="badge good">{judge.overall.toFixed(1)} / 100</span>
              </div>
              <div style={{ padding: 16 }}>
                <p style={{ marginTop: 0 }}>{judge.summary}</p>
                <table>
                  <thead>
                    <tr>
                      <th>Criterion</th>
                      <th>Score</th>
                      <th>Notes &amp; Evidence</th>
                    </tr>
                  </thead>
                  <tbody>
                    {judge.criteria.map((c) => (
                      <tr key={c.id}>
                        <td className="mono">{c.id}</td>
                        <td className="mono">
                          <strong>{c.score.toFixed(1)}/10</strong>
                        </td>
                        <td>
                          <div>{c.notes}</div>
                          {c.evidence && c.evidence.length > 0 && (
                            <div className="muted mono">{c.evidence.join(", ")}</div>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>

        <div style={{ display: "flex", flexDirection: "column", gap: 18 }}>
          <div className="card">
            <div className="video-head">
              <strong>System &amp; Hardware Receipt</strong>
            </div>
            <div className="kv-list">
              <div className="kv-item">
                <span className="muted">User</span>
                <span className="mono">@{meta.user}</span>
              </div>
              <div className="kv-item">
                <span className="muted">Task</span>
                <span className="mono">{meta.task}</span>
              </div>
              <div className="kv-item">
                <span className="muted">Harness</span>
                <span className="mono">
                  {meta.harness} {meta.harness_version || ""}
                </span>
              </div>
              <div className="kv-item">
                <span className="muted">Model</span>
                <span className="mono">{meta.model}</span>
              </div>
              <div className="kv-item">
                <span className="muted">Wall Clock</span>
                <span className="mono">{formatTime(meta.wall_s)}</span>
              </div>
              <div className="kv-item">
                <span className="muted">Workspace Output</span>
                <span className="mono">
                  {meta.files_changed} files · {meta.source_loc} LOC
                </span>
              </div>
              <div className="kv-item">
                <span className="muted">OS / Arch</span>
                <span className="mono">
                  {meta.hardware.os} / {meta.hardware.arch}
                </span>
              </div>
              <div className="kv-item">
                <span className="muted">RAM</span>
                <span className="mono">{meta.hardware.ram_gib ? `${meta.hardware.ram_gib} GiB` : "—"}</span>
              </div>
              {meta.hardware.cpu && (
                <div className="kv-item" style={{ gridColumn: "1 / -1" }}>
                  <span className="muted">CPU</span>
                  <span className="mono">{meta.hardware.cpu}</span>
                </div>
              )}
              {meta.hardware.gpu && (
                <div className="kv-item" style={{ gridColumn: "1 / -1" }}>
                  <span className="muted">GPU</span>
                  <span className="mono">
                    {meta.hardware.gpu} {meta.hardware.gpu_vram ? `(${meta.hardware.gpu_vram})` : ""}
                  </span>
                </div>
              )}
            </div>
          </div>

          {ev && (
            <div className="card">
              <div className="video-head">
                <strong>Objective Eval</strong>
                <span className={`badge ${ev.passed ? "good" : "bad"}`}>{ev.passed ? "PASS" : "FAIL"}</span>
              </div>
              <div className="kv-list">
                <div className="kv-item">
                  <span className="muted">Build</span>
                  <span className="mono">
                    exit {ev.build_exit} ({ev.build_s}s)
                  </span>
                </div>
                <div className="kv-item">
                  <span className="muted">Unit Tests</span>
                  <span className="mono">
                    {ev.tests_passed} pass / {ev.tests_failed} fail
                  </span>
                </div>
                <div className="kv-item">
                  <span className="muted">HTTP / Non-Blank</span>
                  <span className="mono">
                    {ev.http_status} · {(ev.non_blank_ratio * 100).toFixed(1)}%
                  </span>
                </div>
                <div className="kv-item">
                  <span className="muted">Transfer</span>
                  <span className="mono">{ev.transfer_kib.toFixed(1)} KiB</span>
                </div>
                <div className="kv-item">
                  <span className="muted">Overflow (1440 / 390)</span>
                  <span className="mono">
                    {ev.desktop_overflow_px}px / {ev.mobile_overflow_px}px
                  </span>
                </div>
                <div className="kv-item">
                  <span className="muted">Console / Page Errors</span>
                  <span className="mono">
                    {ev.console_errors.length} / {ev.page_errors.length}
                  </span>
                </div>
                {ev.avg_fps ? (
                  <div className="kv-item">
                    <span className="muted">Measured Perf</span>
                    <span className="mono">
                      {ev.avg_fps.toFixed(1)} FPS (p95 {ev.p95_frame_ms?.toFixed(1)}ms)
                    </span>
                  </div>
                ) : null}
                {ev.step_mode_ok !== undefined && ev.step_mode_ok !== null && (
                  <div className="kv-item">
                    <span className="muted">Step Mode</span>
                    <span className={`badge ${ev.step_mode_ok ? "good" : "bad"}`}>
                      {ev.step_mode_ok ? "OK" : "FAIL"}
                    </span>
                  </div>
                )}
              </div>
              {ev.failure_reason && (
                <div style={{ padding: "0 16px 16px", color: "var(--bad)", fontSize: 13 }}>
                  {ev.failure_reason}
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
