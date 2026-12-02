import { useCallback, useEffect, useRef, useState } from "react";
import { ArenaPairResponse, ArenaVoteResponse, formatTime } from "../types";

interface Props {
  initialTask: string;
  onOpenRun: (runID: string) => void;
}

export function Arena({ initialTask, onOpenRun }: Props) {
  const [task, setTask] = useState(initialTask);
  const [pair, setPair] = useState<ArenaPairResponse | null>(null);
  const [reveal, setReveal] = useState<ArenaVoteResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [voting, setVoting] = useState(false);
  const [playing, setPlaying] = useState(false);
  const [rate, setRate] = useState(1);

  const vidA = useRef<HTMLVideoElement>(null);
  const vidB = useRef<HTMLVideoElement>(null);

  const loadNext = useCallback(() => {
    setLoading(true);
    setReveal(null);
    setPlaying(false);
    const params = new URLSearchParams();
    if (task) params.set("task", task);
    fetch(`/api/v1/arena/pair?${params.toString()}`)
      .then((r) => r.json())
      .then((d: ArenaPairResponse) => setPair(d))
      .finally(() => setLoading(false));
  }, [task]);

  useEffect(() => {
    loadNext();
  }, [loadNext]);

  const syncPlayPause = () => {
    const a = vidA.current;
    const b = vidB.current;
    if (!a || !b) return;
    if (playing) {
      a.pause();
      b.pause();
      setPlaying(false);
    } else {
      a.playbackRate = rate;
      b.playbackRate = rate;
      void a.play();
      void b.play();
      setPlaying(true);
    }
  };

  const syncRestart = () => {
    const a = vidA.current;
    const b = vidB.current;
    if (!a || !b) return;
    a.currentTime = 0;
    b.currentTime = 0;
    a.playbackRate = rate;
    b.playbackRate = rate;
    void a.play();
    void b.play();
    setPlaying(true);
  };

  const changeRate = (next: number) => {
    setRate(next);
    if (vidA.current) vidA.current.playbackRate = next;
    if (vidB.current) vidB.current.playbackRate = next;
  };

  const submitVote = useCallback(
    async (outcome: "A" | "B" | "tie" | "both_bad") => {
      if (!pair?.pair_id || voting || reveal) return;
      setVoting(true);
      try {
        const res = await fetch("/api/v1/arena/vote", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ pair_id: pair.pair_id, outcome }),
        });
        if (res.ok) {
          const d: ArenaVoteResponse = await res.json();
          setReveal(d);
        }
      } finally {
        setVoting(false);
      }
    },
    [pair, voting, reveal],
  );

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.target instanceof HTMLSelectElement) return;
      if (e.key === "1") void submitVote("A");
      if (e.key === "2") void submitVote("tie");
      if (e.key === "3") void submitVote("both_bad");
      if (e.key === "4") void submitVote("B");
      if (e.key === " " && pair?.available) {
        e.preventDefault();
        syncPlayPause();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [submitVote, pair, playing, rate]);

  return (
    <div>
      <div className="header-row">
        <div>
          <h1>Blind Video Arena</h1>
          <p className="subtitle">
            Watch both full showcase videos side-by-side without knowing who built them. Your vote updates the global Bradley-Terry ranking.
          </p>
        </div>
        <div className="filters" style={{ margin: 0 }}>
          <input
            className="input"
            placeholder="Task filter (optional)"
            value={task}
            onChange={(e) => setTask(e.target.value)}
            style={{ width: 180 }}
          />
          <button className="btn" onClick={loadNext}>
            Skip / New Pair
          </button>
        </div>
      </div>

      {loading ? (
        <div className="card empty-state">Preparing blind video battle...</div>
      ) : !pair?.available ? (
        <div className="card empty-state">
          <p>{pair?.reason || "Not enough evaluated runs with videos yet."}</p>
          <code>lmark run dusk-regatta --harness agy --model neon</code>
        </div>
      ) : (
        <>
          <div className="arena-grid">
            <div className="video-panel">
              <div className="video-head">
                <strong>Entry A</strong>
                <span className="badge">{pair.task}</span>
              </div>
              <video
                ref={vidA}
                className="video-el"
                src={pair.side_a?.video_url}
                controls
                loop
                playsInline
              />
              {reveal && (
                <div className="kv-list" style={{ borderTop: "1px solid var(--border)" }}>
                  <div className="kv-item">
                    <span className="muted">Model</span>
                    <strong>{reveal.reveal_a.meta.model}</strong>
                  </div>
                  <div className="kv-item">
                    <span className="muted">Harness &amp; User</span>
                    <span className="mono">
                      {reveal.reveal_a.meta.harness} · @{reveal.reveal_a.meta.user}
                    </span>
                  </div>
                  <div className="kv-item">
                    <span className="muted">Time / FPS</span>
                    <span className="mono">
                      {formatTime(reveal.reveal_a.meta.wall_s)}
                      {reveal.reveal_a.eval?.avg_fps ? ` · ${reveal.reveal_a.eval.avg_fps.toFixed(1)} FPS` : ""}
                    </span>
                  </div>
                  <div className="kv-item">
                    <button className="btn" onClick={() => onOpenRun(reveal.reveal_a.meta.id)}>
                      Inspect Entry A
                    </button>
                  </div>
                </div>
              )}
            </div>

            <div className="video-panel">
              <div className="video-head">
                <strong>Entry B</strong>
                <span className="badge">{pair.task}</span>
              </div>
              <video
                ref={vidB}
                className="video-el"
                src={pair.side_b?.video_url}
                controls
                loop
                playsInline
              />
              {reveal && (
                <div className="kv-list" style={{ borderTop: "1px solid var(--border)" }}>
                  <div className="kv-item">
                    <span className="muted">Model</span>
                    <strong>{reveal.reveal_b.meta.model}</strong>
                  </div>
                  <div className="kv-item">
                    <span className="muted">Harness &amp; User</span>
                    <span className="mono">
                      {reveal.reveal_b.meta.harness} · @{reveal.reveal_b.meta.user}
                    </span>
                  </div>
                  <div className="kv-item">
                    <span className="muted">Time / FPS</span>
                    <span className="mono">
                      {formatTime(reveal.reveal_b.meta.wall_s)}
                      {reveal.reveal_b.eval?.avg_fps ? ` · ${reveal.reveal_b.eval.avg_fps.toFixed(1)} FPS` : ""}
                    </span>
                  </div>
                  <div className="kv-item">
                    <button className="btn" onClick={() => onOpenRun(reveal.reveal_b.meta.id)}>
                      Inspect Entry B
                    </button>
                  </div>
                </div>
              )}
            </div>
          </div>

          <div className="controls-bar">
            <button className="btn primary" onClick={syncPlayPause}>
              {playing ? "Pause Both [Space]" : "Play Both Synced [Space]"}
            </button>
            <button className="btn" onClick={syncRestart}>
              Restart Synced
            </button>
            {[1, 1.5, 2].map((sp) => (
              <button
                key={sp}
                className={`btn ${rate === sp ? "primary" : ""}`}
                onClick={() => changeRate(sp)}
              >
                {sp}x
              </button>
            ))}
          </div>

          {!reveal ? (
            <div className="vote-bar">
              <button className="vote-btn" disabled={voting} onClick={() => void submitVote("A")}>
                <span>Entry A is better</span>
                <span className="muted">Key [1]</span>
              </button>
              <button className="vote-btn" disabled={voting} onClick={() => void submitVote("tie")}>
                <span>Tie</span>
                <span className="muted">Key [2]</span>
              </button>
              <button className="vote-btn" disabled={voting} onClick={() => void submitVote("both_bad")}>
                <span>Both bad</span>
                <span className="muted">Key [3]</span>
              </button>
              <button className="vote-btn" disabled={voting} onClick={() => void submitVote("B")}>
                <span>Entry B is better</span>
                <span className="muted">Key [4]</span>
              </button>
            </div>
          ) : (
            <div className="controls-bar" style={{ borderColor: "var(--good)" }}>
              <span className="badge good">Vote recorded ({reveal.outcome}) — Identities revealed above!</span>
              <button className="btn primary" onClick={loadNext}>
                Next Blind Battle →
              </button>
            </div>
          )}
        </>
      )}
    </div>
  );
}
