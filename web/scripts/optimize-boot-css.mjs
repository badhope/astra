// Make the main stylesheet non-render-blocking so the inline boot screen can
// paint as soon as the HTML arrives (important on slow mobile networks where
// the 88 KB CSS and 500 KB JS otherwise delay First Contentful Paint together).
//
// The boot screen stays visible and #root stays hidden until the stylesheet is
// actually ready, so there is never a flash of unstyled React content.
import { readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'

const file = path.resolve(process.cwd(), 'dist/index.html')
let html = await readFile(file, 'utf8')

if (html.includes('data-astra-async-css')) {
  process.exit(0)
}

const linkRe =
  /<link\b[^>]*href="(\/static\/css\/[^"]+\.css)"[^>]*rel="stylesheet"[^>]*>|<link\b[^>]*rel="stylesheet"[^>]*href="(\/static\/css\/[^"]+\.css)"[^>]*>/
const match = html.match(linkRe)
if (!match) {
  console.warn('[optimize-boot-css] stylesheet link not found, skipped')
  process.exit(0)
}

const href = match[1] || match[2]
const ready = "var d=document.documentElement;d.setAttribute('data-astra-css-ready','1')"
const replacement =
  `<style id="astra-critical-boot">` +
  `html:not([data-astra-css-ready]) #root{visibility:hidden}` +
  `html:not([data-astra-css-ready]) .astra-boot{display:flex!important}` +
  `</style>` +
  `<link data-astra-async-css rel="preload" as="style" href="${href}" ` +
  `onload="this.onload=null;this.rel='stylesheet';${ready}" ` +
  `onerror="this.onerror=null;this.rel='stylesheet';${ready}">` +
  `<noscript><link rel="stylesheet" href="${href}"></noscript>`

html = html.replace(match[0], replacement)
await writeFile(file, html, 'utf8')
console.log('[optimize-boot-css] async stylesheet:', href)