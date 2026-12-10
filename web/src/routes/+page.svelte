<script>
	import { onMount } from 'svelte';
		import { slide, fade } from 'svelte/transition';
	import { fmtLine, steamProfileUrl } from '#lib/logline.js';
	import { t, setLang, currentLang } from '#lib/i18n.svelte.js';

	let token = $state('');
	let tokenInput = $state('');
	let connected = $state(false);
	let game = $state({ map: '', game_state: '', score_ct: '', score_t: '', players: [], roster: [] });
	let lines = $state([]);
	let chat = $state([]);
	let cmd = $state('');
	let consoleLog = $state([]);
	let autoscroll = $state(true);
	let logFilter = $state('');
	const shown = $derived(
		logFilter.trim() ? lines.filter((l) => l.toLowerCase().includes(logFilter.trim().toLowerCase())) : lines
	);
	let tab = $state('log');
	let meta = $state({ quick_commands: [], maps: [], next_map: null, recent_maps: [] });
	let bansList = $state([]);
	let servers = $state([]);
	let sel = $state('');
	let form = $state(null); // server being added or edited, null = form closed
	let formError = $state('');
	let serversLoaded = $state(false);
	let welcomed = false;
	let settings = $state(null); // { ingest_base_url, error, saved } while the settings form is open
	let gotMeta = $state(false);
	let gotStream = $state(false);

	// Animations are a nicety: someone who asked the OS for less motion gets none.
	function dur(ms) {
		const reduce = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
		return { duration: reduce ? 0 : ms };
	}
	let stats = $state(null);
	let statsError = $state('');
	let sayMsg = $state('');
	let banSteamId = $state('');
	let banReason = $state('');
	let logBox = $state(null);
	let chatBox = $state(null);
	let consoleBox = $state(null);

	let es = null;

	const roster = $derived(game.roster ?? []);
	const hasRoster = $derived(roster.length > 0);
	const server = $derived(servers.find((s) => s.id === sel) ?? null);
	// A GunGame server gets the stats tab and the map list; a generic one only what
	// every CS2 server has. The map list still shows if that server configured one.
	const isGunGame = $derived(server?.kind === 'gungame');
	const hasMaps = $derived((meta.maps ?? []).length > 0);
	const mapsOut = $derived((meta.maps ?? []).filter((m) => m.state === 'off').length);
	const mapsIn = $derived((meta.maps ?? []).length - mapsOut);
	// A server is 'loading' until both halves arrived: the map list and buttons
	// come from /meta, the roster and log from the event stream.
	const loading = $derived(!!sel && (!gotMeta || !gotStream));

	function connect() {
		if (!token || !sel) return;
		localStorage.setItem('cs2watch_token', token);
		es?.close();
		es = new EventSource(`/events?server=${encodeURIComponent(sel)}&token=${encodeURIComponent(token)}`);
		es.onopen = () => (connected = true);
		es.onerror = () => (connected = false); // EventSource retries on its own
		es.onmessage = (e) => {
			const ev = JSON.parse(e.data);
			if (ev.type === 'snapshot') {
				gotStream = true;
				game = ev.data.state ?? game;
				lines = ev.data.lines ?? [];
				chat = ev.data.chat ?? [];
			} else if (ev.type === 'lines') {
				lastLineAt = Date.now();
				lines.push(...ev.data);
				if (lines.length > 2000) lines = lines.slice(-2000);
			} else if (ev.type === 'state') {
				ev.data.players ??= game.players;
				ev.data.roster ??= game.roster;
				game = ev.data;
			} else if (ev.type === 'players') {
				game.players = ev.data ?? [];
			} else if (ev.type === 'roster') {
				game.roster = ev.data ?? [];
			} else if (ev.type === 'chat') {
				chat.push(ev.data);
				if (chat.length > 200) chat = chat.slice(-200);
			}
		};
		fetchMeta();
	}

	// Switching servers throws away everything that belonged to the previous one:
	// its log, its chat and its roster would be nonsense next to the new server's.
	function selectServer(id) {
		if (id === sel) return;
		sel = id;
		localStorage.setItem('cs2watch_server', id);
		gotMeta = false;
		gotStream = false;
		lines = [];
		lastLineAt = 0;
		chat = [];
		stats = null;
		bansList = [];
		game = { map: '', game_state: '', score_ct: '', score_t: '', players: [], roster: [] };
		meta = { quick_commands: [], maps: [], next_map: null, recent_maps: [] };
		connect();
		if (tab === 'bans') loadBans();
		if (tab === 'stats') loadStats();
	}

	async function fetchMeta() {
		if (!sel) return;
		try {
			const r = await fetch(`/api/s/${sel}/meta`, { headers: { Authorization: `Bearer ${token}` } });
			if (r.ok) {
				meta = await r.json();
				gotMeta = true;
			}
		} catch {}
	}

	async function loadServers() {
		if (!token) return;
		try {
			const r = await fetch('/api/servers', { headers: { Authorization: `Bearer ${token}` } });
			if (!r.ok) {
				serversLoaded = false; // the token is wrong: show the sign-in field again
				return;
			}
			servers = await r.json();
			serversLoaded = true;
			if (!servers.length && !welcomed) {
				welcomed = true; // first run: land on the form instead of an empty table
				openForm(null);
			}
			if (!servers.some((s) => s.id === sel)) {
				const saved = localStorage.getItem('cs2watch_server');
				selectServer(servers.some((s) => s.id === saved) ? saved : (servers[0]?.id ?? ''));
			}
		} catch {}
	}

	async function openSettings() {
		settings = { ingest_base_url: '', error: '', saved: false };
		try {
			const r = await fetch('/api/settings', { headers: { Authorization: `Bearer ${token}` } });
			if (r.ok) settings.ingest_base_url = (await r.json()).ingest_base_url ?? '';
		} catch {}
	}

	async function saveSettings(e) {
		e.preventDefault();
		settings.error = '';
		settings.saved = false;
		try {
			const r = await fetch('/api/settings', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
				body: JSON.stringify({ ingest_base_url: settings.ingest_base_url })
			});
			const j = await r.json();
			if (j.ok) settings.saved = true;
			else settings.error = j.error ?? String(r.status);
		} catch (err) {
			settings.error = err.message;
		}
	}

	function openForm(s) {
		formError = '';
		form = s
			? { ...s, rcon_password: '', mysql_dsn: '', editing: true }
			: { id: '', name: '', game_server: '', rcon_password: '', kind: 'generic', maps_command: '', mysql_dsn: '' };
	}

	async function saveServer(e) {
		e.preventDefault();
		formError = '';
		try {
			const r = await fetch('/api/servers', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
				body: JSON.stringify(form)
			});
			const j = await r.json();
			if (!j.ok) {
				formError = j.error ?? String(r.status);
				return;
			}
			form = null;
			await loadServers();
		} catch (err) {
			formError = err.message;
		}
	}

	async function deleteServer(s) {
		if (!confirm(t('confirmDeleteServer', s.name || s.id))) return;
		await fetch(`/api/servers/${s.id}`, {
			method: 'DELETE',
			headers: { Authorization: `Bearer ${token}` }
		}).catch(() => {});
		form = null;
		if (s.id === sel) sel = '';
		await loadServers();
	}

	function saveToken(e) {
		e.preventDefault();
		token = tokenInput.trim();
		loadServers();
	}

	async function run(command) {
		if (!command) return '';
		let output;
		try {
			const r = await fetch(`/api/s/${sel}/rcon`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
				body: JSON.stringify({ command })
			});
			const j = await r.json();
			output = j.ok ? j.output : `error: ${j.error ?? r.status}`;
		} catch (err) {
			output = `error: ${err.message}`;
		}
		consoleLog.push({ command, output });
		return output;
	}

	function send(e) {
		e.preventDefault();
		const command = cmd.trim();
		cmd = '';
		histPos = -1;
		if (command && cmdHistory[0] !== command) cmdHistory = [command, ...cmdHistory].slice(0, 50);
		run(command);
	}

	// Up/Down walk the commands already sent, like a shell.
	let cmdHistory = $state([]);
	let histPos = -1;
	function histKey(e) {
		if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
		const next = histPos + (e.key === 'ArrowUp' ? 1 : -1);
		if (next < -1 || next >= cmdHistory.length) return;
		e.preventDefault();
		histPos = next;
		cmd = next === -1 ? '' : cmdHistory[next];
	}

	// Inline confirmation instead of native dialogs: { kind: 'kick'|'ban'|'cmd', ... }
	let pending = $state(null);
	let pendingReason = $state('');
	const RISKY = /^(bot_kick|mp_restartgame|changelevel|quit)/;

	function ask(next) {
		pending = next;
		pendingReason = '';
	}

	// Player menu, opened by right-click on a row or by its ⋯ button (keyboard, touch).
	let menu = $state(null); // { p, x, y }
	let menuEl = $state(null);
	function openMenu(e, p) {
		e.preventDefault();
		e.stopPropagation();
		const r = e.currentTarget.getBoundingClientRect();
		const byMouse = e.type === 'contextmenu';
		menu = {
			p,
			x: Math.min(byMouse ? e.clientX : r.left, innerWidth - 240),
			y: Math.min(byMouse ? e.clientY : r.bottom, innerHeight - 190)
		};
	}
	function pick(next) {
		ask(next);
		menu = null;
	}
	$effect(() => {
		if (menu) menuEl?.querySelector('button')?.focus();
	});

	// Feeds the status bar's "last log N s ago".
	let lastLineAt = $state(0);
	let now = $state(Date.now());
	$effect(() => {
		const id = setInterval(() => (now = Date.now()), 1000);
		return () => clearInterval(id);
	});
	function ago(ms) {
		const s = Math.max(0, Math.round((now - ms) / 1000));
		return s < 60 ? `${s} s` : `${Math.floor(s / 60)} min`;
	}

	function kick(p) {
		run(`kickid ${p.userid}`);
		pending = null;
	}

	function quick(qc) {
		if (RISKY.test(qc.command)) ask({ kind: 'cmd', qc });
		else run(qc.command);
	}

	$effect(() => {
		document.documentElement.lang = currentLang();
	});

	async function api(path, body) {
		const r = await fetch(`/api/s/${sel}${path}`, {
			method: body ? 'POST' : 'GET',
			headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
			body: body ? JSON.stringify(body) : undefined
		});
		return r.ok ? r.json() : Promise.reject(new Error(String(r.status)));
	}

	async function loadBans() {
		try {
			bansList = (await api('/bans')) ?? [];
		} catch {}
	}

	async function loadStats() {
		statsError = '';
		try {
			const d = await api('/stats');
			if (d.ok) stats = d;
			else statsError = d.error ?? 'no data';
		} catch (err) {
			statsError = err.message;
		}
	}

	function mins(seconds) {
		return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
	}

	async function ban(p, reason) {
		pending = null;
		try {
			await api('/bans', { steamid: p.steamid, name: p.name, reason });
			consoleLog.push({ command: `ban ${p.name}`, output: `banned ${p.steamid}` });
			loadBans();
		} catch (err) {
			consoleLog.push({ command: `ban ${p.name}`, output: `error: ${err.message}` });
		}
	}

	async function manualBan(e) {
		e.preventDefault();
		const steamid = banSteamId.trim();
		if (!steamid) return;
		try {
			await api('/bans', { steamid, reason: banReason.trim() });
			banSteamId = '';
			banReason = '';
			loadBans();
		} catch (err) {
			alert(`error: ${err.message}`);
		}
	}

	async function unban(steamid) {
		if (!confirm(t('unbanPrompt', steamid))) return;
		await api('/unban', { steamid }).catch(() => {});
		loadBans();
	}

	function sendSay(e) {
		e.preventDefault();
		const msg = sayMsg.trim();
		sayMsg = '';
		if (msg) run(`say ${msg}`);
	}

	function copySid(sid) {
		navigator.clipboard?.writeText(sid);
	}

	// Log notes arrive as { k, v }: k is a translation key, v a name the server gave us.
	function noteText(n) {
		if (!n) return '';
		if (!n.k) return n.v ?? '';
		return n.v ? t(n.k, n.v) : t(n.k);
	}

	function toggleLang() {
		setLang(currentLang() === 'es' ? 'en' : 'es');
	}

	function openTab(tabName) {
		tab = tabName;
		if (tabName === 'bans') loadBans();
		if (tabName === 'stats') loadStats();
	}

	// Workshop maps need host_workshop_map; the stock ar_* ones only answer to changelevel.
	function changeMap(m) {
		if (!confirm(t('confirmChange', m.name))) return;
		run(m.workshop_id ? `host_workshop_map ${m.workshop_id}` : `changelevel ${m.name}`);
	}

	// GG1MapChooser's setnextmap: the vote at the end of the match still overrides it.
	function setNextMap(m) {
		run(`setnextmap ${m.name}`);
		setTimeout(fetchMeta, 500); // the cvar is set a beat after the command lands
	}

	// GGExtras moves the map between GGMCmaps.json and GGMCmaps.disabled.json. The one being
	// played only leaves at the next map change; the next map has to be swapped first.
	async function toggleMap(m) {
		if (m.state) {
			await run(`ggx_map_on ${m.name}`);
			return fetchMeta();
		}
		await fetchMeta(); // next_map is polled once a minute; decide on a fresh one
		if (m.name === meta.next_map) return alert(t('mapIsNext', m.name));
		if (!confirm(t(m.name === game.map ? 'confirmOffCurrent' : 'confirmOff', m.name))) return;
		const out = await run(`ggx_map_off ${m.name}`);
		await fetchMeta();
		if (!meta.maps.some((x) => x.name === m.name && x.state)) alert(out); // refused: say why
	}

	function hsPct(p) {
		return p.frags > 0 ? Math.round((p.hs / p.frags) * 100) + '%' : '—';
	}

	function fmtDuration(s) {
		const m = Math.floor(s / 60);
		return m >= 60 ? `${Math.floor(m / 60)}h${String(m % 60).padStart(2, '0')}` : `${m}m`;
	}

	$effect(() => {
		void shown.length;
		void tab;
		if (autoscroll && logBox) logBox.scrollTop = logBox.scrollHeight;
	});

	$effect(() => {
		void chat.length;
		void tab;
		if (chatBox) chatBox.scrollTop = chatBox.scrollHeight;
	});

	$effect(() => {
		void consoleLog.length;
		if (consoleBox) consoleBox.scrollTop = consoleBox.scrollHeight;
	});

	onMount(() => {
		// First run: the server prints a link with the token after "#", which never leaves the browser.
		const hashed = /^#token=(.+)$/.exec(location.hash);
		if (hashed) {
			try {
				localStorage.setItem('cs2watch_token', decodeURIComponent(hashed[1]));
			} catch {}
			// The router rewrites the URL while it starts, so wait for it before hiding the token.
			setTimeout(() => history.replaceState(history.state, '', location.pathname + location.search), 500);
		}
		token = localStorage.getItem('cs2watch_token') ?? '';
		if (token) loadServers(); // picks a server, which connects the stream
		const listTimer = setInterval(loadServers, 5000); // ping, players and map of every server
		const metaTimer = setInterval(() => token && fetchMeta(), 60000); // map pool can change server-side
		return () => {
			es?.close();
			clearInterval(listTimer);
			clearInterval(metaTimer);
		};
	});
</script>

<svelte:head><title>cs2-watch</title></svelte:head>

<div class="app">
	<header>
		<span class="brand">cs2-watch</span>
		<span class="dot" class:on={connected} role="img" aria-label={connected ? t('statusOn') : t('statusOff')}></span>
		{#if connected || game.map}
			{#if server}<span class="ip">{server.name || server.hostname || server.addr}</span>{/if}
			<span class="map">{game.map || server?.map || '—'}</span>
			<span class="phase">{game.game_state || '—'}</span>
			<span class="score"><b class="ct">CT {game.score_ct || 0}</b> : <b class="t">{game.score_t || 0} T</b></span>
			<span class="count">{hasRoster ? roster.length : (game.players ?? []).length} {t('players')}{#if hasRoster && roster.some((p) => p.bot)} · {roster.filter((p) => !p.bot).length} {t('humans')} / {roster.filter((p) => p.bot).length} {t('bots')}{/if}</span>
		{/if}
		{#if !connected && !serversLoaded}
			<form class="tokenform" onsubmit={saveToken}>
				<input type="password" placeholder={t('authToken')} bind:value={tokenInput} />
				<button>{t('connect')}</button>
			</form>
		{/if}
		<label class="scroll"><input type="checkbox" bind:checked={autoscroll} /> {t('autoscroll')}</label>
		<span class="links">
			<button class="langbtn" onclick={toggleLang} title="español / english">{currentLang() === 'es' ? 'EN' : 'ES'}</button>
			<a href="https://github.com/arieladasme/cs2-watch" target="_blank" rel="noopener">GitHub</a>
			<a href="https://ko-fi.com/waha_" target="_blank" rel="noopener" title={t('support')}>🍺</a>
		</span>
	</header>

	{#if token}
		<table class="servers">
			<thead>
				<tr>
					<th>{t('srvName')}</th>
					<th>{t('srvAddr')}</th>
					<th>{t('srvKind')}</th>
					<th>{t('maps')}</th>
					<th class="num">{t('players')}</th>
					<th class="num">{t('srvPing')}</th>
					<th></th>
				</tr>
			</thead>
			<tbody>
				{#each servers as s}
					<tr
						class:selected={s.id === sel}
						tabindex="0"
						aria-current={s.id === sel}
						onclick={() => selectServer(s.id)}
						onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && e.target === e.currentTarget && (e.preventDefault(), selectServer(s.id))}
					>
						<td class="name">
							<span class="dot" class:on={s.online}></span>
							{s.name || s.hostname || s.id}
						</td>
						<td class="mono">{s.addr}</td>
						<td><span class="kind">{s.kind === 'gungame' ? 'gungame' : t('srvGeneric')}</span></td>
						<td class="mono">{s.online ? s.map : '—'}</td>
						<td class="num">{s.online ? `${s.players}/${s.max_players}` : '—'}</td>
						<td class="num">{s.online ? `${s.ping_ms} ms` : t('srvOffline')}</td>
						<td class="acts">
							<button class="mapbtn" title={t('srvEdit')} onclick={(e) => (e.stopPropagation(), openForm(s))}>✎</button>
						</td>
					</tr>
				{:else}
					<tr><td colspan="7" class="empty">{t('srvNone')}</td></tr>
				{/each}
			</tbody>
		</table>
		<div class="actions">
			{#if pending?.kind === 'cmd'}
				<span class="confirm" role="alert">
					{t('confirmRun', pending.qc.label_key ? t(pending.qc.label_key) : pending.qc.label)}
					<button class="danger" onclick={() => (run(pending.qc.command), (pending = null))}>{t('yes')}</button>
					<button onclick={() => (pending = null)}>{t('no')}</button>
				</span>
			{:else}
				{#each meta.quick_commands ?? [] as qc}
					<button onclick={() => quick(qc)}>{qc.label_key ? t(qc.label_key) : qc.label}</button>
				{/each}
			{/if}
			<span class="sep"></span>
			<button onclick={() => openForm(null)}>{t('srvAdd')}</button>
			<button onclick={openSettings}>{t('settings')}</button>
		</div>
	{/if}

	{#if form}
		<form class="srvform" onsubmit={saveServer} transition:slide={dur(160)}>
			{#if !servers.length && serversLoaded}<p class="welcome">{t('welcome')}</p>{/if}
			<label>{t('srvId')}<input bind:value={form.id} readonly={form.editing} placeholder="my-server" /><small>{t('hintId')}</small></label>
			<label>{t('srvName')}<input bind:value={form.name} placeholder="My server" /></label>
			<label>{t('srvAddr')}<input bind:value={form.game_server} placeholder="192.168.1.50:27015" /><small>{t('hintAddr')}</small></label>
			<label>
				{t('srvRcon')}
				<input type="password" bind:value={form.rcon_password} placeholder={form.editing ? t('srvKeep') : ''} />
				<small>{t('hintRcon')}</small>
			</label>
			<label>
				{t('srvKind')}
				<select bind:value={form.kind}>
					<option value="generic">{t('srvGeneric')}</option>
					<option value="gungame">gungame</option>
				</select>
				<small>{t('hintKind')}</small>
			</label>
			<label>{t('srvMapsCommand')}<input bind:value={form.maps_command} placeholder="ggx_maps" /></label>
			<label>
				{t('srvDsn')}
				<input type="password" bind:value={form.mysql_dsn} placeholder={form.editing ? t('srvKeep') : 'user:pass@tcp(host:3306)/db'} />
			</label>
			<div class="srvformacts">
				<button>{t('srvSave')}</button>
				<button type="button" onclick={() => (form = null)}>{t('srvCancel')}</button>
				{#if form.editing}
					<button type="button" class="danger" onclick={() => deleteServer(form)}>{t('srvDelete')}</button>
				{/if}
				{#if formError}<span class="srverror">{formError}</span>{/if}
			</div>
		</form>
	{/if}

	{#if settings}
		<form class="srvform" onsubmit={saveSettings} transition:slide={dur(160)}>
			<label class="wide">
				{t('ingestUrl')}
				<input bind:value={settings.ingest_base_url} placeholder="http://127.0.0.1:8080" />
				<small>{t('ingestHint')}</small>
			</label>
			<div class="srvformacts">
				<button>{t('srvSave')}</button>
				<button type="button" onclick={() => (settings = null)}>{t('srvCancel')}</button>
				{#if settings.error}<span class="srverror">{settings.error}</span>{/if}
				{#if settings.saved}<span class="srvok">{t('srvSaved')}</span>{/if}
			</div>
		</form>
	{/if}

	{#if loading}
		<div class="loadingbar" transition:fade={dur(140)}>{t('loadingServer')}</div>
	{/if}

	<main>
		<aside>
			{#if hasRoster}
				<table>
					<thead><tr><th>{t('player')}</th><th class="num">K</th><th class="num">D</th><th class="num">A</th><th class="num">HS</th><th class="num">{t('ping')}</th><th></th></tr></thead>
					<tbody>
						{#each roster as p}
							<tr oncontextmenu={(e) => openMenu(e, p)}>
								<td class="name" title="A: {p.assists} · HS: {hsPct(p)}{p.addr ? ' · ' + p.addr.split(':')[0] : ''}">
									<div class={p.team === 'TERRORIST' ? 't' : p.team === 'CT' ? 'ct' : ''}>{p.bot ? '[BOT] ' : ''}{p.name}</div>
									{#if !p.bot && p.steamid}
										<button class="sid" title={t('copySteamId')} onclick={() => copySid(p.steamid)}>{p.steamid}</button>
									{/if}
								</td>
								<td class="num">{p.frags}</td>
								<td class="num">{p.deaths}</td>
								<td class="num dim">{p.assists}</td>
								<td class="num dim">{hsPct(p)}</td>
								<td class="num">{p.bot ? '—' : p.ping}</td>
								<td class="acts">
									<button class="morebtn" aria-haspopup="menu" aria-label={t('playerActions', p.name)} onclick={(e) => openMenu(e, p)}>⋯</button>
								</td>
							</tr>
							{#if pending && pending.kind !== 'cmd' && pending.id === p.userid}
								<tr class="confirmrow">
									<td colspan="7">
										<div role="alert">
											{t(pending.kind === 'ban' ? 'confirmBan' : 'confirmKick', p.name)}
											{#if pending.kind === 'ban'}
												<input class="reason" placeholder={t('banReason')} bind:value={pendingReason} />
											{/if}
											<button class="danger" onclick={() => (pending.kind === 'ban' ? ban(p, pendingReason) : kick(p))}>{t('yes')}</button>
											<button onclick={() => (pending = null)}>{t('no')}</button>
										</div>
									</td>
								</tr>
							{/if}
						{/each}
					</tbody>
				</table>
			{:else}
				<table>
					<thead><tr><th>{t('player')}</th><th>{t('score')}</th><th>{t('time')}</th></tr></thead>
					<tbody>
						{#each game.players ?? [] as p}
							<tr><td>{p.name || '(bot)'}</td><td class="num">{p.score}</td><td>{fmtDuration(p.duration_s)}</td></tr>
						{:else}
							<tr><td colspan="3" class="empty">{t('noPlayers')}</td></tr>
						{/each}
					</tbody>
				</table>
			{/if}

			{#if hasMaps}
				<div class="maphead">
					<span>{t('maps')} · {mapsIn}{mapsOut ? ` · ${t('mapsOff', mapsOut)}` : ''}</span>
				</div>
				<table class="maps">
					<tbody>
						{#each meta.maps as m}
							<tr
								class:current={m.name === game.map}
								class:played={m.name !== game.map && (meta.recent_maps ?? []).includes(m.name)}
								class:off={m.state === 'off'}
								class:pending={m.state === 'pending'}
							>
								<td
									class="name"
									title={m.state === 'off' ? t('offMap') : m.state === 'pending' ? t('pendingMap') : m.workshop_id ? t('workshopMap', m.workshop_id) : t('builtinMap')}
								>{m.name}</td>
								<td class="acts">
									{#if m.state !== 'off'}
										<button class="mapbtn" title={t('changeNow')} onclick={() => changeMap(m)}>▶</button>
										<button
											class="mapbtn"
											class:isnext={m.name === meta.next_map}
											title={m.name === meta.next_map ? t('alreadyNext') : t('setNext')}
											onclick={() => setNextMap(m)}>»</button>
									{/if}
									<button
										class="mapbtn"
										title={m.state === 'off' ? t('restoreMap') : m.state === 'pending' ? t('keepMap') : t('removeMap')}
										onclick={() => toggleMap(m)}>{m.state ? '+' : '✕'}</button>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			{/if}
		</aside>

		<section class="right">
			<nav class="tabs">
				<button class:active={tab === 'log'} onclick={() => openTab('log')}>{t('tabLog')}</button>
				<button class:active={tab === 'chat'} onclick={() => openTab('chat')}>{t('tabChat')} {chat.length ? `(${chat.length})` : ''}</button>
				<button class:active={tab === 'bans'} onclick={() => openTab('bans')}>{t('tabBans')} {bansList.length ? `(${bansList.length})` : ''}</button>
				{#if isGunGame}
					<button class:active={tab === 'stats'} onclick={() => openTab('stats')}>{t('tabStats')}</button>
				{/if}
				{#if tab === 'log'}
					<input class="logfilter" type="search" placeholder={t('filterLog')} aria-label={t('filterLog')} bind:value={logFilter} />
				{/if}
			</nav>
			{#if tab === 'log'}
				<div class="log" role="log" aria-live="off" aria-label={t('tabLog')} bind:this={logBox}>
					{#each shown as line}
						{@const f = fmtLine(line)}
						{#if f.kind !== 'assist'}
						<div class="line {f.kind}" title={line}>
							{#if f.t}<span class="ts">{f.t}</span>{/if}
							{#if f.kind === 'kill'}
								<span class={f.a.team}>{f.a.name}</span>
								<span class="weap">{f.self ? '☠' : ''}{f.weapon}{f.hs ? ' ⌖' : ''}</span>
								{#if f.b}<span class={f.b.team}>{f.b.name}</span>{/if}
							{:else if f.kind === 'say'}
								<span class="sign">“</span>
								<span class={f.a.team}>{f.a.name}</span>{f.teamOnly ? ` (${t('teamChat')})` : ''}<span class="sign">:</span>
								<span class="msg">{f.text}</span>
							{:else if f.kind === 'conn'}
								<span class="sign">{f.sign}</span>
								<span class={f.a.team}>{f.a.name}</span>
								<span class="note">{noteText(f.note)}</span>
							{:else if f.kind === 'rcon'}
								<span class="sign">»</span><span class="note">{f.text}</span>
							{:else if f.kind === 'world'}
								<span class="sign">●</span><span class="note">{f.text}</span>
							{:else}
								<span class="note">{f.text}</span>
							{/if}
						</div>
						{/if}
					{/each}
				</div>
			{:else if tab === 'chat'}
				<div class="log chatlog" role="log" aria-live="polite" aria-label={t('tabChat')} bind:this={chatBox}>
					{#each chat as c}
						<div class="line">
							{#if c.time}<span class="ts">{c.time}</span>{/if}
							<span class={c.team === 'TERRORIST' ? 't' : c.team === 'CT' ? 'ct' : ''}>{c.name}</span
							>{c.team_only ? ' (team)' : ''}: <span class="msg">{c.msg}</span>
						</div>
					{:else}
						<div class="empty">{t('noChat')}</div>
					{/each}
				</div>
				<form class="sayform" onsubmit={sendSay}>
					<input placeholder={t('sayPlaceholder')} bind:value={sayMsg} />
					<button>{t('say')}</button>
				</form>
			{:else if tab === 'stats'}
				<div class="log statspane">
					{#if statsError}
						<div class="empty">{t('statsError', statsError)}</div>
					{:else if !stats}
						<div class="empty">{t('loading')}</div>
					{:else}
						<h3>{t('topMaps')}</h3>
						<table>
							<thead><tr><th>{t('maps')}</th><th>{t('matches')}</th><th>{t('avgLength')}</th><th>{t('maxHumans')}</th><th>{t('lastPlayed')}</th></tr></thead>
							<tbody>
								{#each stats.maps as m}
									<tr>
										<td>{m.map}</td>
										<td>{m.matches}</td>
										<td>{mins(m.avg_seconds)}</td>
										<td>{m.max_humans}</td>
										<td>{m.last}</td>
									</tr>
								{:else}
									<tr><td colspan="5" class="empty">{t('noMatches')}</td></tr>
								{/each}
							</tbody>
						</table>

						<h3>{t('allTimeWins')}</h3>
						<table>
							<thead><tr><th>{t('player')}</th><th>{t('wins')}</th></tr></thead>
							<tbody>
								{#each stats.top as t}
									<tr><td>{t.name}</td><td>{t.wins}</td></tr>
								{:else}
									<tr><td colspan="2" class="empty">{t('noWins')}</td></tr>
								{/each}
							</tbody>
						</table>

						<h3>{t('lastMatches')}</h3>
						<table>
							<thead><tr><th>{t('maps')}</th><th>{t('winner')}</th><th>{t('length')}</th><th>{t('humans')}</th><th>{t('bots')}</th><th>{t('ended')}</th></tr></thead>
							<tbody>
								{#each stats.recent as m}
									<tr>
										<td>{m.map}</td>
										<td>{m.winner || '—'}</td>
										<td>{mins(m.seconds)}</td>
										<td>{m.humans}</td>
										<td>{m.bots}</td>
										<td>{m.ended}</td>
									</tr>
								{:else}
									<tr><td colspan="6" class="empty">{t('noMatches')}</td></tr>
								{/each}
							</tbody>
						</table>
					{/if}
				</div>
			{:else}
				<div class="log banspane">
					<form class="banform" onsubmit={manualBan}>
						<input placeholder={t('banSteamId')} bind:value={banSteamId} />
						<input placeholder={t('banReason')} bind:value={banReason} />
						<button>{t('banOffline')}</button>
					</form>
					<table>
						<thead><tr><th>{t('name')}</th><th>steamid</th><th>{t('banIp')}</th><th>{t('banReason')}</th><th>{t('banDate')}</th><th></th></tr></thead>
						<tbody>
							{#each bansList as b}
								<tr>
									<td>{b.name || '—'}</td>
									<td><button class="sid" onclick={() => copySid(b.steamid)}>{b.steamid}</button></td>
									<td>{b.ip ? b.ip.split(':')[0] : '—'}</td>
									<td>{b.reason || '—'}</td>
									<td>{new Date(b.created_at).toLocaleString()}</td>
									<td><button class="kickbtn" onclick={() => unban(b.steamid)}>{t('unban')}</button></td>
								</tr>
							{:else}
								<tr><td colspan="6" class="empty">{t('noBans')}</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>
	</main>

	<footer>
		<div class="console" bind:this={consoleBox}>
			{#each consoleLog as entry}
				<div class="cmd">&gt; {entry.command}</div>
				<pre>{entry.output}</pre>
			{/each}
		</div>
		<form onsubmit={send}>
			<input placeholder={t('rconPlaceholder')} bind:value={cmd} onkeydown={histKey} />
			<button>{t('send')}</button>
		</form>
	</footer>
	<div class="statusbar">
		<span><span class="dot" class:on={connected}></span> {connected ? t('statusOn') : t('statusOff')}</span>
		{#if game.map || server?.map}<span class="hl">{game.map || server.map}</span>{/if}
		{#if game.game_state}<span>{game.game_state}</span>{/if}
		{#if server?.online}
			<span>{server.players}/{server.max_players} {t('players')}</span>
			<span>{t('srvPing')} {server.ping_ms} ms</span>
		{/if}
		{#if lastLineAt}<span>{t('lastLog', ago(lastLineAt))}</span>{/if}
	</div>
</div>

<svelte:window
	onclick={(e) => menu && !menuEl?.contains(e.target) && (menu = null)}
	onkeydown={(e) => menu && e.key === 'Escape' && (menu = null)}
	onresize={() => (menu = null)}
/>

{#if menu}
	{@const p = menu.p}
	{@const human = !p.bot && p.steamid}
	<div class="pmenu" role="menu" aria-label={t('playerActions', p.name)} style="left: {menu.x}px; top: {menu.y}px" bind:this={menuEl}>
		<div class="pmhead">{p.name}{#if human} · {p.steamid}{/if}</div>
		<button role="menuitem" onclick={() => pick({ kind: 'kick', id: p.userid })}>{t('kick')}</button>
		{#if human}
			<button role="menuitem" class="bad" onclick={() => pick({ kind: 'ban', id: p.userid })}>{t('ban')}…</button>
			<div class="pmsep"></div>
			<button role="menuitem" onclick={() => (copySid(p.steamid), (menu = null))}>{t('copySid')}</button>
			{#if steamProfileUrl(p.steamid)}
				<a role="menuitem" href={steamProfileUrl(p.steamid)} target="_blank" rel="noopener" onclick={() => (menu = null)}>{t('steamProfile')} ↗</a>
			{/if}
		{/if}
	</div>
{/if}

<style>
	:global(html, body) {
		margin: 0;
		height: 100%;
		background: #101418;
		color: #cdd6dd;
		font-family: 'Cascadia Mono', Consolas, monospace;
		font-size: 13px;
	}
	.app {
		/* Column flex, not a fixed grid: the server list and the server form are
		   rows that come and go, and counting them wrong gave the button bar the
		   leftover height. */
		display: flex;
		flex-direction: column;
		height: 100vh;
		min-height: 0;
	}
	header {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.5rem 0.75rem;
		background: #161c22;
		border-bottom: 1px solid #232b33;
		flex-wrap: wrap;
	}
	.brand { font-weight: bold; color: #e8a33d; }
	.dot { width: 9px; height: 9px; border-radius: 50%; background: #b33; }
	.dot.on { background: #3b3; }
	.ct { color: #6ea8dc; }
	.t { color: #d9a05b; }
	.count, .phase { color: #8a949c; }
	.score { font-size: 17px; font-weight: bold; font-variant-numeric: tabular-nums; }
	.map { font-size: 14px; color: #e8e8e8; }
	.ip { color: #e8e8e8; user-select: all; }
	.tokenform, footer form { display: flex; gap: 0.4rem; flex: 1; }
	.scroll { margin-left: auto; color: #8a949c; user-select: none; }
	.links { display: flex; gap: 0.7rem; }
	.links a { color: #8a949c; text-decoration: none; }
	.links a:hover { color: #e8a33d; }
	.actions {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		padding: 0.35rem 0.75rem;
		background: #12171d;
		border-bottom: 1px solid #232b33;
		flex-wrap: wrap;
	}
	.actions .sep { width: 1px; height: 1.2rem; background: #2a333c; margin: 0 0.3rem; }
	main {
		display: grid;
		grid-template-columns: 400px 1fr;
		flex: 1;
		min-height: 0;
	}
	aside { border-right: 1px solid #232b33; overflow-y: auto; }
	table { width: 100%; border-collapse: collapse; }
	th, td { text-align: left; padding: 0.25rem 0.45rem; border-bottom: 1px solid #1a2128; }
	th {
		position: sticky;
		top: 0;
		z-index: 1;
		background: #161c22;
		color: #aab4bc;
		font-size: 11px;
		font-weight: bold;
		text-transform: uppercase;
		letter-spacing: 0.06em;
		white-space: nowrap;
		border-bottom: 1px solid #2e3842;
		border-right: 1px solid #232b33;
	}
	th:last-child { border-right: none; }
	.num { text-align: right; font-variant-numeric: tabular-nums; }
	.dim { color: #7d8992; }
	.name { max-width: 140px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.kickbtn {
		background: none;
		border: 1px solid #2a333b;
		color: #9aa5ad;
		padding: 0.2rem 0.5rem;
		min-height: 28px;
	}
	.kickbtn:hover { color: #e06c60; }
	.morebtn {
		background: none;
		border: 1px solid transparent;
		color: #9aa5ad;
		padding: 0 0.5rem;
		min-height: 28px;
		min-width: 28px;
	}
	.morebtn:hover { background: #1b222a; border-color: #2a333c; color: #e6edf3; }
	.pmenu {
		position: fixed;
		z-index: 10;
		min-width: 220px;
		padding: 0.25rem 0;
		background: #1b222a;
		border: 1px solid #33404c;
		box-shadow: 0 8px 24px rgba(0, 0, 0, 0.5);
	}
	.pmhead { padding: 0.3rem 0.75rem 0.4rem; color: #8a949c; font-size: 11px; }
	.pmenu button, .pmenu a {
		display: block;
		width: 100%;
		box-sizing: border-box;
		background: none;
		border: none;
		color: #cdd6dd;
		padding: 0.45rem 0.75rem;
		text-align: left;
		text-decoration: none;
		font: inherit;
	}
	.pmenu button:hover, .pmenu a:hover, .pmenu :focus-visible { background: #23415a; }
	.pmenu .bad { color: #e06c60; }
	.pmenu button::first-letter { text-transform: uppercase; }
	.pmsep { height: 1px; background: #2a333c; margin: 0.25rem 0; }
	.statusbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		row-gap: 0.2rem;
		padding: 0.25rem 0.15rem;
		background: #0c1014;
		border-top: 1px solid #232b33;
		color: #8a949c;
		font-size: 12px;
	}
	.statusbar > span { padding: 0 0.6rem; border-right: 1px solid #232b33; white-space: nowrap; }
	.statusbar > span:last-child { border-right: none; }
	.statusbar .hl { color: #cdd6dd; }
	.statusbar .dot { display: inline-block; vertical-align: middle; margin-right: 0.3rem; }
	.confirmrow td { background: #1a1416; color: #e0b0aa; padding: 0.4rem 0.45rem; }
	.confirmrow .reason { width: 9rem; margin: 0 0.4rem; }
	.confirmrow button, .confirm button { margin-left: 0.3rem; min-height: 28px; }
	.confirm { color: #e0b0aa; }
	button.danger { background: #5c2a26; border-color: #8a3d36; }
	button.danger:hover { background: #7a3530; }
	:global(:focus-visible) { outline: 2px solid #e8a33d; outline-offset: 1px; }
	.acts { white-space: nowrap; }
	.servers { border-bottom: 1px solid #232b33; flex: none; }
	/* Hover and selection move, nothing else: this panel is read while a match is
	   running and animated rows would fight with the log scrolling underneath. */
	button, .servers tbody tr, .tabs button, .mapbtn, .langbtn, .sid {
		transition: background-color 120ms ease, color 120ms ease, border-color 120ms ease;
	}
	.tabs button { transition: color 120ms ease, border-color 160ms ease; }
	.line, .maps tr, .statspane tr { transition: background-color 120ms ease; }
	.line:hover, .maps tr:hover, .statspane tbody tr:hover { background: #151b22; }
	/* Narrow windows: roster on top of the log instead of squeezing both. */
	@media (max-width: 900px) {
		main { grid-template-columns: 1fr; grid-template-rows: minmax(0, 40%) minmax(0, 1fr); }
		aside { border-right: none; border-bottom: 1px solid #232b33; }
		.servers th:nth-child(2), .servers td:nth-child(2),
		.servers th:nth-child(3), .servers td:nth-child(3) { display: none; }
	}
	@media (prefers-reduced-motion: reduce) {
		*, *::before, *::after { transition-duration: 0ms !important; animation-duration: 0ms !important; }
	}
	.loadingbar {
		flex: none;
		padding: 0.3rem 0.75rem;
		color: #e8a33d;
		background: #1a1710;
		border-bottom: 1px solid #332a17;
	}
	.servers tbody tr { cursor: pointer; }
	.servers tbody tr:hover { background: #151b22; }
	.servers tr.selected { background: #17202a; }
	.servers tr.selected .name { color: #e6edf3; font-weight: bold; }
	.servers .name { max-width: 260px; }
	.servers .mono { font-size: 12px; color: #9aa4ad; }
	.servers .dot { display: inline-block; margin-right: 0.35rem; }
	.kind {
		font-size: 10px;
		text-transform: uppercase;
		letter-spacing: 0.06em;
		color: #8a949c;
		border: 1px solid #2a333c;
		border-radius: 3px;
		padding: 0.05rem 0.3rem;
	}
	.srvform {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem 0.75rem;
		padding: 0.6rem 0.75rem;
		background: #12171d;
		border-bottom: 1px solid #232b33;
	}
	.srvform label { display: flex; flex-direction: column; gap: 0.15rem; font-size: 11px; color: #8a949c; }
	.srvform input, .srvform select { min-width: 170px; }
	.welcome { flex-basis: 100%; margin: 0 0 0.2rem; color: #e8e8e8; font-size: 13px; }
	.srvform small { color: #7d8992; font-size: 11px; max-width: 22rem; }
	.srvform .wide input { min-width: 22rem; }
	.srvok { color: #98c379; font-size: 12px; align-self: center; }
	.srvformacts { display: flex; align-items: flex-end; gap: 0.5rem; }
	.srvformacts .danger { color: #e06c60; border-color: #5a2f2c; }
	.srverror { color: #e06c60; font-size: 12px; align-self: center; }
	.langbtn {
		background: none;
		border: 1px solid #2a333c;
		color: #8a949c;
		border-radius: 3px;
		cursor: pointer;
		font-family: inherit;
		font-size: 11px;
		padding: 0.1rem 0.35rem;
	}
	.langbtn:hover { color: #e6edf3; border-color: #3b4650; }
	.maphead {
		display: flex;
		justify-content: space-between;
		gap: 0.5rem;
		color: #8a949c;
		background: #101418;
		padding: 0.35rem 0.45rem;
		border-top: 1px solid #232b33;
		border-bottom: 1px solid #1a2128;
	}
	.maphead .nextmap { color: #d9b05b; }
	.maps tr.played .name { color: #d9a05b; }
	.mapbtn.isnext { color: #98c379; border-color: #3f6b46; }
	.maps td { padding: 0.15rem 0.45rem; }
	.maps .name { max-width: 250px; }
	.maps tr.current .name { color: #98c379; }
	.maps tr.off .name { color: #5c6670; text-decoration: line-through; }
	.maps tr.pending .name { font-style: italic; text-decoration: line-through dotted; }
	.mapbtn {
		background: #1b222a;
		border: 1px solid #2a333c;
		color: #9aa4ad;
		border-radius: 3px;
		cursor: pointer;
		padding: 0 0.35rem;
		font-family: inherit;
	}
	.mapbtn:hover { color: #e6edf3; border-color: #3b4650; }
	.sid {
		background: none;
		border: none;
		color: #5a92b8;
		cursor: pointer;
		font-size: 11px;
		padding: 0;
		font-family: inherit;
	}
	.sid:hover { text-decoration: underline; }
	.sayform, .banform { display: flex; gap: 0.4rem; padding: 0.4rem 0.6rem; border-top: 1px solid #232b33; }
	.sayform input, .banform input { flex: 1; }
	.banform { border-top: none; padding: 0 0 0.5rem 0; }
	.banspane table { font-size: 12px; }
	/* Tables here have 2-6 short columns; the global width:100% spread them across
	   the whole panel and left the numbers floating far from their map name. */
	.statspane table { font-size: 12px; margin-bottom: 0.8rem; width: auto; max-width: 760px; }
	.statspane th, .statspane td { padding-right: 1.4rem; white-space: nowrap; }
	.statspane td:not(:first-child), .statspane th:not(:first-child) { text-align: right; }
	.statspane td:first-child { min-width: 190px; }
	.statspane h3 {
		font-size: 12px;
		text-transform: uppercase;
		letter-spacing: 0.08em;
		color: #7d8992;
		margin: 0.9rem 0 0.3rem;
	}
	.statspane h3:first-child { margin-top: 0.2rem; }
	.ts { color: #86919a; margin-right: 0.35rem; }
	.empty { color: #86919a; padding: 0.5rem; }
	.right { display: flex; flex-direction: column; min-height: 0; }
	.tabs { display: flex; align-items: center; border-bottom: 1px solid #232b33; }
	.logfilter { margin-left: auto; margin-right: 0.5rem; width: 14rem; max-width: 40%; padding: 0.2rem 0.45rem; }
	.tabs button {
		background: none;
		border: none;
		border-bottom: 2px solid transparent;
		color: #8a949c;
		padding: 0.35rem 0.9rem;
		cursor: pointer;
		font: inherit;
	}
	.tabs button.active { color: #cdd6dd; border-bottom-color: #e8a33d; }
	.log { flex: 1; overflow-y: auto; padding: 0.4rem 0.6rem; }
	.line { white-space: pre-wrap; word-break: break-all; line-height: 1.45; }
	.line.kill { color: #e06c60; }
	.line .weap { color: #7d8992; margin: 0 0.35rem; }
	.line .sign { color: #86919a; margin-right: 0.3rem; }
	.line .note { color: #8b959d; }
	.line.rcon .note { color: #c678dd; }
	.line.world .note { color: #d9b05b; }
	.line.say .msg { color: #98c379; }
	.line.say { background: #12171d; }
	.line.conn { color: #61afef; }
	.line.rcon { color: #c678dd; }
	.chatlog .msg { color: #98c379; }
	footer { border-top: 1px solid #232b33; background: #14191f; }
	.console { max-height: 180px; overflow-y: auto; padding: 0.3rem 0.6rem; }
	.console .cmd { color: #e8a33d; }
	.console pre { margin: 0 0 0.4rem 0; white-space: pre-wrap; color: #9aa5ad; }
	footer form { padding: 0.4rem 0.6rem; }
	input, select {
		background: #0c1014;
		border: 1px solid #2a333c;
		color: #cdd6dd;
		padding: 0.35rem 0.5rem;
		font: inherit;
	}
	footer input, .tokenform input { flex: 1; }
	button {
		background: #23415a;
		border: 1px solid #33587a;
		color: #cdd6dd;
		padding: 0.35rem 0.8rem;
		font: inherit;
		cursor: pointer;
	}
	button:hover { background: #2b4f6e; }
	button:disabled { opacity: 0.45; cursor: default; }
</style>
