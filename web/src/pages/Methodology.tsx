export function Methodology() {
  return (
    <div>
      <div className="header-row">
        <div>
          <h1>Realism-Bench v1.0 — Scientific Protocol</h1>
          <p className="subtitle">
            Testing whether an AI coding agent (harness + model + effort) can author pure procedural graphics code indistinguishable from real camera footage.
          </p>
        </div>
        <span className="badge accent">Suite v1.0 · Immutable</span>
      </div>

      <div className="proto-grid">
        <div className="proto-card">
          <h3>1. Zero-Asset Strict Allowlist</h3>
          <p>
            No generative images, downloaded textures, HDRIs, meshes, fonts, audio, or WASM payloads. Every pixel must be synthesized mathematically in code.
          </p>
          <ul>
            <li>Pinned runtime dependency: <span className="mono">three@0.187.0</span> only.</li>
            <li>Explicit ban on asset-embedding addons (<span className="mono">SMAAPass</span>, <span className="mono">SMAANode</span>, <span className="mono">Bayer</span>, <span className="mono">loaders/</span>, <span className="mono">objects/</span>).</li>
            <li>First-party literal budgets: opaque low-compressibility strings ≤ 2 KiB each / 16 KiB total; numeric arrays ≤ 2,048 elems each / 8,192 total.</li>
            <li>Runtime CDP + JS hooks fail on <span className="mono">Image.src</span>, <span className="mono">createImageBitmap</span>, <span className="mono">FontFace</span>, <span className="mono">Canvas2D.fillText</span>, <span className="mono">fetch</span>, <span className="mono">WebAssembly</span>, and non-loopback network requests.</li>
          </ul>
        </div>

        <div className="proto-card">
          <h3>2. Locked Rail + 4-Probe Tile Determinism</h3>
          <p>
            Every scene ships a dense 1-key-per-frame <span className="mono">rail.json</span> so every model renders the exact same camera trajectory, focal length, and framing.
          </p>
          <ul>
            <li><strong>Order-independence:</strong> forward vs reverse checkpoint seeks match within ≤ 1.0/255 max 40×40 tile MAE.</li>
            <li><strong>Reload stability:</strong> fresh page reload matches on the same hidden eval seed.</li>
            <li><strong>Seed sensitivity:</strong> alternate seed changes ≥ 1% of 40×40 tiles by &gt; 2/255.</li>
            <li><strong>Live-vs-seek parity:</strong> live <span className="mono">play()</span> paused at <span className="mono">t*</span> matches <span className="mono">seek(t*)</span> within ≤ 4.0/255 P99 tile MAE.</li>
          </ul>
        </div>

        <div className="proto-card">
          <h3>3. Counterfactual Causality &amp; 3D Proof</h3>
          <p>
            Prevents baked animations, pre-projected billboards, and fake 2D shader backdrops.
          </p>
          <ul>
            <li><strong>Counterfactual intervention:</strong> toggling <span className="mono">openSignE</span> (1 → 0) at <span className="mono">flip_time_s</span> must match pre-flip and produce a measurable post-flip optical response (≥ 2.0/255 tile MAE).</li>
            <li><strong>4-angle off-rail captures:</strong> every checkpoint is also photographed from <span className="mono">left</span>, <span className="mono">right</span>, <span className="mono">high</span>, and <span className="mono">reverse</span> via mandatory <span className="mono">setCamera()</span>, plus automated 2D shift-parallax flagging.</li>
          </ul>
        </div>

        <div className="proto-card">
          <h3>4. Hardware-Fair Capture vs Real-Time Badge</h3>
          <p>
            Slow GPUs or heavy procedural path-tracers still get a clean, artifact-free video for human judging.
          </p>
          <ul>
            <li><strong>Master video (Axis 3):</strong> captured frame-by-frame via deterministic <span className="mono">seek(i / fps)</span> at 1080p into identical BT.709 H.264 (<span className="mono">crf 16</span>, muted).</li>
            <li><strong>Real-Time badge (Axis 2):</strong> measured in a separate uninterrupted wall-clock pass with <span className="mono">--disable-gpu-vsync --disable-frame-rate-limit</span> on verified hardware GPU (voided on SwiftShader/llvmpipe). Never blocks Reality Test entry.</li>
          </ul>
        </div>

        <div className="proto-card">
          <h3>5. Honest Realism Score &amp; Equal-Weight Suite Index (0 – 10,000)</h3>
          <p>
            Each scene is scored out of <strong>10,000 pts</strong> (anchored to <strong>Real Camera Footage = 10,000</strong>), and <strong>All Scenes</strong> averages equally across all 5 v1.0 scenes (20% each · unrun = 0 · best run per scene):
          </p>
          <ul>
            <li><strong>Visual Realism Craft (0 – 3,000 pts):</strong> single-clip 1–5 Realism Ladder (0–2,000 pts) + blind A/B preference Elo (0–1,000 pts; losing never grants free points). Ranks relative CGI craft honestly even at 0% fooling.</li>
            <li><strong>Reality Fooling / Turing Bonus (0 – 3,000 pts):</strong> earned <em>strictly</em> when a human explicitly marks tier <strong>5 · Fooled Me</strong> or checks the separate <em>&ldquo;actually looked real&rdquo;</em> box in A/B Compare (50% fooled = full 3,000 pts).</li>
            <li><strong>Conformance Gate (0 – 2,500 pts):</strong> Zero-Asset, Rail, 4-probe Determinism, Counterfactual causality, Motion, and 4-angle Off-Rail 3D.</li>
            <li><strong>Real-Time Graphics (0 – 1,500 pts):</strong> hardware-verified FPS scaling (0–60 FPS = 1,200 pts) + Real-Time badge bonus (+300 pts; 0 if SwiftShader).</li>
          </ul>
        </div>

        <div className="proto-card">
          <h3>6. Task Time, Cloud Cost &amp; Local Energy Telemetry</h3>
          <p>
            Realism-Bench tracks the full efficiency frontier alongside visual quality — inspired by Artificial Analysis:
          </p>
          <ul>
            <li><strong>Time per Task:</strong> wall-clock duration (<span className="mono">wall_s</span>) from prompt dispatch to completion on every run.</li>
            <li><strong>Cloud API Cost (USD):</strong> extracted from native harness session logs (<span className="mono">claude</span>, <span className="mono">omp</span>, <span className="mono">codex</span>) or transparent token pricing fallback — never fabricated.</li>
            <li><strong>Local Model Energy (Wh &amp; W):</strong> live GPU/rig power integration via <span className="mono">nvidia-smi</span>, Linux RAPL, or remote <span className="mono">--power-cmd</span> plus vLLM <span className="mono">/metrics</span> token deltas and optional electricity cost (<span className="mono">--kwh-rate</span>).</li>
            <li><strong>Immutable Suite v1.0:</strong> Tier R (<span className="mono">r-rain-window</span>, <span className="mono">r-glass-counter</span>, <span className="mono">r-wet-lot</span>) + Tier C (<span className="mono">dusk-regatta</span>, <span className="mono">last-call</span>).</li>
          </ul>
        </div>
      </div>
    </div>
  );
}
