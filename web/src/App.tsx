import { useState } from "react";
import { Arena } from "./pages/Arena";
import { Leaderboard } from "./pages/Leaderboard";
import { RunDetail } from "./pages/RunDetail";

type Route =
  | { page: "leaderboard" }
  | { page: "arena"; task: string }
  | { page: "run"; id: string };

export function App() {
  const [route, setRoute] = useState<Route>({ page: "leaderboard" });

  return (
    <div className="shell">
      <header className="topbar">
        <div className="brand" onClick={() => setRoute({ page: "leaderboard" })}>
          <span className="brand-mark">lm</span>
          <span>lmark</span>
        </div>
        <nav className="nav">
          <button
            className={`nav-btn ${route.page === "leaderboard" ? "active" : ""}`}
            onClick={() => setRoute({ page: "leaderboard" })}
          >
            Leaderboard
          </button>
          <button
            className={`nav-btn ${route.page === "arena" ? "active" : ""}`}
            onClick={() => setRoute({ page: "arena", task: "" })}
          >
            Blind Video Arena
          </button>
        </nav>
      </header>

      <main className="main">
        {route.page === "leaderboard" && (
          <Leaderboard
            onOpenRun={(id) => setRoute({ page: "run", id })}
            onOpenArena={(task) => setRoute({ page: "arena", task })}
          />
        )}
        {route.page === "arena" && (
          <Arena
            initialTask={route.task}
            onOpenRun={(id) => setRoute({ page: "run", id })}
          />
        )}
        {route.page === "run" && (
          <RunDetail
            runID={route.id}
            onBack={() => setRoute({ page: "leaderboard" })}
          />
        )}
      </main>
    </div>
  );
}
