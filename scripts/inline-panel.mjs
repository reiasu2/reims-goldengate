import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(__dirname, '..');
const panelDir = path.join(root, 'panel');

const htmlPath = path.join(panelDir, 'index.html');
const cssPath = path.join(panelDir, 'styles.css');
const jsPath = path.join(panelDir, 'app.js');

const tagScriptOpen = '<' + 'script';
const tagScriptClose = '<' + '/script>';

let html = fs.readFileSync(htmlPath, 'utf8');
const css = fs.readFileSync(cssPath, 'utf8').replace(new RegExp('<' + '/style', 'gi'), '<\\/style');
const js = fs.readFileSync(jsPath, 'utf8').replace(new RegExp('<' + '/script', 'gi'), '<\\/script');

const linkRe = /<link\s+rel="stylesheet"\s+href="\.\/styles\.css"\s*\/?>/i;
const styleRe = /<style id="gg-inline-styles">[\s\S]*?<\/style>/i;
if (linkRe.test(html)) {
  html = html.replace(linkRe, `<style id="gg-inline-styles">\n${css}\n</style>`);
} else if (styleRe.test(html)) {
  html = html.replace(styleRe, `<style id="gg-inline-styles">\n${css}\n</style>`);
} else {
  throw new Error('Could not find stylesheet placeholder in panel/index.html');
}

const scriptSrcRe = new RegExp(tagScriptOpen + '\\s+src="\\.\\/app\\.js"\\s*>' + tagScriptClose, 'i');
const scriptInlineRe = new RegExp(tagScriptOpen + ' id="gg-inline-app">[\\s\\S]*?' + tagScriptClose, 'i');
const replacement = `${tagScriptOpen} id="gg-inline-app">\n${js}\n${tagScriptClose}`;
if (scriptSrcRe.test(html)) {
  html = html.replace(scriptSrcRe, replacement);
} else if (scriptInlineRe.test(html)) {
  html = html.replace(scriptInlineRe, replacement);
} else {
  throw new Error('Could not find script placeholder in panel/index.html');
}

fs.writeFileSync(htmlPath, html, 'utf8');
console.log(`Inlined styles.css (${css.length} chars) + app.js (${js.length} chars) into panel/index.html (${html.length} chars)`);
