import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

for (const prefix of ['', 'zh/']) {
  for (const path of ['index.html', 'guide/start/index.html']) {
    const file = `dist/${prefix}${path}`;
    const html = readFileSync(file, 'utf8');
    const text = html.replace(/<[^>]+>/g, '');
    assert.ok(text.includes('git clone https://github.com/nelvko/lazyclash.git'), file);
    assert.ok(!/curl -fsSL|gh-proxy\.org|--mirror|npm install -g lazyclash|brew install/.test(text), file);
    assert.ok(!html.includes('class="release"'), file);
  }
}
const licenses = readFileSync('dist/licenses.txt', 'utf8');
for (const name of ['fredoka', 'jetbrains-mono', '@lucide/astro']) {
  assert.ok(licenses.includes(name), name);
}
