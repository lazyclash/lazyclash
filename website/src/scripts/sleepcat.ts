// A TypeScript port of the stacked About landscape in internal/tui/internal/sleepcat.
// Stencils, palettes and geometry follow cat.go, sky.go, about.go, wordmark.go and
// lake.go. Only the tall, true-colour About phase is ported: more than 18 terminal
// rows, no transfer chart and no indexed palette. That always leaves room for the
// full-size cat. Integer arithmetic truncates as it does in Go.

const { min, max, abs } = Math;
const div = (a: number, b: number) => Math.trunc(a / b);

/** Rows of CSS colours. The lake leaves rows it never samples undefined. */
export type Pixels = (string[] | undefined)[];

export interface Options {
  /** Pixels across. One terminal cell is one pixel wide. */
  width: number;
  /** Terminal rows. Each row holds two pixels. */
  height: number;
  /** Daytime, or the destination during a transition. */
  light: boolean;
  frame: number;
  /** 1..8 briefly turns the eyelids up. */
  pet: number;
  /** 1..9 approaches `light`, zero is the final scene. */
  transition: number;
}

/** The panorama needs a tall sky, and the lettering needs 56 pixels above the cat. */
export const valid = (o: Options) => o.width >= 56 && o.height > 18;

const fur = [
  '............43..........................',
  '...........4433.........55..............',
  '...........4433........455..............',
  '..........444333......4455..............',
  '.........444445577...34455.....5555.....',
  '........4445666777766444554....666554...',
  '........4445566666665544554....5556554..',
  '.......43444555666555544454....4445554..',
  '......3333444455555544433342.....345544.',
  '.....3233334444444444433333201....34554.',
  '.....32233333444444433333223022....3454.',
  '.....222333333333333333332231222...3443.',
  '.....2222333333333333333222223321..3443.',
  '.....3322133333333333332222223322133433.',
  '..666654431233333333221122222433213443..',
  '.5566554433022332345655421112433213332..',
  '4445544433312213566555443301243321222...',
  '334444333332113444444433330224332112....',
  '3333333323311233333333323112233221......',
  '.333333212100233333333311122233211......',
];

const blue = ['#081c41', '#0a2350', '#0c2b60', '#10336d', '#153e80', '#174a92', '#1c58a6', '#2268ba'];

type Font = Record<string, string[]>;

const title: Font = {
  l: ['110', '110', '110', '110', '110', '110', '110', '011'],
  a: ['', '', '011110', '000011', '011111', '110011', '110011', '011111'],
  z: ['1111111', '1111111', '0000110', '0001100', '0011000', '0110000', '1100000', '1111111', '1111111'],
  y: ['', '', '110011', '110011', '110011', '110011', '011111', '000011', '000011', '011110'],
  c: ['', '', '011110', '110011', '110000', '110000', '110011', '011110'],
  s: ['', '', '011111', '110000', '111100', '000111', '000011', '111110'],
  h: ['110000', '110000', '111110', '110011', '110011', '110011', '110011', '110011'],
};

const regular: Font = {
  l: ['10', '10', '10', '10', '10', '10', '10', '01'],
  a: ['', '', '0111', '00001', '01111', '10001', '10001', '01111'],
  z: title.z,
  y: ['', '', '10001', '10001', '10001', '10001', '10001', '01111', '00001', '01110'],
  c: ['', '', '01111', '10000', '10000', '10000', '10000', '01111'],
  s: ['', '', '0111', '1000', '0110', '0001', '0001', '1110'],
  h: ['10000', '10000', '10110', '11001', '10001', '10001', '10001', '10001'],
};

const medium: Font = {
  l: ['10', '10', '10', '10', '10', '10', '01'],
  a: ['', '', '1110', '0001', '0111', '1001', '0111'],
  z: ['11111', '11111', '00011', '00110', '01100', '11000', '11111', '11111'],
  y: ['', '', '1001', '1001', '1001', '1001', '0111', '0001', '1110'],
  c: ['', '', '0111', '1000', '1000', '1000', '0111'],
  s: ['', '', '0111', '1000', '0110', '0001', '1110'],
  h: ['1000', '1000', '1110', '1001', '1001', '1001', '1001'],
};

const smallZ = ['11111', '00010', '00100', '01000', '11111'];
const tinyZ = ['1111', '0010', '0100', '1111'];

// Dusk is shared by both directions of the transition.
const skyRamps = [
  ['#080e2f', '#0c1641', '#111f55', '#172962', '#203676', '#30488f', '#5059a8', '#8f79bb'],
  ['#12103b', '#1b1b51', '#242362', '#2e2c72', '#393980', '#4c469a', '#735bab', '#ab78b5'],
  ['#24154c', '#321d65', '#432674', '#4c3683', '#604594', '#7c569d', '#a9639b', '#dc82a0'],
  ['#432268', '#532b7a', '#683a89', '#794799', '#985998', '#bd6997', '#d97d90', '#ff9887'],
  ['#5d367b', '#70418b', '#854891', '#9b5497', '#c36b90', '#e68184', '#fa967c', '#ffb079'],
  ['#77589e', '#905ea0', '#b46795', '#d67487', '#fa8c78', '#ffa16f', '#ffbc7a', '#ffda97'],
  ['#9584cb', '#af84bd', '#ca8ea8', '#f39b96', '#ffad86', '#ffbc87', '#ffd392', '#ffe5ad'],
  ['#a29fdf', '#b6a1db', '#d5afc6', '#ffb9ac', '#ffc69c', '#ffd599', '#ffe4ac', '#ffebbb'],
  ['#97baef', '#b3c2ef', '#cfc7e2', '#eaccdb', '#fed5c2', '#ffdfbc', '#ffebc2', '#fff1cd'],
  ['#89c4fb', '#a5cef9', '#bcd5f6', '#d0e1f9', '#dee9f8', '#ebeff3', '#fff0e0', '#fff3d4'],
  ['#78c6fd', '#90d1ff', '#a1daff', '#ade0ff', '#bfe8ff', '#cdeeff', '#d8f1fb', '#fff5d8'],
];

const channels = (hex: string) => [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16));
const toHex = (rgb: number[]) => '#' + rgb.map(v => v.toString(16).padStart(2, '0')).join('');

/** The shared opacity scale of fade.go: 0 keeps `from`, 16 reaches `to`. */
export const steps = 16;
export function mix(from: string, to: string, amount: number): string {
  if (amount <= 0 || from === to) return from;
  if (amount >= steps) return to;
  const a = channels(from), b = channels(to);
  return toHex(a.map((v, i) => div(v * (steps - amount) + b[i] * amount + steps / 2, steps)));
}

// CIELAB with a D65 white point, as go-colorful computes it for lipgloss.Blend1D.
const white = [0.95047, 1, 1.08883];
const toLab = (hex: string) => {
  const [r, g, b] = channels(hex).map(v => v / 255).map(v => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  const f = (t: number) => (t > (6 / 29) ** 3 ? Math.cbrt(t) : t / 3 * (29 / 6) ** 2 + 4 / 29);
  const x = f((0.41239079926595948 * r + 0.35758433938387796 * g + 0.18048078840183429 * b) / white[0]);
  const y = f((0.21263900587151036 * r + 0.71516867876775593 * g + 0.072192315360733715 * b) / white[1]);
  const z = f((0.019330818715591851 * r + 0.11919477979462599 * g + 0.95053215224966058 * b) / white[2]);
  return [1.16 * y - 0.16, 5 * (x - y), 2 * (y - z)];
};
const fromLab = ([l, a, b]: number[]) => {
  const f = (t: number) => (t > 6 / 29 ? t ** 3 : 3 * (6 / 29) ** 2 * (t - 4 / 29));
  const y = (l + 0.16) / 1.16;
  const [x, , z] = [white[0] * f(y + a / 5), 0, white[2] * f(y - b / 2)];
  const linear = [
    3.2409699419045214 * x - 1.5373831775700935 * f(y) - 0.49861076029300328 * z,
    -0.96924363628087983 * x + 1.8759675015077207 * f(y) + 0.041555057407175613 * z,
    0.055630079696993609 * x - 0.20397695888897657 * f(y) + 1.0569715142428786 * z,
  ];
  return toHex(linear.map(v => {
    const srgb = min(1, max(0, v <= 0.0031308 ? 12.92 * v : 1.055 * v ** (1 / 2.4) - 0.055));
    return Math.floor(srgb * 65535 + 0.5) >> 8;
  }));
};

// In a tall sky the eight stops would make thick bands. Like Blend1D, give the
// first of the seven segments five shades and the others four, ends included.
let blended: string[][] | undefined;
function tallSkies(): string[][] {
  blended ??= skyRamps.map(ramp => {
    const stops = ramp.map(toLab);
    return stops.slice(1).flatMap((to, i) => {
      const size = i === 0 ? 5 : 4;
      return Array.from({ length: size }, (_, j) => fromLab(stops[i].map((v, k) => v + (to[k] - v) * j / (size - 1))));
    });
  });
  return blended;
}

interface Scenery {
  far: string; snow: string; near: string; pine: string; grass: string; grassTop: string; firefly: string;
  bright: string; soft: string; dim: string; disc: string; rim: string;
  day: boolean;
}

/** A reversible step between midnight (0) and noon (10). */
export function daylight(o: Options): number {
  const t = o.transition < 1 || o.transition > 9 ? 10 : o.transition;
  return o.light ? t : 10 - t;
}

/** Whether overlays should use dark ink on the current sky. */
export const daytime = (o: Options) => daylight(o) >= 6;

export function palette(o: Options): Scenery {
  if (daytime(o)) return {
    far: '#92b4e9', snow: '#fff0da', near: '#64a6cb', pine: '#277a91', grass: '#247f89', grassTop: '#71c9aa',
    firefly: '#ffe891', bright: '#fffefa', soft: '#f1faff', dim: '#d8edff', disc: '#fff0a8', rim: '#ffe098', day: true,
  };
  return {
    far: '#5353a3', snow: '#ac90d3', near: '#283f82', pine: '#0f2653', grass: '#081a39', grassTop: '#1d476b',
    firefly: '#ffd780', bright: '#e0f2ff', soft: '#8abdff', dim: '#466bb2', disc: '#fff2cc', rim: '#ffe7bc', day: false,
  };
}

export const skyColor = (o: Options, y: number) => tallSkies()[daylight(o)][min(28, div(y * 28, div(o.height * 5, 3)))];

interface Geometry {
  x: number; y: number; size: number;       // Cat position and width.
  sunX: number; sunY: number; radius: number;
  originY: number;                           // Offset of the lettering.
  zoom: number;                              // One source pixel covers zoom × zoom pixels.
}

function geometry(o: Options): Geometry {
  const w = o.width, h = o.height * 2;
  // Each additional scale step needs a full 84 × 36 composition.
  const zoom = 1 + max(0, min(div(w - 44, 84), div(h - 26, 36)));
  let overhead = 16;
  if (zoom > 1) overhead--;           // The two-pixel outline separates the cat from the title.
  else if (h < 32) overhead -= 2;     // The compact arch leaves room for the ears.
  const size = min(2 * fur.length, (div(h, zoom) - overhead) * 2) * zoom;
  const g: Geometry = {
    zoom, size, x: div(w - size, 2), y: h - 2 * zoom - div(size, 2),
    sunX: w - 5, sunY: 5, radius: 2, originY: div(max(0, h - 36 * zoom) * 2, 3),
  };
  if (w >= 64) {
    g.sunX = w - min(div(w * 15, 100), max(6 * zoom, div(w - 56 * zoom, 4)));
    g.sunY = max(6 * zoom, div(h, 6));
    g.radius = 3 * zoom;
  }
  return g;
}

export interface Region { x: number; y: number; w: number; h: number }

/** Pointer targets in pixels. The sky target stays put while the sun or moon moves. */
export function regions(o: Options): { cat: Region; sky: Region } {
  const g = geometry(o), r = g.radius;
  const top = 2 * div(g.sunY - r, 2);
  const sky = { x: g.sunX - r, y: top, w: 2 * r + g.zoom, h: 2 * (div(g.sunY + r + g.zoom - 1, 2) + 1) - top };
  const head = max(sky.y + sky.h, 2 * div(g.y, 2));
  return { sky, cat: { x: g.x, y: head, w: g.size, h: 2 * (o.height - g.zoom) - head } };
}

function canvas(w: number, h: number): string[][] {
  return Array.from({ length: h }, () => new Array<string>(w).fill(''));
}

function put(p: Pixels, x: number, y: number, color: string) {
  const row = p[y];
  if (row && x >= 0 && x < row.length) row[x] = color;
}

// A sprite is drawn directly into the landscape with integral source pixels.
interface Sprite { dest: Pixels; x: number; y: number; zoom: number }
function stampPixel(s: Sprite, x: number, y: number, color: string) {
  const left = s.x + x * s.zoom, top = s.y + y * s.zoom;
  for (let j = 0; j < s.zoom; j++) for (let i = 0; i < s.zoom; i++) put(s.dest, left + i, top + j, color);
}

// math/rand/v2's PCG and IntN, so each band's stars and glints land where the
// terminal draws them. Every call replays its stream from the start, as each
// frame seeds a new generator. The outputs never change, so compute them once.
const streams = new Map<string, { state: bigint; values: [high: number, low: number][] }>();
function random(seed: number, stream: number) {
  const key = seed + ':' + stream;
  const source = streams.get(key) ?? { state: BigInt(seed) << 64n | BigInt(stream), values: [] };
  streams.set(key, source);
  let index = 0;
  return (n: number) => {
    while (source.values.length <= index) {
      source.state = BigInt.asUintN(128,
        source.state * 0x2360ed051fc65da44385df649fccf645n + 0x5851f42d4c957f2d14057b7ef767814fn);
      let hi = source.state >> 64n;
      hi ^= hi >> 32n;
      hi = BigInt.asUintN(64, hi * 0xda942042e4dd58b5n);
      hi ^= hi >> 48n;
      hi = BigInt.asUintN(64, hi * (source.state & 0xffffffffffffffffn | 1n));
      source.values.push([Number(hi >> 32n), Number(hi & 0xffffffffn)]);
    }
    const [high, low] = source.values[index++];
    if ((n & n - 1) === 0) return low & n - 1;
    // The high word of the 128-bit product. Go redraws about n in 2⁶⁴ times.
    return Math.floor((high * n + Math.floor(low * n / 2 ** 32)) / 2 ** 32);
  };
}

function halo(o: Options, p: Pixels, g: Geometry, c: Scenery) {
  if (o.transition !== 0 || o.width < 84 * g.zoom) return;
  const [outer, inner] = c.day ? ['#b4e5ff', '#e6f6eb'] : ['#152960', '#203676'];
  const glow = { dest: p, x: g.sunX, y: g.sunY, zoom: g.zoom };
  for (let dy = -6; dy <= 6; dy++) for (let dx = -6; dx <= 6; dx++) {
    const d = dx * dx + dy * dy;
    if (d <= 22) stampPixel(glow, dx, dy, inner);
    else if (d <= 40) stampPixel(glow, dx, dy, outer);
  }
}

function orb(t: number, p: Pixels, g: Geometry, c: Scenery) {
  // The sun sinks behind the mountain range before the moon rises.
  const y = g.sunY + div(min(t, 10 - t) * (p.length - g.sunY), 5);
  const radius = div(g.radius, g.zoom);
  let disc: string[];
  if (radius === 2) disc = c.day ? [' ### ', '#####', '#####', '#####', ' ### '] : ['  ## ', '   ##', '    #', '   ##', ' ### '];
  else disc = c.day ? ['  ###  ', ' ##### ', '#######', '#######', '#######', ' ##### ', '  ###  ']
    : ['    #  ', '     # ', '     ##', '     ##', '    ###', ' ##### ', '  ###  '];
  const sprite = { dest: p, x: g.sunX - g.radius, y: y - g.radius, zoom: g.zoom };
  disc.forEach((row, j) => {
    const color = j >= disc.length - div(radius, 2) - 1 ? c.rim : c.disc;
    [...row].forEach((v, i) => { if (v === '#') stampPixel(sprite, i, j, color); });
  });
}

function clouds(o: Options, p: Pixels, g: Geometry, c: Scenery) {
  const drift = div(min(o.frame % 112, 112 - o.frame % 112), 9);
  const cloud = (x: number, y: number, large: boolean) => {
    const brush = { dest: p, x, y, zoom: g.zoom };
    const rows = large
      ? ['          @@', '        @@@@@@', '    @@@@@@@@@@@', '  @@@@@@@@@@@@@@@@', ' ===================', '-------   -----']
      : ['     @@', '   @@@@@@', ' @@@@@@@@@@', '-------'];
    rows.forEach((row, v) => [...row].forEach((k, u) => {
      if (k !== ' ') stampPixel(brush, u, v, k === '-' ? c.dim : k === '=' ? c.soft : c.bright);
    }));
  };
  const w = o.width, h = p.length, z = g.zoom;
  cloud(div(w, 10) - 14 * z - drift, div(h, 6), true);
  cloud(div(w, 5) - 6 * z + drift, div(h * 2, 5), false);
  cloud(w - div(w, 10) - 7 * z + drift, div(h, 3), true);
  cloud(w - div(w, 10) + drift, div(h, 3) - 2 * z, false);
}

// The lower sky has landmarks to avoid. The transparent strip above the
// landscape uses the same twinkle and palette with a sparser distribution.
function stars(o: Options, p: Pixels, g: Geometry | null, c: Scenery) {
  const w = o.width, h = p.length;
  const star = (x: number, y: number, light: number) => {
    // Keep twinkling highlights away from the drifting Zs and the moon.
    if (g && x >= g.x - 10 && x <= g.x + 9 && y >= 11 && y <= 22) return;
    if (g && abs(x - g.sunX) <= g.radius + g.zoom && abs(y - g.sunY) <= g.radius + g.zoom) return;
    let color = light > 0 ? c.soft : c.dim;
    if (light > 1 && (div(o.frame, 4) + x) % 8 !== 1) {
      put(p, x - 1, y, c.dim);
      put(p, x + 1, y, c.dim);
      put(p, x, y - 1, c.dim);
      put(p, x, y + 1, c.dim);
      color = c.bright;
    }
    put(p, x, y, color);
  };
  // Give each band a stable constellation, even while resizing.
  const limit = g ? div(h * 2, 3) : h;
  for (let y = 1; y < limit; y += 7) {
    const next = random(g ? 42 : 43, y);
    for (let x = 2; x < w - 2; x += g ? 10 : 24) {
      const u = x + next(9), v = y + next(6), light = div(next(10), 4);
      if (u >= w - 1 || v >= limit) continue;
      if (g && v >= g.originY && abs(u - div(w, 2)) < min(30 * g.zoom, div(w, 2) - 5)) continue;
      star(u, v, light);
    }
  }
}

export function starlight(o: Options, height: number) {
  const pixels = canvas(o.width, height);
  stars(o, pixels, null, palette(o));
  return pixels;
}

function valley(o: Options, p: Pixels, g: Geometry, c: Scenery) {
  const w = o.width, base = p.length - 2 * g.zoom;
  const [far, shade, snow] = c.day ? ['#9cc7ed', '#81b0db', '#fffbeb'] : ['#595da6', '#404d92', '#b6a0db'];
  for (let x = 0; x < w; x++) {
    // Keep the centre low to silhouette the cat against the evening sky.
    const d = x - (x > div(w, 2) ? div(w * 4, 5) : div(w, 5));
    const h = max(0, min(div(base * 9, 20), base - 22 * g.zoom) - div(abs(d) * 3, 4));
    for (let j = 0; j < h; j++) {
      let color = d * 2 > j ? shade : far;
      if (j + div(abs(d), 3) < 3 && (j < 2 || x % 4 !== 0)) color = snow;
      put(p, x, base - h + j, color);
    }
  }
  // A meteor crosses the clear space to the left of the logo.
  if (!c.day && w >= 78 && o.transition === 0) {
    const t = (o.frame + 4) % 96;
    [c.bright, c.soft, c.soft, c.dim, c.dim, c.dim].forEach((ink, i) => {
      const u = t - i;
      if (u >= 0 && u <= 13) put(p, div(w, 6) - u, max(3, div(base, 8)) + div(u * 2, 3), ink);
    });
  }
}

// The ridges span the available width independently of the sprite grid.
// The lake passes marker colours to trace the same silhouettes.
type Terrain = Pick<Scenery, 'far' | 'near' | 'snow' | 'pine' | 'grass' | 'grassTop'>;
function ridges(o: Options, p: Pixels, g: Geometry, c: Terrain) {
  const w = o.width, base = p.length - 2 * g.zoom;
  const depth = min(div(base * 2, 5), div(w, 4));
  for (let x = 0; x < w; x++) {
    const u = div(min(x, w - 1 - x) * 1000, w);
    const height = x >= div(w, 2)
      ? max(84 - div(abs(u - 27), 3), 90 - div(abs(u - 128), 2), 56 - div(abs(u - 240), 3))
      : max(70 - div(abs(u - 10), 3), 100 - div(abs(u - 155), 2), 65 - div(abs(u - 285), 3));
    const far = div(depth * height, 100);
    const near = div(depth * max(48 - div(abs(u - 110), 5), 33 - div(abs(u - 265), 6), 12), 100);
    for (let j = 0; j < max(far, near); j++) {
      let color = c.far;
      if (j < near) color = c.near;
      else if (j * 4 > 3 * depth && far - j <= div(depth, 10) + 1) color = c.snow;
      put(p, x, base - 1 - j, color);
    }
    for (let j = 0; j < 2 * g.zoom; j++) put(p, x, base + j, j >= g.zoom ? c.grass : c.grassTop);
  }
  if (depth === 0) return;
  for (const side of [1, -1]) {
    let x = side < 0 ? w - 1 : 0;
    [90, 50, 68, 36].forEach((n, i) => {
      const height = min(depth, div(depth * (n - side * 8), 100));
      for (let j = 0; j < height; j++) put(p, x, base - height + j, c.pine);
      for (let tier = 0; tier < 3; tier++) {
        const top = base - height + div(tier * height, 5);
        for (let j = 0; j < div(height * (tier + 3), 10); j++) {
          const reach = div((j + 1) * 2, 5);
          for (let dx = -reach; dx <= reach; dx++) put(p, x + dx, top + j, c.pine);
        }
      }
      x += side * (div(height, 3) + 1 + i % 2);
    });
  }
}

function cabinPosition(g: Geometry) {
  const scale = min(g.zoom, div(g.x, 28));
  return { x: g.x + g.size + 4 * scale + div(g.x - 28 * scale, 3), scale };
}

function meadow(o: Options, p: Pixels, g: Geometry, c: Scenery) {
  const w = o.width, base = p.length - 2 * g.zoom;
  const { x: cabinX, scale } = cabinPosition(g);
  if (scale > 0) {
    const cabin = { dest: p, x: cabinX, y: base - 8 * scale, zoom: scale };
    const [roof, wall, window, smoke] = c.day
      ? ['#b45851', '#ffdcab', '#457d94', '#f1faff'] : ['#182752', '#334e7a', '#ffcd78', '#7587c9'];
    [
      '    #  # ',
      '   ### # ',
      '  ###### ',
      ' ####### ',
      '#########',
      ' +**++++ ',
      ' +**+##+ ',
      ' ++++##+ ',
    ].forEach((row, j) => [...row].forEach((k, i) => {
      if (k !== ' ') stampPixel(cabin, i, j, k === '#' ? roof : k === '+' ? wall : window);
    }));
    for (let i = 0; i < 3; i++) {
      const rise = (div(o.frame, 5) + 2 * i) % 7;
      stampPixel(cabin, 7 + div(rise, 3), -1 - rise, smoke);
    }
  }
  const spots = [3, 7, 13, 19, 23, 29, 36];
  for (let i = 0; i < spots.length && spots[i] < g.x - 1; i++) {
    for (const x of [spots[i], w - 1 - spots[i]]) {
      if (x >= cabinX && x < cabinX + 9 * scale) continue;
      const t = (div(o.frame, 3) + x * 3) % 16;
      if (c.day) {
        put(p, x, base, c.pine);
        put(p, x, base - 1 - i % 2, ['#ffe376', '#fff9f1', '#ff90a0'][x % 3]);
      } else if (t < 13) {
        put(p, x, base - div(abs(t - 6), 3) - i % 2, t < 3 || t > 9 ? '#cc9066' : c.firefly);
      }
    }
  }
}

function heart(o: Options, p: Pixels, g: Geometry) {
  const sprite = {
    dest: p, zoom: g.zoom,
    x: g.x + div(g.size, 4) - (10 - div(o.pet, 3)) * g.zoom,
    y: max(12 * g.zoom, g.y + (2 - div(o.pet, 2)) * g.zoom),
  };
  [' # # ', '#####', ' ### ', '  #  '].forEach((row, j) => [...row].forEach((k, i) => {
    if (k === '#') stampPixel(sprite, i, j, '#ff708e');
  }));
}

function stamp(c: Scenery, p: Sprite, x: number, y: number, glyph: string[], z: boolean) {
  const gradient = c.day
    ? ['#00c1f8', '#00b4ff', '#00a2fa', '#0087fe', '#0078ff', '#0066f9', '#0060ed', '#015dec']
    : ['#43e0ff', '#24c5ff', '#18b2ff', '#0a99ff', '#1985ff', '#2179f6', '#246bea', '#236fe8'];
  const ink = c.day ? '#081a3a' : '#edf5ff';
  glyph.forEach((row, j) => [...row].forEach((k, i) => {
    if (k === '1') stampPixel(p, x + i, y + j, z ? gradient[min(j, gradient.length - 1)] : ink);
  }));
}

function wordmark(o: Options, dst: Pixels, g: Geometry, c: Scenery) {
  const width = div(o.width, g.zoom);
  let font = medium, extent = 41, arc = [2, 1, 0, 0, 0, 0, 0, 1, 2];
  if (width >= 78) {
    font = title; extent = 57; arc = [3, 2, 1, 1, 0, 0, 0, 1, 2];
  } else if (width >= 72) {
    font = regular; extent = 48; arc = [3, 2, 1, 0, 0, 0, 0, 1, 2];
  }
  const p = { dest: dst, x: div(o.width - extent * g.zoom, 2), y: g.originY, zoom: g.zoom };
  // Share the spare row between the top margin and the ears.
  if (g.y < 14 * g.zoom) p.y -= div(g.zoom, 2);
  let x = 0, zx = 0;
  [...'lazyclash'].forEach((k, i) => {
    if (k === 'z') zx = x;
    stamp(c, p, x, 1 + arc[i], font[k], k === 'z');
    x += max(...font[k].map(row => row.length)) + 1;
  });
  if (o.pet > 0) return;
  // Match the hero's 4s cycle and half-second stagger at four keyframes per second.
  const lift = (delay: number) => {
    const t = max(0, o.frame - delay) % 16;
    return max(0, div(min(t, 9 - t) + 1, 2));
  };
  const gap = div(max(0, g.y - p.y - 14 * g.zoom), g.zoom);
  // Leave one pixel clear even when the left ear flicks towards the Z.
  zx = min(zx, div(g.x + div(g.size, 4) - p.x, g.zoom) - 9);
  stamp(c, p, zx + 1, max(12, 13 + div(gap, 3) - lift(2)), smallZ, true);
  stamp(c, p, max(-div(p.x, g.zoom), zx - 4), 19 + div(2 * gap, 3) - lift(0), tinyZ, true);
}

interface Pose { content: boolean; ear: number; back: number; head: number; tail: number; paw: number }

function pose(o: Options): Pose {
  const f = max(0, o.frame);
  const p = { content: false, ear: 0, back: 0, head: 0, tail: 0, paw: 0 };
  if (o.pet > 0) {
    p.content = true;
    p.tail = max(0, div(min(o.pet, 9 - o.pet), 2));
    if (o.pet <= 3) p.ear = 1;
    return p;
  }
  if (f % 24 >= 8 && f % 24 < 18) p.back = 1;
  if (f % 40 >= 12 && f % 40 < 20) p.tail = div(min(f % 40 - 12, 20 - f % 40), 2);
  if (f % 73 === 36 || f % 73 === 38) p.ear = 1;
  return p;
}

const eye = '#f3faff';

function face(s: Pose, p: Sprite, w: number) {
  const h = div(w, 2);
  let y = min(div(54 * h + 50, 100), h - 4) + s.head;
  // The widest and the zoomed stencils lower the right eye by one row.
  const full = w >= 36 || p.zoom > 1;
  if (p.zoom > 1) y = min(y, h - 8 + s.head);
  const left = div(27 * w + 50, 100);
  const right = max(left + 4, div(w, 2));
  for (const x of [left, right]) {
    const row = x === right && full ? y + 1 : y;
    const tip = s.content ? row + 1 : row;
    const middle = s.content ? row : row + 1;
    stampPixel(p, x - 2, tip, eye);
    stampPixel(p, x + 2, tip, eye);
    for (let i = -1; i < 2; i++) stampPixel(p, x + i, middle, eye);
  }
  const x = div(left + right, 2);
  y += 3;
  stampPixel(p, x, y, eye);
  stampPixel(p, x - 2, y, '#769bd1');
  stampPixel(p, x + 2, y, '#769bd1');
  stampPixel(p, x - 1, y + 1, eye);
  stampPixel(p, x + 1, y + 1, eye);
}

function cat(o: Options, dst: Pixels, g: Geometry, c: Scenery) {
  const s = pose(o);
  const [edge, shadow, glow] = c.day ? ['#fffefa', '#c3d1e5', '#dce5f1'] : ['#487cbb', '#172539', '#2a4765'];
  const p = { dest: dst, x: g.x, y: g.y, zoom: g.zoom };
  const w = div(g.size, g.zoom), h = div(w, 2);
  // Draw the outline first, then refill the interior. The shoulder
  // breathes, while the tail and ear tips move about fixed roots.
  const grid: string[][] = Array.from({ length: h }, () => new Array<string>(w).fill(''));
  for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) {
    let x = i, y = j;
    if (i >= div(w * 3, 4) && j < div(h * 3, 4)) x += div(s.tail * (h - j), h);
    else if (i >= div(w * 5, 8) && j > div(h, 4) && j < div(h * 3, 4)) y += s.back;
    else if (i < div(w * 5, 8) && j < div(h * 3, 4)) {
      y -= s.head;
      if (j < div(h, 4) && i < div(w, 2)) x += s.ear;
    } else if (j >= div(h * 3, 4) && i < div(w, 2)) {
      x += div(s.paw, 2);
      if (i < div(w, 4)) y += div(s.paw, 3);
    }
    if (y < 0 || x >= w) continue;
    const sx = min(fur[0].length - 1, div((2 * x + 1) * fur[0].length, 2 * w));
    const sy = min(fur.length - 1, div((2 * y + 1) * fur.length, 2 * h));
    const v = fur[sy][sx];
    if (v === '.') continue;
    grid[j][i] = v;
    stampPixel(p, i, j - 1, edge);
    stampPixel(p, i - 1, j, edge);
    stampPixel(p, i + 1, j, glow);
    stampPixel(p, i, j + 1, glow);
  }
  for (let x = 1; x < w - 1; x++) stampPixel(p, x, h, shadow);
  for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) {
    if (grid[j][i]) stampPixel(p, i, j, blue[Number(grid[j][i])]);
  }
  face(s, p, w);
}

/** The sky, mountains, lettering and cat, two pixels per terminal row. */
export function render(o: Options, orbTime = daylight(o)): string[][] {
  const p = canvas(o.width, o.height * 2);
  if (!valid(o)) return p;
  const g = geometry(o), c = palette(o);
  p.forEach((row, y) => row.fill(skyColor(o, y)));
  halo(o, p, g, c);
  // Both palettes share one moving disc when the browser blends adjacent skies.
  orb(orbTime, p, g, c);
  if (c.day) clouds(o, p, g, c);
  else stars(o, p, g, c);
  valley(o, p, g, c);
  ridges(o, p, g, c);
  meadow(o, p, g, c);
  if (o.pet !== 0) heart(o, p, g);
  wordmark(o, p, g, c);
  cat(o, p, g, c);
  return p;
}

interface LakeColors { water: string[]; shadow: string; ridge: string; peak: string; shine: string; ripples: string[] }

export function lakeColors(o: Options): LakeColors {
  const t = daylight(o);
  const day = {
    water: ['#4caabf', '#59b4cf', '#62c0db', '#73cce2', '#81cee4', '#6cbcd5'],
    shadow: '#3689a9', ridge: '#539fc6', peak: '#88c9df', shine: '#ffedb1', ripples: ['#87d5e7', '#a0e4ee'],
  };
  if (t === 10) return day;
  const night = {
    water: ['#1d4468', '#1d3a65', '#1e3560', '#172f58', '#10254a', '#0a193b'],
    shadow: '#0b2041', ridge: '#334d80', peak: '#6967a0', shine: '#a49c7c', ripples: ['#28476c', '#385d84'],
  };
  if (t === 0) return night;
  // Use the same daylight step in both directions, including a reversal.
  const blend = (a: string, b: string) => mix(a, b, div(t * steps + 5, 10));
  return {
    water: night.water.map((v, i) => blend(v, day.water[i])),
    ripples: night.ripples.map((v, i) => blend(v, day.ripples[i])),
    shadow: blend(night.shadow, day.shadow), ridge: blend(night.ridge, day.ridge),
    peak: blend(night.peak, day.peak), shine: blend(night.shine, day.shine),
  };
}

/** Reflects the landscape of `o` into `rows` terminal rows of water. */
export function lake(o: Options, rows: number, varySpeed = false): string[][] {
  const water = canvas(o.width, 2 * max(0, rows));
  if (!valid(o) || rows <= 0) return water;
  const g = geometry(o), c = lakeColors(o);
  // Only allocate the scanlines that reach the lake. The drawing primitives
  // clip the other rows, so even a tall sky costs just a few rows of pixels.
  const land: Pixels = new Array(2 * o.height);
  const base = land.length - 2 * g.zoom;
  const reflection = water.map((_, y) => land[base - 1 - div(y * base * 5, 6 * water.length)] ??=
    new Array<string>(o.width).fill(''));
  // Treat the whole cat, including its face, as a single shadow. The
  // lettering never enters the reflection.
  ridges(o, land, g, { far: 'ridge', near: 'shore', snow: 'peak', pine: 'pine', grass: '', grassTop: '' });
  cat(o, land, g, palette(o));

  const wave = [0, 1, 1, 0, -1, -1, 0, 1, 2, 1, 0, -1, -2, -1];
  const t = daylight(o), horizon = min(t, 10 - t);
  const { x: cabinX, scale } = cabinPosition(g);
  const shine = mix(c.shine, c.ripples[1], div(max(0, horizon - 2) * steps, 3));
  water.forEach((row, y) => {
    // Keep the terminal's exact phase for static renders. The browser
    // lets foreground reflections drift a little faster than the far bank.
    const phase = varySpeed ? o.frame * (.82 + .32 * y / water.length) : o.frame;
    const frame = div(max(0, phase) + 1 - y % 2, 2);
    const dx = wave[(frame % wave.length + 5 * y) % wave.length];
    const depth = c.water[div(y * c.water.length, water.length)];
    for (let x = 0; x < row.length; x++) {
      const mark = reflection[y][min(o.width - 1, max(0, x - dx))];
      row[x] = mark === '' ? depth : mark === 'ridge' ? c.ridge : mark === 'shore' ? c.water[0] : mark === 'peak' ? c.peak : c.shadow;
    }
    // Fix each glint's position within its strip as the waves move.
    const next = random(17, y);
    for (let x = next(18); x < o.width; x += 14 + next(15)) {
      const color = (next(8) + frame % 8) % 8 >= 5 ? c.ripples[1] : c.ripples[0];
      for (let i = 0, length = 1 + next(5); i < length; i++) put(water, x + dx + i, y, color);
    }
    if (t < 5 && y < min(4 * scale, div(water.length, 2)) && y % 2 === 0) {
      for (let i = 0; i < 2 * scale - div(y, 2); i++) put(water, cabinX + 2 * scale + dx + i, y, shine);
    }
    // The sun and crescent share a broken path of light on the water.
    if (horizon < 5 && y % 3 !== 1) {
      const w = g.zoom + (7 * y + g.radius) % (2 * g.radius);
      for (let i = 0; i < w; i++) put(water, g.sunX + dx + i - div(w, 2), y, shine);
    }
  });
  return water;
}
