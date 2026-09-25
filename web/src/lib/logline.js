// Notes come back as { k, v } so the view can translate them.
// Log lines come straight from the game server, which is verbose and stamps
// everything in UTC: "Shark<13><BOT><TERRORIST>" [-744 243 64] killed ... with "glock".
// Coordinates, userids and the steamid say nothing to a human watching a match.
const P = String.raw`"(.*?)<\d+><[^>]*>(?:<([^>]*)>)?"`;
const POS = String.raw`(?: \[-?\d+ -?\d+ -?\d+\])?`;
const reLine = /^(\d{2})\/(\d{2})\/(\d{4}) - (\d{2}):(\d{2}):(\d{2})\.\d{3} - (.*)$/;
const reKill = new RegExp(String.raw`^${P}${POS} killed ${P}${POS} with "([^"]+)"( \(headshot\))?`);
const reAssist = new RegExp(`^${P} assisted killing ${P}`);
const reSuicide = new RegExp(`^${P}${POS} committed suicide with "([^"]+)"`);
const reConnect = new RegExp(String.raw`^${P} connected, address "([^"]*)"`);
const reEntered = new RegExp(`^${P} entered the game`);
const reDisconn = new RegExp(String.raw`^${P} disconnected \(reason "([^"]*)"\)`);
const reSwitch = new RegExp(`^${P} switched from team <([^>]*)> to <([^>]*)>`);
const reRcon = /^rcon from "[^"]*": command "(.*)"$/;
const reWorld = /^World triggered "([^"]+)"(?: on "([^"]+)")?/;

function team(tag) {
	return tag === 'TERRORIST' ? 't' : tag === 'CT' ? 'ct' : '';
}

function shortReason(r) {
	return r.replace(/^NETWORK_DISCONNECT_/, '').toLowerCase();
}

export function fmtLine(line) {
	const m = reLine.exec(line);
	if (!m) return { kind: '', t: '', text: line };
	const [, mo, d, y, H, M, S, rest] = m;
	// The game server stamps in UTC; show it in the viewer's clock like the chat does.
	const t = new Date(Date.UTC(+y, +mo - 1, +d, +H, +M, +S)).toLocaleTimeString('es-CL', { hour12: false });

	let x;
	if ((x = reKill.exec(rest)))
		return {
			kind: 'kill',
			t,
			a: { name: x[1], team: team(x[2]) },
			b: { name: x[3], team: team(x[4]) },
			weapon: x[5],
			hs: !!x[6]
		};
	if ((x = reAssist.exec(rest)))
		return {
			kind: 'assist',
			t,
			a: { name: x[1], team: team(x[2]) },
			b: { name: x[3], team: team(x[4]) }
		};
	if ((x = reSuicide.exec(rest)))
		return { kind: 'kill', t, a: { name: x[1], team: team(x[2]) }, weapon: x[3], self: true };
	if ((x = reConnect.exec(rest)))
		return {
			kind: 'conn',
			t,
			sign: '+',
			a: { name: x[1], team: team(x[2]) },
			// Bots connect from "(unknown)"; for people the port is noise, the IP is not.
			note: x[3] === '(unknown)' ? { k: 'bot' } : { k: 'logConnected', v: x[3].split(':')[0] }
		};
	if ((x = reEntered.exec(rest)))
		return { kind: 'conn', t, sign: '+', a: { name: x[1], team: team(x[2]) }, note: { k: 'logEntered' } };
	if ((x = reDisconn.exec(rest)))
		return {
			kind: 'conn',
			t,
			sign: '−',
			a: { name: x[1], team: team(x[2]) },
			note: { v: shortReason(x[3]) }
		};
	if ((x = reSwitch.exec(rest)))
		return {
			kind: 'conn',
			t,
			sign: '»',
			a: { name: x[1], team: team(x[4]) },
			note: x[4] === 'Unassigned' ? { k: 'logNoTeam' } : { k: 'logToTeam', v: x[4] === 'CT' ? 'CT' : 'T' }
		};
	if ((x = reRcon.exec(rest))) return { kind: 'rcon', t, text: x[1] };
	if ((x = reWorld.exec(rest)))
		return { kind: 'world', t, text: x[2] ? `${x[1]} · ${x[2]}` : x[1] };
	return { kind: '', t, text: rest };
}
