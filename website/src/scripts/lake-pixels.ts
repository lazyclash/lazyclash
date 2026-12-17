const inks = new Map<string, number>([['', 0]]);
function ink(color: string): number {
  let value = inks.get(color);
  if (value === undefined) {
    const n = parseInt(color.slice(1), 16);
    // ImageData stores red first. Typed arrays are little-endian on every browser platform.
    value = (0xff000000 | (n & 0xff) << 16 | (n & 0xff00) | n >> 16) >>> 0;
    inks.set(color, value);
  }
  return value;
}

export function raster(rows: string[][]) {
  const pixels = new Uint32Array(rows.length * rows[0].length);
  let i = 0;
  for (const row of rows) for (const color of row) pixels[i++] = ink(color);
  return pixels;
}

// Allocate once per resize. Blend only changed pixels, without resampling
// the grid or applying a blur to the lettering, cat or reflection.
export function pixelLayer(canvas: HTMLCanvasElement) {
  const context = canvas.getContext('2d')!;
  let image: ImageData;
  let pixels: Uint32Array;
  function resize(width: number, height: number) {
    canvas.width = width;
    canvas.height = height;
    image = context.createImageData(width, height);
    pixels = new Uint32Array(image.data.buffer);
  }
  function paint(a: Uint32Array, b = a, fraction = 0) {
    pixels.set(a);
    if (fraction > 0) {
      for (let i = 0; i < pixels.length; i++) {
        if (a[i] === b[i]) continue;
        const offset = i * 4;
        for (let channel = 0; channel < 3; channel++) {
          const from = image.data[offset + channel];
          const to = (b[i] >>> (channel * 8)) & 255;
          image.data[offset + channel] = from + (to - from) * fraction;
        }
      }
    }
    context.putImageData(image, 0, 0);
  }
  return { resize, paint };
}
