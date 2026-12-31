import * as THREE from 'three';

export function canvas2d(width: number, height = width) {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  return canvas.getContext('2d') as CanvasRenderingContext2D;
}

// A white dot fading out from its centre. Each stop is how far out it is, then how solid.
export function glowTexture(size: number, stops: [number, number][]) {
  const ctx = canvas2d(size);
  const half = size / 2;
  const glow = ctx.createRadialGradient(half, half, 0, half, half, half);
  for (const [at, opacity] of stops) glow.addColorStop(at, `rgba(255,255,255,${opacity})`);
  ctx.fillStyle = glow;
  ctx.fillRect(0, 0, size, size);
  return new THREE.CanvasTexture(ctx.canvas);
}

export const softDot = () => glowTexture(32, [[0, 1], [0.5, 0.8], [1, 0]]);
