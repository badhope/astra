#!/usr/bin/env node
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const distDir = path.resolve(__dirname, '..', 'dist');
if (!fs.existsSync(distDir)) {
  console.error('electron/dist does not exist; build first');
  process.exit(1);
}
const artifacts = fs
  .readdirSync(distDir)
  .filter((name) => /\.(exe|dmg|zip|AppImage|deb|rpm|pkg|tar\.gz)$/.test(name))
  .filter((name) => fs.statSync(path.join(distDir, name)).isFile())
  .sort();
if (!artifacts.length) {
  console.error('no desktop artifacts found in electron/dist');
  process.exit(1);
}
const suffix = ({ win32: 'windows', darwin: 'macos', linux: 'linux' })[process.platform] || process.platform;
const lines = artifacts.map((name) => {
  const hash = crypto.createHash('sha256').update(fs.readFileSync(path.join(distDir, name))).digest('hex');
  return `${hash}  ${name}`;
});
const out = path.join(distDir, `SHA256SUMS-${suffix}.txt`);
fs.writeFileSync(out, `${lines.join('\n')}\n`, 'utf8');
console.log(`wrote ${out}`);
console.log(lines.join('\n'));
