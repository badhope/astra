#!/usr/bin/env node
const fs = require('fs');
const path = require('path');

const electronDir = path.resolve(__dirname, '..');
const root = path.resolve(electronDir, '..');
const pkg = JSON.parse(fs.readFileSync(path.join(electronDir, 'package.json'), 'utf8'));
const problems = [];
const mustExist = [
  path.join(electronDir, 'main.js'),
  path.join(electronDir, 'preload.js'),
  path.join(electronDir, 'icon.png'),
  path.join(electronDir, 'entitlements.mac.plist'),
  path.join(electronDir, 'tray-iconTemplate.png'),
  path.join(electronDir, 'tray-iconTemplate@2x.png'),
  path.join(electronDir, 'tray-icon-windows.png'),
  path.join(root, 'LICENSE'),
  path.join(root, 'NOTICE'),
  path.join(root, 'THIRD-PARTY-LICENSES.md'),
];
for (const file of mustExist) {
  if (!fs.existsSync(file)) problems.push(`missing ${file}`);
}
for (const target of ['mac', 'win', 'linux']) {
  if (!pkg.build?.[target]?.extraResources?.length) problems.push(`missing build.${target}.extraResources`);
}
if (!pkg.build?.afterSign) problems.push('missing build.afterSign notarization hook');
if (!pkg.build?.artifactName) problems.push('missing build.artifactName');
if (!pkg.build?.nsis?.artifactName) problems.push('missing build.nsis.artifactName');
if (!pkg.build?.portable?.artifactName) problems.push('missing build.portable.artifactName');
if (problems.length) {
  console.error(problems.join('\n'));
  process.exit(1);
}
console.log('electron config ok');
