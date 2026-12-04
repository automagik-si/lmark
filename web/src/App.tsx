import { useEffect, useState } from "react";
import { Arena } from "./pages/Arena";
import { Leaderboard } from "./pages/Leaderboard";
import { Methodology } from "./pages/Methodology";
import { RealityTest } from "./pages/RealityTest";
import { RunDetail } from "./pages/RunDetail";

type Route =
  | { page: "leaderboard" }
  | { page: "arena"; task: string }
  | { page: "eval" }
  | { page: "methodology" }
  | { page: "run"; id: string };

function parseLocation(): Route {
  const p = window.location.pathname.replace(/\/+$/, "") || "/";
  if (p === "/arena") return { page: "arena", task: "" };
  if (p === "/eval" || p === "/reality") return { page: "eval" };
  if (p === "/methodology") return { page: "methodology" };
  if (p.startsWith("/runs/")) {
    return { page: "run", id: decodeURIComponent(p.slice("/runs/".length)) };
  }
  return { page: "leaderboard" };
}

function routePath(r: Route): string {
  switch (r.page) {
    case "leaderboard":
      return "/";
    case "arena":
      return "/arena";
    case "eval":
      return "/eval";
    case "methodology":
      return "/methodology";
    case "run":
      return `/runs/${r.id}`;
  }
}

export function App() {
  const [route, setRoute] = useState<Route>(() => parseLocation());

  function navigate(next: Route) {
    setRoute(next);
    const target = routePath(next);
    if (window.location.pathname !== target) {
      window.history.pushState({}, "", target);
    }
  }

  useEffect(() => {
    const onPop = () => setRoute(parseLocation());
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  return (
    <div className="shell">
      <header className="topbar">
        <div className="brand" onClick={() => navigate({ page: "leaderboard" })}>
          <span className="brand-mark">RB</span>
          <span>Realism-Bench</span>
          <span className="brand-ver">v1.1</span>
        </div>
        <nav className="nav">
          <button
            className={`nav-btn ${route.page === "leaderboard" ? "active" : ""}`}
            onClick={() => navigate({ page: "leaderboard" })}
          >
            Leaderboard &amp; Analytics
          </button>
          <button
            className={`nav-btn ${route.page === "arena" ? "active" : ""}`}
            onClick={() => navigate({ page: "arena", task: "" })}
          >
            A/B Compare
          </button>
          <button
            className={`nav-btn ${route.page === "eval" ? "active" : ""}`}
            onClick={() => navigate({ page: "eval" })}
          >
            Human Eval (1–5)
          </button>
          <button
            className={`nav-btn ${route.page === "methodology" ? "active" : ""}`}
            onClick={() => navigate({ page: "methodology" })}
          >
            Protocol
          </button>
        </nav>
      </header>

      <main className="main">
        {route.page === "leaderboard" && (
          <Leaderboard
            onOpenRun={(id) => navigate({ page: "run", id })}
            onOpenArena={(task) => navigate({ page: "arena", task })}
            onOpenEval={() => navigate({ page: "eval" })}
          />
        )}
        {route.page === "arena" && (
          <Arena
            initialTask={route.task}
            onOpenRun={(id) => navigate({ page: "run", id })}
            onOpenLeaderboard={() => navigate({ page: "leaderboard" })}
            onOpenReality={() => navigate({ page: "eval" })}
          />
        )}
        {route.page === "eval" && (
          <RealityTest
            onOpenRun={(id) => navigate({ page: "run", id })}
            onOpenArena={() => navigate({ page: "arena", task: "" })}
            onOpenLeaderboard={() => navigate({ page: "leaderboard" })}
            onOpenMethodology={() => navigate({ page: "methodology" })}
          />
        )}
        {route.page === "methodology" && <Methodology />}
        {route.page === "run" && (
          <RunDetail
            runID={route.id}
            onBack={() => navigate({ page: "leaderboard" })}
          />
        )}
      </main>
    </div>
  );
}
