import { readFileSync } from 'node:fs';

export function GET() {
  const assets = ['@fontsource-variable/fredoka', '@fontsource-variable/jetbrains-mono', '@lucide/astro', 'astro', '@astrojs/starlight'];
  const notices = assets.map(name => name + '\n\n' + readFileSync(`node_modules/${name}/LICENSE`, 'utf8'));
  return new Response(notices.join('\n\n'), { headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
}
