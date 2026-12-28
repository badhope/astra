#!/usr/bin/env node
const fs = require('fs');
const path = require('path');
const extDir = path.resolve(__dirname, '..');
const pkgPath = path.join(extDir, 'package.json');
let raw = (process.argv[2] || '').trim();
if (!raw) {
  const versionFile = path.resolve(extDir, '..', 'VERSION');
  raw = fs.existsSync(versionFile) ? fs.readFileSync(versionFile, 'utf8').trim() : '';
}
const match = /^v?(\d+)\.(\d+)\.(\d+)(.*)$/.exec(raw);
if (!match) {
  console.error(`invalid version: ${raw || '(empty)'}`);
  process.exit(1);
}
const version = `${match[1]}.${match[2]}.${match[3]}`;
const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8'));
pkg.version = version;
fs.writeFileSync(pkgPath, `${JSON.stringify(pkg, null, 2)}\n`);
const lockPath = path.join(extDir, 'package-lock.json');
if (fs.existsSync(lockPath)) {
  const lock = JSON.parse(fs.readFileSync(lockPath, 'utf8'));
  lock.version = version;
  if (lock.packages && lock.packages['']) lock.packages[''].version = version;
  fs.writeFileSync(lockPath, `${JSON.stringify(lock, null, 2)}\n`);
}
console.log(version);
