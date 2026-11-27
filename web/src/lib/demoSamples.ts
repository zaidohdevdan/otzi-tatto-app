import { StencilMode } from './types';

export type StudioDemoSampleId =
  'lion-realism' | 'rose-dagger' | 'mandala-dotwork';

export interface StudioDemoSample {
  id: StudioDemoSampleId;
  title: string;
  subtitle: string;
  badge: string;
  recommendedMode: StencilMode;
  filename: string;
}

export const STUDIO_DEMO_SAMPLES: StudioDemoSample[] = [
  {
    id: 'lion-realism',
    title: 'Leão P&B',
    subtitle: 'Luz, sombra e textura',
    badge: 'Realismo P&B',
    recommendedMode: 'bw_realism',
    filename: 'exemplo-leao-realismo.png',
  },
  {
    id: 'rose-dagger',
    title: 'Rosa & Adaga',
    subtitle: 'Contraste flash colorido',
    badge: 'Colorido',
    recommendedMode: 'color_realism',
    filename: 'exemplo-rosa-adaga.png',
  },
  {
    id: 'mandala-dotwork',
    title: 'Mandala Fine',
    subtitle: 'Traço fino e simetria',
    badge: 'Dotwork',
    recommendedMode: 'dotwork',
    filename: 'exemplo-mandala-dotwork.png',
  },
];

// Minimal valid 1x1 white PNG bytes used only when Canvas 2D is unavailable (e.g., unit test jsdom).
const FALLBACK_1X1_PNG = new Uint8Array([
  0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49,
  0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x02,
  0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44,
  0x41, 0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00, 0x00, 0x03, 0x01, 0x01,
  0x00, 0x18, 0xdd, 0x8d, 0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44,
  0xae, 0x42, 0x60, 0x82,
]);

function drawLionSample(ctx: CanvasRenderingContext2D, w: number, h: number) {
  const bg = ctx.createRadialGradient(
    w * 0.5,
    h * 0.44,
    w * 0.08,
    w * 0.5,
    h * 0.5,
    w * 0.65
  );
  bg.addColorStop(0, '#f3efe9');
  bg.addColorStop(1, '#d8d2c8');
  ctx.fillStyle = bg;
  ctx.fillRect(0, 0, w, h);

  const cx = w / 2;
  const cy = h / 2 + 12;

  // Textured radial mane locks
  for (let i = 0; i < 36; i++) {
    const angle = (i / 36) * Math.PI * 2;
    const outerR = i % 2 === 0 ? 245 : 218;
    const innerR = 128;
    ctx.save();
    ctx.translate(cx, cy);
    ctx.rotate(angle);
    const grad = ctx.createLinearGradient(innerR, 0, outerR, 0);
    grad.addColorStop(0, '#181512');
    grad.addColorStop(0.55, '#423b34');
    grad.addColorStop(1, '#8c8174');
    ctx.fillStyle = grad;
    ctx.beginPath();
    ctx.moveTo(innerR, -16);
    ctx.quadraticCurveTo(outerR * 0.88, -6, outerR, 0);
    ctx.quadraticCurveTo(outerR * 0.88, 6, innerR, 16);
    ctx.closePath();
    ctx.fill();
    ctx.restore();
  }

  // Sculpted face planes
  const headGrad = ctx.createRadialGradient(cx - 26, cy - 44, 24, cx, cy, 158);
  headGrad.addColorStop(0, '#f4ede4');
  headGrad.addColorStop(0.55, '#aba093');
  headGrad.addColorStop(1, '#2c2621');
  ctx.fillStyle = headGrad;
  ctx.beginPath();
  ctx.ellipse(cx, cy, 134, 150, 0, 0, Math.PI * 2);
  ctx.fill();

  // Ears
  for (const dir of [-1, 1]) {
    ctx.fillStyle = '#332c26';
    ctx.beginPath();
    ctx.ellipse(cx + dir * 102, cy - 110, 34, 42, dir * 0.35, 0, Math.PI * 2);
    ctx.fill();
    ctx.fillStyle = '#c4b8aa';
    ctx.beginPath();
    ctx.ellipse(cx + dir * 100, cy - 106, 18, 22, dir * 0.35, 0, Math.PI * 2);
    ctx.fill();
  }

  // Brow & cheekbones shadow
  ctx.strokeStyle = '#1b1714';
  ctx.lineWidth = 7;
  ctx.lineCap = 'round';
  for (const dir of [-1, 1]) {
    ctx.beginPath();
    ctx.moveTo(cx + dir * 16, cy - 28);
    ctx.quadraticCurveTo(cx + dir * 52, cy - 52, cx + dir * 88, cy - 24);
    ctx.stroke();

    // Eyes
    ctx.fillStyle = '#14110f';
    ctx.beginPath();
    ctx.ellipse(cx + dir * 48, cy - 16, 20, 12, dir * -0.1, 0, Math.PI * 2);
    ctx.fill();

    ctx.fillStyle = '#dfd3be';
    ctx.beginPath();
    ctx.arc(cx + dir * 48, cy - 16, 9, 0, Math.PI * 2);
    ctx.fill();

    ctx.fillStyle = '#090807';
    ctx.beginPath();
    ctx.arc(cx + dir * 48, cy - 16, 4.5, 0, Math.PI * 2);
    ctx.fill();

    ctx.fillStyle = '#ffffff';
    ctx.beginPath();
    ctx.arc(cx + dir * 45, cy - 19, 2.5, 0, Math.PI * 2);
    ctx.fill();
  }

  // Muzzle & nose
  const muzzleGrad = ctx.createLinearGradient(cx, cy + 12, cx, cy + 108);
  muzzleGrad.addColorStop(0, '#eee6dc');
  muzzleGrad.addColorStop(1, '#7a6f64');
  ctx.fillStyle = muzzleGrad;
  ctx.beginPath();
  ctx.ellipse(cx, cy + 56, 62, 52, 0, 0, Math.PI * 2);
  ctx.fill();

  ctx.fillStyle = '#171311';
  ctx.beginPath();
  ctx.moveTo(cx - 34, cy + 28);
  ctx.quadraticCurveTo(cx, cy + 16, cx + 34, cy + 28);
  ctx.lineTo(cx, cy + 58);
  ctx.closePath();
  ctx.fill();

  // Chin & mouth split
  ctx.strokeStyle = '#171311';
  ctx.lineWidth = 5;
  ctx.beginPath();
  ctx.moveTo(cx, cy + 58);
  ctx.lineTo(cx, cy + 82);
  ctx.quadraticCurveTo(cx - 24, cy + 98, cx - 44, cy + 84);
  ctx.moveTo(cx, cy + 82);
  ctx.quadraticCurveTo(cx + 24, cy + 98, cx + 44, cy + 84);
  ctx.stroke();

  // Subtle fur whisker lines
  ctx.lineWidth = 2.2;
  ctx.strokeStyle = 'rgba(25,20,18,0.65)';
  for (const dir of [-1, 1]) {
    for (let j = -1; j <= 1; j++) {
      ctx.beginPath();
      ctx.moveTo(cx + dir * 36, cy + 52 + j * 10);
      ctx.quadraticCurveTo(
        cx + dir * 92,
        cy + 58 + j * 14,
        cx + dir * 138,
        cy + 70 + j * 18
      );
      ctx.stroke();
    }
  }
}

function drawRoseDaggerSample(
  ctx: CanvasRenderingContext2D,
  w: number,
  h: number
) {
  ctx.fillStyle = '#fbf7f0';
  ctx.fillRect(0, 0, w, h);

  const cx = w / 2;
  const cy = h / 2;

  // Steel dagger blade (tilted)
  ctx.save();
  ctx.translate(cx, cy);
  ctx.rotate(-0.28);

  // Blade shadow & specular facet
  ctx.beginPath();
  ctx.moveTo(-22, -40);
  ctx.lineTo(0, -255);
  ctx.lineTo(22, -40);
  ctx.closePath();
  const leftBlade = ctx.createLinearGradient(-22, 0, 0, 0);
  leftBlade.addColorStop(0, '#475569');
  leftBlade.addColorStop(1, '#e2e8f0');
  ctx.fillStyle = leftBlade;
  ctx.fill();

  ctx.beginPath();
  ctx.moveTo(0, -255);
  ctx.lineTo(22, -40);
  ctx.lineTo(0, -40);
  ctx.closePath();
  ctx.fillStyle = '#94a3b8';
  ctx.fill();

  ctx.strokeStyle = '#111827';
  ctx.lineWidth = 6;
  ctx.beginPath();
  ctx.moveTo(-22, -40);
  ctx.lineTo(0, -255);
  ctx.lineTo(22, -40);
  ctx.moveTo(0, -245);
  ctx.lineTo(0, -40);
  ctx.stroke();

  // Lower blade tip
  ctx.beginPath();
  ctx.moveTo(-19, 85);
  ctx.lineTo(0, 245);
  ctx.lineTo(19, 85);
  ctx.closePath();
  ctx.fillStyle = '#cbd5e1';
  ctx.fill();
  ctx.stroke();

  // Ornate gold crossguard + hilt
  ctx.fillStyle = '#d97706';
  ctx.strokeStyle = '#111827';
  ctx.lineWidth = 6;
  ctx.beginPath();
  ctx.roundRect(-72, -162, 144, 22, 11);
  ctx.fill();
  ctx.stroke();

  ctx.fillStyle = '#78350f';
  ctx.beginPath();
  ctx.roundRect(-14, -238, 28, 76, 8);
  ctx.fill();
  ctx.stroke();

  ctx.fillStyle = '#f59e0b';
  ctx.beginPath();
  ctx.arc(0, -248, 20, 0, Math.PI * 2);
  ctx.fill();
  ctx.stroke();
  ctx.restore();

  // Emerald leaves
  const leaves = [
    { x: cx - 108, y: cy - 35, rot: -0.6 },
    { x: cx + 112, y: cy - 25, rot: 0.65 },
    { x: cx - 95, y: cy + 82, rot: -1.1 },
    { x: cx + 102, y: cy + 78, rot: 1.05 },
  ];
  for (const leaf of leaves) {
    ctx.save();
    ctx.translate(leaf.x, leaf.y);
    ctx.rotate(leaf.rot);
    const lGrad = ctx.createLinearGradient(-40, 0, 40, 0);
    lGrad.addColorStop(0, '#065f46');
    lGrad.addColorStop(0.55, '#10b981');
    lGrad.addColorStop(1, '#064e3b');
    ctx.fillStyle = lGrad;
    ctx.strokeStyle = '#0f172a';
    ctx.lineWidth = 5;
    ctx.beginPath();
    ctx.moveTo(-58, 0);
    ctx.quadraticCurveTo(0, -34, 58, 0);
    ctx.quadraticCurveTo(0, 34, -58, 0);
    ctx.fill();
    ctx.stroke();
    ctx.beginPath();
    ctx.moveTo(-46, 0);
    ctx.lineTo(44, 0);
    ctx.stroke();
    ctx.restore();
  }

  // Layered crimson tattoo rose
  const petalRings = [
    { r: 108, count: 6, fill: '#991b1b', highlight: '#ef4444' },
    { r: 76, count: 5, fill: '#b91c1c', highlight: '#f87171' },
    { r: 44, count: 4, fill: '#dc2626', highlight: '#fca5a5' },
  ];

  for (const ring of petalRings) {
    for (let i = 0; i < ring.count; i++) {
      const a = (i / ring.count) * Math.PI * 2 + ring.r * 0.02;
      const px = cx + Math.cos(a) * (ring.r * 0.42);
      const py = cy + 16 + Math.sin(a) * (ring.r * 0.38);
      const pGrad = ctx.createRadialGradient(
        px - 10,
        py - 12,
        6,
        px,
        py,
        ring.r * 0.68
      );
      pGrad.addColorStop(0, ring.highlight);
      pGrad.addColorStop(0.6, ring.fill);
      pGrad.addColorStop(1, '#450a0a');
      ctx.fillStyle = pGrad;
      ctx.strokeStyle = '#111827';
      ctx.lineWidth = 5.5;
      ctx.beginPath();
      ctx.arc(px, py, ring.r * 0.56, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();
    }
  }

  // Inner spiral bud
  ctx.strokeStyle = '#111827';
  ctx.lineWidth = 5;
  ctx.beginPath();
  ctx.arc(cx, cy + 16, 18, 0, Math.PI * 1.65);
  ctx.stroke();
}

function drawMandalaSample(
  ctx: CanvasRenderingContext2D,
  w: number,
  h: number
) {
  ctx.fillStyle = '#fcfaf6';
  ctx.fillRect(0, 0, w, h);

  const cx = w / 2;
  const cy = h / 2;
  ctx.strokeStyle = '#141215';
  ctx.fillStyle = '#141215';

  // Concentric geometric rings
  for (const r of [64, 118, 178, 224, 248]) {
    ctx.lineWidth = r === 178 || r === 248 ? 3.5 : 2;
    ctx.beginPath();
    ctx.arc(cx, cy, r, 0, Math.PI * 2);
    ctx.stroke();
  }

  // 12-fold ornamental petals
  const petals = 12;
  for (let i = 0; i < petals; i++) {
    const angle = (i / petals) * Math.PI * 2;
    ctx.save();
    ctx.translate(cx, cy);
    ctx.rotate(angle);

    // Inner lotus petal
    ctx.lineWidth = 3;
    ctx.beginPath();
    ctx.moveTo(0, -64);
    ctx.quadraticCurveTo(28, -94, 0, -118);
    ctx.quadraticCurveTo(-28, -94, 0, -64);
    ctx.stroke();

    // Outer pointed petal
    ctx.lineWidth = 3.2;
    ctx.beginPath();
    ctx.moveTo(0, -118);
    ctx.quadraticCurveTo(38, -152, 0, -184);
    ctx.quadraticCurveTo(-38, -152, 0, -118);
    ctx.stroke();

    // Dotted stipple spine inside petal
    for (let d = 132; d <= 170; d += 9) {
      ctx.beginPath();
      ctx.arc(0, -d, 2.2, 0, Math.PI * 2);
      ctx.fill();
    }

    // Diamond fineline tip
    ctx.lineWidth = 2.4;
    ctx.beginPath();
    ctx.moveTo(0, -184);
    ctx.lineTo(18, -210);
    ctx.lineTo(0, -242);
    ctx.lineTo(-18, -210);
    ctx.closePath();
    ctx.stroke();

    // Outer ornament dots
    ctx.beginPath();
    ctx.arc(0, -258, 3.2, 0, Math.PI * 2);
    ctx.fill();

    ctx.restore();
  }

  // Center rosette + dot halo
  for (let i = 0; i < 24; i++) {
    const a = (i / 24) * Math.PI * 2;
    ctx.beginPath();
    ctx.arc(cx + Math.cos(a) * 46, cy + Math.sin(a) * 46, 2.5, 0, Math.PI * 2);
    ctx.fill();
    ctx.beginPath();
    ctx.arc(
      cx + Math.cos(a) * 198,
      cy + Math.sin(a) * 198,
      2.2,
      0,
      Math.PI * 2
    );
    ctx.fill();
  }
  ctx.beginPath();
  ctx.arc(cx, cy, 18, 0, Math.PI * 2);
  ctx.lineWidth = 3;
  ctx.stroke();
  ctx.beginPath();
  ctx.arc(cx, cy, 5.5, 0, Math.PI * 2);
  ctx.fill();
}

export async function buildSampleFile(
  sampleId: StudioDemoSampleId
): Promise<File> {
  const meta =
    STUDIO_DEMO_SAMPLES.find((s) => s.id === sampleId) ??
    STUDIO_DEMO_SAMPLES[0];

  const canvas = document.createElement('canvas');
  canvas.width = 640;
  canvas.height = 640;

  let ctx: CanvasRenderingContext2D | null;
  try {
    ctx = canvas.getContext('2d');
  } catch {
    ctx = null;
  }

  if (!ctx) {
    return new File([FALLBACK_1X1_PNG], meta.filename, { type: 'image/png' });
  }

  if (sampleId === 'lion-realism') {
    drawLionSample(ctx, 640, 640);
  } else if (sampleId === 'rose-dagger') {
    drawRoseDaggerSample(ctx, 640, 640);
  } else {
    drawMandalaSample(ctx, 640, 640);
  }

  const blob = await new Promise<Blob | null>((resolve) =>
    canvas.toBlob((result) => resolve(result), 'image/png')
  );
  return new File([blob ?? FALLBACK_1X1_PNG], meta.filename, {
    type: 'image/png',
  });
}
