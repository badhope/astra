#!/usr/bin/env node
const fs = require('fs');
const path = require('path');

const electronDir = path.resolve(__dirname, '..');
const pkgPath = path.join(electronDir, 'package.json');
const lockPath = path.join(electronDir, 'package-lock.json');
let raw = (process.argv[2] || '').trim();
if (!raw) {
  const versionFile = path.resolve(electronDir, '..', 'VERSION');
  raw = fs.existsSync(versionFile) ? fs.readFileSync(versionFile, 'utf8').trim() : '';
}
const match = /^v?(\d+)\.(\d+)\.(\d+)(.*)$/.exec(raw);
if (!match) {
  console.error(`invalid version: ${raw || '(empty)'}`);
  process.exit(1);
}
let version = `${match[1]}.${match[2]}.${match[3]}`;
const rest = match[4] || '';
if (rest) version += rest.startsWith('-') ? rest : `-${rest.replace(/^[.-]+/, '')}`;
const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8'));
pkg.version = version;
fs.writeFileSync(pkgPath, `${JSON.stringify(pkg, null, 2)}\n`);
if (fs.existsSync(lockPath)) {
  const lock = JSON.parse(fs.readFileSync(lockPath, 'utf8'));
  lock.version = version;
  if (lock.packages && lock.packages['']) lock.packages[''].version = version;
  fs.writeFileSync(lockPath, `${JSON.stringify(lock, null, 2)}\n`);
}
console.log(version);
