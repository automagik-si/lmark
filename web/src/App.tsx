import { useEffect, useState } from "react";
import { Arena } from "./pages/Arena";
import { Leaderboard } from "./pages/Leaderboard";
import { Methodology } from "./pages/Methodology";
import { RealityTest } from "./pages/RealityTest";
import { RunDetail } from "./pages/RunDetail";

type Route =
  | { page: "reality" }
  | { page: "arena"; task: string }
  | { page: "leaderboard" }
  | { page: "methodology" }
  | { page: "run"; id: string };

function parseLocation(): Route {
  const p = window.location.pathname.replace(/\/+$/, "") || "/";
  if (p === "/arena") return { page: "arena", task: "" };
  if (p === "/leaderboard") return { page: "leaderboard" };
  if (p === "/methodology") return { page: "methodology" };
  if (p.startsWith("/runs/")) {
    return { page: "run", id: decodeURIComponent(p.slice("/runs/".length)) };
  }
  return { page: "reality" };
}

function routePath(r: Route): string {
  switch (r.page) {
    case "reality":
      return "/";
    case "arena":
      return "/arena";
    case "leaderboard":
      return "/leaderboard";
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
        <div className="brand" onClick={() => navigate({ page: "reality" })}>
          <span className="brand-mark">RB</span>
          <span>Realism-Bench</span>
          <span className="brand-ver">v1.0</span>
        </div>
        <nav className="nav">
          <button
            className={`nav-btn ${route.page === "reality" ? "active" : ""}`}
            onClick={() => navigate({ page: "reality" })}
          >
            Reality Test
          </button>
          <button
            className={`nav-btn ${route.page === "arena" ? "active" : ""}`}
            onClick={() => navigate({ page: "arena", task: "" })}
          >
            A/B Arena
          </button>
          <button
            className={`nav-btn ${route.page === "leaderboard" ? "active" : ""}`}
            onClick={() => navigate({ page: "leaderboard" })}
          >
            Leaderboard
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
        {route.page === "reality" && (
          <RealityTest
            onOpenRun={(id) => navigate({ page: "run", id })}
            onOpenArena={() => navigate({ page: "arena", task: "" })}
            onOpenLeaderboard={() => navigate({ page: "leaderboard" })}
            onOpenMethodology={() => navigate({ page: "methodology" })}
          />
        )}
        {route.page === "arena" && (
          <Arena
            initialTask={route.task}
            onOpenRun={(id) => navigate({ page: "run", id })}
            onOpenLeaderboard={() => navigate({ page: "leaderboard" })}
            onOpenReality={() => navigate({ page: "reality" })}
          />
        )}
        {route.page === "leaderboard" && (
          <Leaderboard
            onOpenRun={(id) => navigate({ page: "run", id })}
            onOpenArena={(task) => navigate({ page: "arena", task })}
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
