import sharp from 'sharp';
import { lake, render } from '../scripts/sleepcat';

// Keep the pixel landscape on the 404 page sharp at an integral scale.
export async function GET() {
  const scene = { width: 120, height: 24, light: false, frame: 0, pet: 0, transition: 0 };
  const rows = [...render(scene), ...lake(scene, 8)].slice(0, 63);
  const rgb = Buffer.from(rows.flat().map(color => color.slice(1)).join(''), 'hex');
  const png = await sharp(rgb, { raw: { width: scene.width, height: rows.length, channels: 3 } })
    .resize(1200, 630, { kernel: 'nearest' })
    .png().toBuffer();
  return new Response(new Uint8Array(png), { headers: { 'Content-Type': 'image/png' } });
}
