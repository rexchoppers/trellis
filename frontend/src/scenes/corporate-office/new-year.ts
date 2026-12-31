import * as THREE from 'three';
import { flakeTexture } from './christmas';
import { reducedMotion } from './figure';
import { setDaylight } from './lighting';

export const NIGHT_SKY = '#070b1c';
const NIGHT = 0.18;
const SHELLS = 14;
const SPARKS = 80;
const TRAIL = 4;
const ROCKET = 6;
const RISE = 1.3;
const LAUNCH_DROP = 70;
const DRAG = 2.2;
const STARS = 1200;
const ROCKET_COLOUR = new THREE.Color(0xffc37a);
const COLOURS = [0xffd27a, 0xff4a5a, 0x5dff9a, 0x6aa8ff, 0xff6ad5, 0xfff4e0, 0x5ff0ff].map((hex) => new THREE.Color(hex));
const KINDS = [
  { life: 2.6, speed: 55, gravity: 2.5, ring: false },
  { life: 2.4, speed: 48, gravity: 2, ring: true },
  { life: 3.8, speed: 40, gravity: 5, ring: false },
];

// The same shell slot gives the same answer for the same round, so a burst needs no state between frames.
const chance = (shell: number, round: number, salt: number) => {
  const v = Math.sin(shell * 127.1 + round * 311.7 + salt * 74.7) * 43758.5453;
  return v - Math.floor(v);
};

function starField(texture: THREE.Texture) {
  const positions = new Float32Array(STARS * 3);
  const point = new THREE.Vector3();
  for (let i = 0; i < STARS; i++) {
    point.randomDirection();
    point.y = Math.abs(point.y) + 0.05;
    point.normalize().multiplyScalar(520);
    point.toArray(positions, i * 3);
  }
  const geometry = new THREE.BufferGeometry();
  geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3));
  const material = new THREE.PointsMaterial({ color: 0xdfe8ff, size: 2, sizeAttenuation: false, map: texture, transparent: true, opacity: 0.85, depthWrite: false, fog: false });
  return new THREE.Points(geometry, material);
}

// Fireworks over the city round the tower, under a night sky. Each burst lights the skyline for a moment.
export function fireworksSky(scene: THREE.Scene) {
  const group = new THREE.Group();
  scene.add(group);
  const texture = flakeTexture();
  const calm = reducedMotion();
  const centre = new THREE.Vector3();

  const stars = starField(texture);
  group.add(stars);

  const count = SHELLS * (ROCKET + SPARKS * TRAIL);
  const positions = new Float32Array(count * 3);
  const colours = new Float32Array(count * 3);
  const geometry = new THREE.BufferGeometry();
  geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3));
  geometry.setAttribute('color', new THREE.BufferAttribute(colours, 3));
  const material = new THREE.PointsMaterial({ size: 1.6, map: texture, vertexColors: true, transparent: true, blending: THREE.AdditiveBlending, depthWrite: false, fog: false });
  const points = new THREE.Points(geometry, material);
  points.frustumCulled = false;
  group.add(points);

  const directions = Array.from({ length: SPARKS }, () => new THREE.Vector3().randomDirection());
  const seeds = directions.map(() => Math.random());
  setDaylight(NIGHT);

  return {
    fit: (plan: { x0: number; z0: number; x1: number; z1: number }) => {
      centre.set((plan.x0 + plan.x1) / 2, 0, (plan.z0 + plan.z1) / 2);
      stars.position.copy(centre);
    },
    update: (now: number) => {
      const t = calm ? 3 : now / 1000;
      let flash = 0;
      let at = 0;
      // Additive, so a spark with no glow is not drawn at all.
      const put = (x: number, y: number, z: number, colour: THREE.Color, glow: number) => {
        positions[at * 3] = x;
        positions[at * 3 + 1] = y;
        positions[at * 3 + 2] = z;
        colours[at * 3] = colour.r * glow;
        colours[at * 3 + 1] = colour.g * glow;
        colours[at * 3 + 2] = colour.b * glow;
        at++;
      };

      for (let shell = 0; shell < SHELLS; shell++) {
        const period = 5.5 + 4 * chance(shell, 0, 0);
        const sinceFirst = t + period * chance(shell, 0, 1);
        const round = Math.floor(sinceFirst / period);
        const age = sinceFirst - round * period;
        const angle = chance(shell, round, 2) * Math.PI * 2;
        const reach = 110 + 120 * chance(shell, round, 3);
        const x = centre.x + Math.cos(angle) * reach;
        const z = centre.z + Math.sin(angle) * reach;
        const top = 8 + 50 * chance(shell, round, 4);
        const kind = KINDS[Math.floor(chance(shell, round, 5) * KINDS.length)];
        const colour = COLOURS[Math.floor(chance(shell, round, 6) * COLOURS.length)];
        const second = chance(shell, round, 7) < 0.3 ? COLOURS[Math.floor(chance(shell, round, 8) * COLOURS.length)] : colour;

        for (let i = 0; i < ROCKET; i++) {
          const k = (age - i * 0.04) / RISE;
          put(x, top - LAUNCH_DROP * (1 - k) ** 2, z, ROCKET_COLOUR, k > 0 && k < 1 ? 1 - i / ROCKET : 0);
        }

        const burst = age - RISE;
        if (burst > 0) flash += Math.exp(-burst * 6);
        for (let spark = 0; spark < SPARKS; spark++) {
          const turn = (spark / SPARKS) * Math.PI * 2;
          const direction = directions[spark];
          // A ring stands upright and faces the tower.
          const dx = kind.ring ? -Math.sin(angle) * Math.cos(turn) : direction.x;
          const dy = kind.ring ? Math.sin(turn) : direction.y;
          const dz = kind.ring ? Math.cos(angle) * Math.cos(turn) : direction.z;
          const speed = kind.speed * (kind.ring ? 1 : 0.8 + 0.4 * seeds[spark]);
          for (let tail = 0; tail < TRAIL; tail++) {
            const since = burst - tail * 0.05;
            if (since <= 0 || since >= kind.life) {
              put(x, top, z, colour, 0);
              continue;
            }
            const travel = (speed * (1 - Math.exp(-DRAG * since))) / DRAG;
            const fade = (1 - since / kind.life) ** 1.5 * (1 - (0.7 * tail) / TRAIL);
            const twinkle = since > kind.life * 0.6 ? 0.5 + 0.5 * Math.sin(since * 40 + spark) : 1;
            put(x + dx * travel, top + dy * travel - kind.gravity * since * since, z + dz * travel, spark % 2 ? second : colour, fade * twinkle);
          }
        }
      }
      geometry.attributes.position.needsUpdate = true;
      geometry.attributes.color.needsUpdate = true;
      setDaylight(NIGHT + 0.12 * Math.min(flash, 2));
    },
    dispose: () => {
      scene.remove(group);
      for (const layer of [points, stars]) {
        layer.geometry.dispose();
        layer.material.dispose();
      }
      texture.dispose();
      setDaylight(1);
    },
  };
}
