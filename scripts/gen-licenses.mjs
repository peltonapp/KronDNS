#!/usr/bin/env node
// Collects the licenses of everything that ships in KronDNS (Go modules linked into
// the binary, and npm packages bundled into the web UI) into web/static/licenses.json,
// which the Settings → About dialog shows. Run after changing dependencies: `make licenses`.
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const LICENSE_FILES = ['LICENSE', 'LICENSE.md', 'LICENSE.txt', 'LICENCE', 'COPYING', 'UNLICENSE', 'LICENSE-MIT', 'LICENSE-APACHE'];

function detect(text) {
	const t = text.replace(/\s+/g, ' ');
	const has = (s) => t.includes(s);
	if (has('GNU AFFERO GENERAL PUBLIC LICENSE')) return 'AGPL-3.0';
	if (has('Apache License') && has('Version 2.0')) return 'Apache-2.0';
	if (has('Mozilla Public License') && has('2.0')) return 'MPL-2.0';
	if (has('SIL OPEN FONT LICENSE')) return 'OFL-1.1';
	if (has('Permission is hereby granted, free of charge')) return 'MIT';
	if (has('Permission to use, copy, modify, and/or distribute')) return 'ISC';
	if (has('Redistribution and use in source and binary forms')) {
		return has('Neither the name') || has('endorse or promote') ? 'BSD-3-Clause' : 'BSD-2-Clause';
	}
	if (has('This is free and unencumbered software')) return 'Unlicense';
	return null;
}

function readLicense(dir) {
	for (const f of LICENSE_FILES) {
		const p = path.join(dir, f);
		if (fs.existsSync(p)) return fs.readFileSync(p, 'utf8');
	}
	return '';
}

function goRepo(mod) {
	const m = mod.match(/^github\.com\/([^/]+)\/([^/]+)/);
	return m ? `https://github.com/${m[1]}/${m[2]}` : `https://pkg.go.dev/${mod}`;
}

const packages = [];
const texts = {};
const keep = (text) => {
	if (!text) return '';
	const h = createHash('sha256').update(text).digest('hex').slice(0, 12);
	texts[h] = text;
	return h;
};

// ---- Go modules actually linked into the binary ------------------------------
const goOut = execFileSync('go', ['list', '-deps', '-f', '{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}', './cmd/krondns'], { cwd: root, encoding: 'utf8' });
const seen = new Set();
for (const line of goOut.split('\n').filter(Boolean)) {
	const [mod, version, dir] = line.split('\t');
	if (seen.has(mod)) continue;
	seen.add(mod);
	const text = readLicense(dir);
	packages.push({ name: mod, version, ecosystem: 'Go', license: detect(text) ?? 'see license text', repo: goRepo(mod), text: keep(text) });
}

// ---- npm packages bundled into the UI (and their runtime dependencies) -------
const web = path.join(root, 'web');
const SHIPPED = ['svelte', '@sveltejs/kit', '@tabler/icons-svelte', '@fontsource-variable/plus-jakarta-sans', '@fontsource-variable/jetbrains-mono', '@zxcvbn-ts/core', '@zxcvbn-ts/language-common', '@zxcvbn-ts/language-en'];
const npmSeen = new Set();
function findPkg(name, from) {
	let dir = from;
	for (;;) {
		const p = path.join(dir, 'node_modules', name, 'package.json');
		if (fs.existsSync(p)) return path.dirname(p);
		const up = path.dirname(dir);
		if (up === dir) return null;
		dir = up;
	}
}
function walk(name, from) {
	const dir = findPkg(name, from);
	if (!dir) return;
	const pj = JSON.parse(fs.readFileSync(path.join(dir, 'package.json'), 'utf8'));
	const key = `${pj.name}@${pj.version}`;
	if (npmSeen.has(key)) return;
	npmSeen.add(key);
	const text = readLicense(dir);
	let repo = typeof pj.repository === 'string' ? pj.repository : pj.repository?.url ?? pj.homepage ?? '';
	repo = repo.replace(/^git\+/, '').replace(/\.git$/, '').replace(/^git:\/\//, 'https://').replace(/^github:/, 'https://github.com/').replace(/^ssh:\/\/git@github\.com/, 'https://github.com');
	if (/^[\w-]+\/[\w.-]+$/.test(repo)) repo = `https://github.com/${repo}`;
	const lic = typeof pj.license === 'string' ? pj.license : pj.license?.type ?? detect(text) ?? 'see license text';
	packages.push({ name: pj.name, version: pj.version, ecosystem: 'npm', license: lic, repo, text: keep(text) });
	for (const dep of Object.keys(pj.dependencies ?? {})) walk(dep, dir);
}
for (const n of SHIPPED) walk(n, web);

packages.sort((a, b) => a.name.localeCompare(b.name));
const out = {
	generatedAt: new Date().toISOString(),
	app: { name: 'KronDNS', url: 'https://krondns.net', repo: 'https://github.com/peltonapp/KronDNS', license: 'AGPL-3.0-or-later' },
	packages,
	// Code and designs used with permission or from public galleries; their licences are not machine-readable.
	credits: [
		{ name: 'Fluid Field background shader', by: 'ThreeUI', url: 'https://threeui.com/fluid-field', note: 'Colours and strength adapted. Licence not verified.' },
		{ name: 'BlurText effect', by: 'React Bits (BlurText component)', url: 'https://reactbits.dev', note: 'Re-implemented with the Web Animations API. Licence not verified.' },
		{ name: 'Shader Animation', by: 'Ali Imam (designali-in), via 21st.dev', url: 'https://21st.dev', note: 'Ported to plain WebGL. Licence not verified.' }
	],
	texts
};
fs.mkdirSync(path.join(web, 'static'), { recursive: true });
fs.writeFileSync(path.join(web, 'static', 'licenses.json'), JSON.stringify(out));
const unknown = packages.filter((p) => p.license === 'see license text');
console.log(`${packages.length} packages (${packages.filter((p) => p.ecosystem === 'Go').length} Go, ${packages.filter((p) => p.ecosystem === 'npm').length} npm), ${Object.keys(texts).length} distinct license texts`);
if (unknown.length) console.log('license not auto-detected for:', unknown.map((p) => p.name).join(', '));
