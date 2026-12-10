// node --test src/lib/  (no framework: the formatter is regex over real log lines)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fmtLine, steamProfileUrl } from './logline.js';

const at = (rest) => `09/20/2026 - 16:08:37.760 - ${rest}`;

test('kill line keeps both teams, the weapon and the headshot', () => {
	const f = fmtLine(
		at(`"Muhlik<8><BOT><TERRORIST>" [-599 -28 160] killed "Wolf<0><BOT><CT>" [-152 257 64] with "usp_silencer" (headshot)`)
	);
	assert.equal(f.kind, 'kill');
	assert.deepEqual([f.a.name, f.a.team, f.b.name, f.b.team], ['Muhlik', 't', 'Wolf', 'ct']);
	assert.equal(f.weapon, 'usp_silencer');
	assert.ok(f.hs);
});

test('disconnect keeps a short reason', () => {
	const f = fmtLine(at(`"McCoy<1><BOT><TERRORIST>" disconnected (reason "NETWORK_DISCONNECT_KICKED")`));
	assert.equal(f.kind, 'conn');
	assert.deepEqual(f.note, { k: 'reasonKicked' });
});

test('team switch reports the destination team, not the origin', () => {
	const f = fmtLine(at(`"Stone<0><BOT>" switched from team <Unassigned> to <CT>`));
	assert.deepEqual(f.note, { k: 'logToTeam', v: 'CT' });
	assert.equal(f.a.team, 'ct');
});

test('unknown lines survive as text', () => {
	const f = fmtLine(at('something we do not recognize'));
	assert.equal(f.kind, '');
	assert.equal(f.text, 'something we do not recognize');
});

test('a line without the timestamp prefix is left alone', () => {
	const f = fmtLine('no timestamp');
	assert.equal(f.text, 'no timestamp');
	assert.equal(f.t, '');
});

test('connect lines tell a bot from a person with an IP', () => {
	const bot = fmtLine(at(`"Rip<2><BOT><>" connected, address "(unknown)"`));
	assert.deepEqual(bot.note, { k: 'bot' });
	const human = fmtLine(at(`"Ariel<12><[U:1:123]><>" connected, address "186.104.88.80:27005"`));
	assert.deepEqual(human.note, { k: 'logConnected', v: '186.104.88.80' });
});

test('chat becomes a say line and cannot be spoofed into a kill', () => {
	const f = fmtLine(at(`"Ana<3><[U:1:7]><CT>" say_team "x" killed "y"`));
	assert.equal(f.kind, 'say');
	assert.deepEqual([f.a.name, f.a.team, f.teamOnly, f.text], ['Ana', 'ct', true, 'x" killed "y']);
});

test('console say keeps the text', () => {
	const f = fmtLine(at(`"Console<0>" say "hola"`));
	assert.deepEqual([f.kind, f.a.name, f.text], ['say', 'Console', 'hola']);
});

test('steam profile url from a [U:1:N] id', () => {
	assert.equal(steamProfileUrl('[U:1:123]'), 'https://steamcommunity.com/profiles/76561197960265851');
	assert.equal(steamProfileUrl('BOT'), null);
	assert.equal(steamProfileUrl(undefined), null);
});
