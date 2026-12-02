import { useEffect, useState } from "react";
import { formatTime, LeaderboardResponse, TaskItem } from "../types";

interface Props {
  onOpenRun: (runID: string) => void;
  onOpenArena: (task: string) => void;
}

export function Leaderboard({ onOpenRun, onOpenArena }: Props) {
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [task, setTask] = useState<string>("");
  const [harness, setHarness] = useState<string>("");
  const [search, setSearch] = useState<string>("");
  const [data, setData] = useState<LeaderboardResponse | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    fetch("/api/v1/tasks")
      .then((r) => r.json())
      .then((d) => setTasks(d.tasks || []))
      .catch(() => {});
  }, []);

  useEffect(() => {
    setLoading(true);
    const params = new URLSearchParams();
    if (task) params.set("task", task);
    if (harness) params.set("harness", harness);
    fetch(`/api/v1/leaderboard?${params.toString()}`)
      .then((r) => r.json())
      .then((d: LeaderboardResponse) => setData(d))
      .finally(() => setLoading(false));
  }, [task, harness]);

  const rows = (data?.rows || []).filter((r) => {
    if (!search.trim()) return true;
    const q = search.toLowerCase();
    return (
      r.model.toLowerCase().includes(q) ||
      r.user.toLowerCase().includes(q) ||
      r.harness.toLowerCase().includes(q) ||
      r.task.toLowerCase().includes(q)
    );
  });

  const harnesses = Array.from(new Set((data?.rows || []).map((r) => r.harness))).sort();

  return (
    <div>
      <div className="header-row">
        <div>
          <h1>Coding Agent Leaderboard</h1>
          <p className="subtitle">
            Full transparency on User, Model &amp; Harness — ranked by blind video Arena battles (Bradley-Terry) &amp; objective evals.
          </p>
        </div>
        <div className="stats-strip">
          <div className="stat-pill">
            Runs <strong>{data?.total_runs ?? 0}</strong>
          </div>
          <div className="stat-pill">
            Blind Votes <strong>{data?.total_votes ?? 0}</strong>
          </div>
          <button className="btn primary" onClick={() => onOpenArena(task)}>
            Vote in Blind Video Arena
          </button>
        </div>
      </div>

      <div className="tabs">
        <button className={`tab ${task === "" ? "active" : ""}`} onClick={() => setTask("")}>
          Overview (All Tasks)
        </button>
        {tasks.map((t) => (
          <button
            key={t.id}
            className={`tab ${task === t.id ? "active" : ""}`}
            onClick={() => setTask(t.id)}
          >
            {t.title} ({t.runs})
          </button>
        ))}
      </div>

      <div className="filters">
        <input
          className="input"
          placeholder="Filter by model, user, harness..."
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          style={{ minWidth: 260 }}
        />
        <select className="select" value={harness} onChange={(e) => setHarness(e.target.value)}>
          <option value="">All Harnesses</option>
          {harnesses.map((h) => (
            <option key={h} value={h}>
              {h}
            </option>
          ))}
        </select>
      </div>

      <div className="card">
        {loading ? (
          <div className="empty-state">Loading leaderboard...</div>
        ) : rows.length === 0 ? (
          <div className="empty-state">
            <p>No benchmark runs yet for this filter.</p>
            <code>lmark</code>
          </div>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Rank</th>
                  <th>Model</th>
                  <th>Harness</th>
                  <th>User</th>
                  <th>Task</th>
                  <th>Rating (BT ± 95% CI)</th>
                  <th>Votes</th>
                  <th>Pass %</th>
                  <th>Time / FPS</th>
                  <th>Judge</th>
                  <th>Output</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={`${r.task}-${r.system_key}`}>
                    <td className="mono">
                      <strong>#{r.rank}</strong>
                      {r.rank_best !== r.rank_worst && (
                        <div className="muted">
                          [{r.rank_best}–{r.rank_worst}]
                        </div>
                      )}
                    </td>
                    <td>
                      <div style={{ fontWeight: 600 }}>{r.model}</div>
                      {r.effort && <span className="muted">effort: {r.effort}</span>}
                    </td>
                    <td>
                      <span className="badge accent">{r.harness}</span>
                      {r.harness_version && <div className="muted">{r.harness_version}</div>}
                    </td>
                    <td className="mono">@{r.user}</td>
                    <td>
                      <span className="badge">{r.task}</span>
                    </td>
                    <td className="mono">
                      <strong>{r.rating.toFixed(1)}</strong>
                      {r.ci_half_width > 0 && <span className="muted"> ±{r.ci_half_width.toFixed(1)}</span>}
                    </td>
                    <td className="mono">
                      {r.votes}
                      {r.votes > 0 && (
                        <div className="muted">
                          {r.wins}W-{r.losses}L-{r.ties}T
                        </div>
                      )}
                    </td>
                    <td>
                      <span className={`badge ${r.pass_rate >= 99 ? "good" : r.pass_rate === 0 ? "bad" : ""}`}>
                        {r.pass_rate.toFixed(0)}% ({r.runs_count})
                      </span>
                    </td>
                    <td className="mono">
                      {formatTime(r.avg_wall_s)}
                      {r.avg_fps ? <div className="muted">{r.avg_fps.toFixed(1)} FPS</div> : null}
                    </td>
                    <td className="mono">
                      {r.avg_judge_score ? `${r.avg_judge_score.toFixed(1)}/100` : "—"}
                    </td>
                    <td>
                      <button className="btn" onClick={() => onOpenRun(r.latest_run_id)}>
                        {r.has_video ? "Watch & Inspect" : "Inspect"}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
