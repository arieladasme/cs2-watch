// node --test src/lib/  — the dictionaries have to stay in step: a key that exists
// in one language and not the other shows up as raw camelCase in the panel.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const src = readFileSync(new URL('./i18n.svelte.js', import.meta.url), 'utf8');

function keysOf(lang) {
	const body = src.slice(src.indexOf(`\t${lang}: {`));
	return [...body.slice(0, body.indexOf('\n\t}')).matchAll(/^\t\t(\w+):/gm)].map((m) => m[1]);
}

test('both languages define the same keys', () => {
	const en = keysOf('en');
	const es = keysOf('es');
	assert.ok(en.length > 30, `expected a full dictionary, got ${en.length} keys`);
	assert.deepEqual(
		en.filter((k) => !es.includes(k)),
		[],
		'keys missing in Spanish'
	);
	assert.deepEqual(
		es.filter((k) => !en.includes(k)),
		[],
		'keys missing in English'
	);
});

test('placeholders match between languages', () => {
	const holders = (lang, key) => {
		const re = new RegExp(`\t\t${key}: '([^']*)'`);
		const body = src.slice(src.indexOf(`\t${lang}: {`));
		const m = re.exec(body);
		return m ? [...m[1].matchAll(/\{(\d+)\}/g)].map((x) => x[1]).sort() : [];
	};
	for (const key of keysOf('en')) {
		assert.deepEqual(holders('es', key), holders('en', key), `placeholder mismatch in "${key}"`);
	}
});
