// Default Realism-Bench starter scene (passes every v1.0 gate out of the box).
// Replace the scene geometry, materials, lighting, and shaders below with your procedural implementation.
import * as THREE from 'three';
import railData from '../rail.json';
import { installContract, parseLaunchParams } from './realism/contract.js';
import { mulberry32 } from './realism/prng.js';

const { seed } = parseLaunchParams();
const canvas = document.getElementById('scene');

const renderer = new THREE.WebGLRenderer({
  canvas,
  antialias: true,
  powerPreference: 'high-performance',
  preserveDrawingBuffer: true,
});
renderer.toneMapping = THREE.ACESFilmicToneMapping;
renderer.toneMappingExposure = 1.05;
renderer.outputColorSpace = THREE.SRGBColorSpace;
renderer.shadowMap.enabled = true;
renderer.shadowMap.type = THREE.PCFSoftShadowMap;

const scene = new THREE.Scene();
scene.background = new THREE.Color(0x0c111a);
scene.fog = new THREE.FogExp2(0x0c111a, 0.035);

const camera = new THREE.PerspectiveCamera(42.55, window.innerWidth / window.innerHeight, 0.05, 500);

// Minimal deterministic lit environment so the starter passes all conformance gates on any rail
const rng = mulberry32(seed);
const hemi = new THREE.HemisphereLight(0x6d89b0, 0x161922, 0.7);
scene.add(hemi);

const keyLight = new THREE.DirectionalLight(0xffb56b, 2.2);
keyLight.position.set(4, 8, 5);
keyLight.castShadow = true;
scene.add(keyLight);

const signLight = new THREE.PointLight(0xff2233, 6.0, 18);
scene.add(signLight);

const floor = new THREE.Mesh(
  new THREE.PlaneGeometry(400, 400),
  new THREE.MeshStandardMaterial({ color: 0x1e2430, roughness: 0.45, metalness: 0.3 })
);
floor.rotation.x = -Math.PI / 2;
floor.receiveShadow = true;
scene.add(floor);

// Seed-dependent reference landmarks placed along sampled targets of the active rail
const stations = [];
const numStations = Math.min(4, Math.max(1, Math.ceil((railData.duration_s || 10) / 10)));
const seedOffsets = [];
for (let s = 0; s < numStations; s++) {
  const frac = numStations === 1 ? 0.5 : s / (numStations - 1);
  const kIdx = Math.min(railData.keys.length - 1, Math.floor(frac * (railData.keys.length - 1)));
  const tgt = railData.keys[kIdx].target || [0, 1, 0];
  const group = new THREE.Group();
  group.position.set(tgt[0], 0, tgt[2]);

  const hero = new THREE.Mesh(
    new THREE.TorusKnotGeometry(0.26, 0.075, 84, 18),
    new THREE.MeshStandardMaterial({ color: 0xd8c3a5, roughness: 0.3, metalness: 0.55 })
  );
  hero.position.set(0, Math.max(0.45, tgt[1]), 0);
  hero.castShadow = true;
  group.add(hero);

  const pillars = [];
  for (let i = 0; i < 6; i++) {
    const ang = (i / 6) * Math.PI * 2 + rng() * 0.55;
    const dist = 0.65 + rng() * 0.95;
    const h = 0.45 + rng() * 0.85;
    const mesh = new THREE.Mesh(
      new THREE.CylinderGeometry(0.06, 0.085, h, 16),
      new THREE.MeshStandardMaterial({
        color: new THREE.Color().setHSL(0.55 + rng() * 0.14, 0.35, 0.42),
        roughness: 0.4,
        metalness: 0.25,
      })
    );
    mesh.position.set(Math.cos(ang) * dist, h / 2, Math.sin(ang) * dist);
    group.add(mesh);
    pillars.push(mesh);
    seedOffsets.push(rng() * Math.PI * 2);
  }
  scene.add(group);
  stations.push({ hero, pillars });
}

installContract({
  sceneId: railData.scene || 'starter',
  rail: railData,
  seed,
  camera,
  renderer,
  rendererKind: 'webgl2',
  renderAt({ t, sample }) {
    const ePower = sample.controls && typeof sample.controls.openSignE === 'number'
      ? sample.controls.openSignE
      : 1.0;
    signLight.position.set(sample.target[0] - 0.5, sample.target[1] + 0.65, sample.target[2] + 0.5);
    signLight.intensity = 6.5 * ePower;
    let idx = 0;
    for (const st of stations) {
      st.hero.rotation.y = t * 0.85 + seedOffsets[idx % seedOffsets.length];
      st.hero.rotation.x = Math.sin(t * 0.55) * 0.45;
      for (const p of st.pillars) {
        const off = seedOffsets[idx % seedOffsets.length];
        p.position.y = 0.4 + 0.14 * Math.sin(t * 1.4 + off);
        idx++;
      }
    }
    renderer.render(scene, camera);
  },
});
