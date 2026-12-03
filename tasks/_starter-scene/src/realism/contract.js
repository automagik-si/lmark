// Realism-Bench v1.0 window.realismBench contract adapter.
import * as THREE from 'three';
import { sampleRail } from './rail.js';

export function parseLaunchParams() {
  const params = new URLSearchParams(window.location.search);
  const bench = params.get('bench') === '1' || params.get('bench') === 'true';
  const rawSeed = params.get('seed');
  const seed = rawSeed !== null ? (parseInt(rawSeed, 10) >>> 0) : 42;
  return { bench, seed };
}

export function installContract({
  sceneId,
  rail,
  seed,
  camera,
  renderer,
  rendererKind = 'webgl2',
  renderAt,
}) {
  const durationS = rail.duration_s;
  const fps = rail.fps || 30;

  let mode = 'rail';
  let playing = true;
  let currentTimeS = 0;
  let lastWallMs = performance.now();
  let controlOverrides = null;
  let camPos = rail.keys[0].pos.slice();
  let camTarget = rail.keys[0].target.slice();
  let camUp = (rail.up || [0, 1, 0]).slice();
  let camVFov = rail.keys[0].vfov_deg;

  // Free-cam interactive keyboard/pointer state (SPACE toggles rail <-> freecam)
  const keys = new Set();
  let dragging = false;
  let lastX = 0;
  let lastY = 0;
  let yaw = 0;
  let pitch = 0;

  function syncFreeAngles() {
    const dx = camTarget[0] - camPos[0];
    const dy = camTarget[1] - camPos[1];
    const dz = camTarget[2] - camPos[2];
    const horiz = Math.hypot(dx, dz) || 1e-6;
    yaw = Math.atan2(dx, -dz);
    pitch = Math.atan2(dy, horiz);
  }

  function applyCameraPose(pos, target, up, vfovDeg) {
    camPos = pos.slice();
    camTarget = target.slice();
    camUp = up.slice();
    camVFov = vfovDeg;
    camera.fov = vfovDeg;
    camera.up.set(up[0], up[1], up[2]);
    camera.position.set(pos[0], pos[1], pos[2]);
    camera.lookAt(target[0], target[1], target[2]);
    camera.updateProjectionMatrix();
    camera.updateMatrixWorld(true);
  }

  function presentFrame(t, overrides) {
    const clampedT = Math.max(0, Math.min(durationS, t));
    currentTimeS = clampedT;
    const sample = sampleRail(rail, clampedT);
    if (overrides && overrides.controls) {
      sample.controls = { ...sample.controls, ...overrides.controls };
    }
    if (mode === 'rail') {
      applyCameraPose(sample.pos, sample.target, sample.up, sample.vfov_deg);
    }
    const frameIndex = Math.round(clampedT * fps);
    renderAt({
      t: clampedT,
      frame: frameIndex,
      seed,
      sample,
      mode,
    });
  }

  function flushPresentation() {
    return new Promise((resolve) => {
      try {
        const gl = renderer && renderer.getContext ? renderer.getContext() : null;
        if (gl && typeof gl.finish === 'function') gl.finish();
      } catch {
        // WebGPU or context without finish()
      }
      requestAnimationFrame(() => resolve());
    });
  }

  function updateFreeCam(dt) {
    const speed = 2.5 * dt;
    const fwdX = Math.sin(yaw) * Math.cos(pitch);
    const fwdY = Math.sin(pitch);
    const fwdZ = -Math.cos(yaw) * Math.cos(pitch);
    const rightX = Math.cos(yaw);
    const rightZ = Math.sin(yaw);

    if (keys.has('KeyW')) { camPos[0] += fwdX * speed; camPos[1] += fwdY * speed; camPos[2] += fwdZ * speed; }
    if (keys.has('KeyS')) { camPos[0] -= fwdX * speed; camPos[1] -= fwdY * speed; camPos[2] -= fwdZ * speed; }
    if (keys.has('KeyD')) { camPos[0] += rightX * speed; camPos[2] += rightZ * speed; }
    if (keys.has('KeyA')) { camPos[0] -= rightX * speed; camPos[2] -= rightZ * speed; }
    if (keys.has('KeyE')) { camPos[1] += speed; }
    if (keys.has('KeyQ')) { camPos[1] -= speed; }

    camTarget = [camPos[0] + fwdX * 5, camPos[1] + fwdY * 5, camPos[2] + fwdZ * 5];
    applyCameraPose(camPos, camTarget, [0, 1, 0], camVFov);
  }

  window.addEventListener('keydown', (e) => {
    if (e.code === 'Space') {
      e.preventDefault();
      api.setMode(mode === 'rail' ? 'freecam' : 'rail');
      return;
    }
    keys.add(e.code);
  });
  window.addEventListener('keyup', (e) => keys.delete(e.code));
  window.addEventListener('pointerdown', (e) => {
    if (mode !== 'freecam') return;
    dragging = true;
    lastX = e.clientX;
    lastY = e.clientY;
  });
  window.addEventListener('pointerup', () => { dragging = false; });
  window.addEventListener('pointermove', (e) => {
    if (!dragging || mode !== 'freecam') return;
    const dx = e.clientX - lastX;
    const dy = e.clientY - lastY;
    lastX = e.clientX;
    lastY = e.clientY;
    yaw += dx * 0.004;
    pitch = Math.max(-1.45, Math.min(1.45, pitch - dy * 0.004));
  });

  function onResize() {
    const w = Math.max(1, window.innerWidth);
    const h = Math.max(1, window.innerHeight);
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
    renderer.setSize(w, h, false);
    camera.aspect = w / h;
    camera.updateProjectionMatrix();
    presentFrame(currentTimeS, controlOverrides);
  }
  window.addEventListener('resize', onResize);

  const api = {
    async seek(tSeconds, opts) {
      playing = false;
      controlOverrides = opts && opts.controls ? { controls: { ...opts.controls } } : null;
      presentFrame(tSeconds, controlOverrides);
      await flushPresentation();
    },

    play(fromSeconds) {
      if (typeof fromSeconds === 'number' && Number.isFinite(fromSeconds)) {
        currentTimeS = Math.max(0, Math.min(durationS, fromSeconds));
      }
      controlOverrides = null;
      playing = true;
      lastWallMs = performance.now();
    },

    pause() {
      playing = false;
    },

    setMode(nextMode) {
      if (nextMode !== 'rail' && nextMode !== 'freecam') {
        throw new Error(`Invalid mode: ${nextMode}`);
      }
      mode = nextMode;
      if (mode === 'freecam') {
        syncFreeAngles();
      }
    },

    async setCamera(pos, target, vfovDeg) {
      mode = 'freecam';
      playing = false;
      applyCameraPose(pos, target, [0, 1, 0], typeof vfovDeg === 'number' ? vfovDeg : camVFov);
      presentFrame(currentTimeS, controlOverrides);
      await flushPresentation();
    },

    getCamera() {
      return {
        pos: camPos.slice(),
        target: camTarget.slice(),
        up: camUp.slice(),
        vfovDeg: camVFov,
      };
    },

    info() {
      return {
        contract: '1.0',
        suite: '1.0',
        scene: sceneId,
        durationS,
        timeS: currentTimeS,
        mode,
        playing,
        renderer: rendererKind,
        threeRevision: THREE.REVISION,
        seed,
      };
    },
  };

  window.realismBench = api;
  window.lmark = api; // Legacy alias for compatibility

  function loop(nowMs) {
    const dt = Math.min(0.1, Math.max(0, (nowMs - lastWallMs) / 1000));
    lastWallMs = nowMs;
    if (mode === 'freecam') {
      updateFreeCam(dt);
      presentFrame(currentTimeS, controlOverrides);
    } else if (playing) {
      const nextT = Math.min(durationS, currentTimeS + dt);
      presentFrame(nextT, controlOverrides);
      if (nextT >= durationS) {
        playing = false;
      }
    }
    requestAnimationFrame(loop);
  }

  onResize();
  lastWallMs = performance.now();
  requestAnimationFrame(loop);
  return api;
}
