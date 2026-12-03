// Dense camera & physical-control rail sampler (bit-exact with Go internal/eval/rail.go).

function lerp(a, b, u) {
  return a + (b - a) * u;
}

function lerpVec3(a, b, u) {
  return [lerp(a[0], b[0], u), lerp(a[1], b[1], u), lerp(a[2], b[2], u)];
}

export function sampleRail(rail, rawT) {
  const keys = rail.keys || [];
  if (keys.length === 0) {
    throw new Error('rail.json has no keys');
  }
  const dur = typeof rail.duration_s === 'number' ? rail.duration_s : keys[keys.length - 1].t;
  const t = Math.max(0, Math.min(dur, Number.isFinite(rawT) ? rawT : 0));

  if (keys.length === 1 || t <= keys[0].t) {
    return cloneKey(keys[0], t);
  }
  const last = keys[keys.length - 1];
  if (t >= last.t) {
    return cloneKey(last, t);
  }

  // Binary search enclosing interval [keys[lo], keys[lo+1]]
  let lo = 0;
  let hi = keys.length - 1;
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    if (keys[mid].t <= t) lo = mid;
    else hi = mid;
  }
  const a = keys[lo];
  const b = keys[hi];
  const span = b.t - a.t;
  const u = span > 0 ? (t - a.t) / span : 0;

  const controls = {};
  const names = new Set([...Object.keys(a.controls || {}), ...Object.keys(b.controls || {})]);
  for (const name of names) {
    const va = (a.controls && typeof a.controls[name] === 'number') ? a.controls[name] : 0;
    const vb = (b.controls && typeof b.controls[name] === 'number') ? b.controls[name] : va;
    // Step controls (binary switches like openSignE) hold the left keyframe value until b.t
    controls[name] = u >= 1 ? vb : va;
  }

  return {
    t,
    pos: lerpVec3(a.pos, b.pos, u),
    target: lerpVec3(a.target, b.target, u),
    up: a.up ? lerpVec3(a.up, b.up || a.up, u) : (rail.up ? rail.up.slice() : [0, 1, 0]),
    vfov_deg: lerp(a.vfov_deg, b.vfov_deg, u),
    focus_m: lerp(a.focus_m ?? 2.0, b.focus_m ?? 2.0, u),
    f_number: lerp(a.f_number ?? 2.8, b.f_number ?? 2.8, u),
    shutter_deg: lerp(a.shutter_deg ?? 180, b.shutter_deg ?? 180, u),
    exposure_ev: a.exposure_ev != null ? lerp(a.exposure_ev, b.exposure_ev ?? a.exposure_ev, u) : null,
    controls,
  };
}

function cloneKey(k, t) {
  return {
    t,
    pos: k.pos.slice(),
    target: k.target.slice(),
    up: k.up ? k.up.slice() : [0, 1, 0],
    vfov_deg: k.vfov_deg,
    focus_m: k.focus_m ?? 2.0,
    f_number: k.f_number ?? 2.8,
    shutter_deg: k.shutter_deg ?? 180,
    exposure_ev: k.exposure_ev ?? null,
    controls: { ...(k.controls || {}) },
  };
}
