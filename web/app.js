/* ============================================================
   NetPulse landing - app.js v2
   Fondo canvas, tipografía grande, topología fiel a la app.
   ============================================================ */
const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
const COLOR = {
    accent: '#22D3EE',
    tunnel: '#A78BFA',
    ok: '#34D399',
    warn: '#FBBF24',
    danger: '#F87171',
    info: '#60A5FA',
};
function getCssVar(name) {
    const s = getComputedStyle(document.documentElement).getPropertyValue(`--${name}`).trim().split(' ');
    return `rgb(${s.join(' ')})`;
}
/* ---------- helpers ---------- */
function easeOutCubic(x) { return 1 - Math.pow(1 - x, 3); }
function easeOutExpo(x) { return x === 1 ? 1 : 1 - Math.pow(2, -10 * x); }
function animateNumber(el, target, { decimals = 0, suffix = '', duration = 1200, format } = {}) {
    if (reduceMotion) {
        el.textContent = format ? format(target) : target.toFixed(decimals) + suffix;
        return;
    }
    const start = performance.now();
    function frame(now) {
        const p = Math.min(1, (now - start) / duration);
        const v = target * easeOutCubic(p);
        el.textContent = format ? format(v) : v.toFixed(decimals) + suffix;
        if (p < 1)
            requestAnimationFrame(frame);
    }
    requestAnimationFrame(frame);
}
function fmtLocale(n, decimals = 0) {
    return n.toLocaleString(CURRENT === 'en' ? 'en-US' : CURRENT, {
        minimumFractionDigits: decimals, maximumFractionDigits: decimals,
    });
}
function mkSvgEl(tag, attrs = {}, parent) {
    const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
    Object.entries(attrs).forEach(([k, v]) => e.setAttribute(k, v));
    if (parent)
        parent.appendChild(e);
    return e;
}
/* ---------- fondo constelación viva (red con flujo de datos) ---------- */
function mulberry32(seed) {
    let a = seed >>> 0;
    return function () {
        a |= 0;
        a = (a + 0x6D2B79F5) | 0;
        let t = Math.imul(a ^ (a >>> 15), 1 | a);
        t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
        return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
}
function initBackgroundCanvas() {
    const canvas = document.getElementById('bgCanvas');
    if (!canvas)
        return;
    const ctx = canvas.getContext('2d');
    const reduce = reduceMotion;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    let w = 0, h = 0;
    let layers = [], bursts = [];
    let mx = -1e4, my = -1e4, tmx = -1e4, tmy = -1e4;
    const rand = mulberry32(0xC0FFEE);
    const alphaColor = (name, a) => getCssVar(name).replace(')', ` / ${a})`);
    const isLight = () => document.documentElement.classList.contains('light');
    const PALETTE = ['accent', 'tunnel', 'ok', 'info'];
    function buildLayout() {
        layers = [];
        bursts = [];
        const specs = [
            { depth: 0.5, count: 42, size: [1.6, 2.6], aMin: 0.22, aMax: 0.38, linkDist: 150, linkA: 0.10, gw: 0.02 },
            { depth: 0.75, count: 30, size: [2.2, 3.4], aMin: 0.35, aMax: 0.55, linkDist: 190, linkA: 0.14, gw: 0.08 },
            { depth: 1.0, count: 18, size: [3, 4.6], aMin: 0.5, aMax: 0.75, linkDist: 230, linkA: 0.18, gw: 0.15 },
        ];
        for (const s of specs) {
            const nodes = [];
            let guard = 0;
            while (nodes.length < s.count && guard++ < 2500) {
                const x = rand() * w;
                const y = rand() * h;
                const minD = 34 + rand() * 30;
                if (nodes.some((n) => Math.hypot(n.x - x, n.y - y) < minD))
                    continue;
                nodes.push({
                    x, y,
                    r: s.size[0] + rand() * (s.size[1] - s.size[0]),
                    a: s.aMin + rand() * (s.aMax - s.aMin),
                    gw: rand() < s.gw,
                    hue: Math.floor(rand() * PALETTE.length),
                    ph: rand() * Math.PI * 2,
                    wob: 1.5 + rand() * 2.5,
                });
            }
            const links = [];
            for (let i = 0; i < nodes.length; i++) {
                const dists = [];
                for (let j = 0; j < nodes.length; j++) {
                    if (i === j)
                        continue;
                    dists.push([Math.hypot(nodes[i].x - nodes[j].x, nodes[i].y - nodes[j].y), j]);
                }
                dists.sort((a, b) => a[0] - b[0]);
                for (let k = 0; k < 2; k++) {
                    const [d, j] = dists[k];
                    if (d > s.linkDist || i > j)
                        continue;
                    links.push({ i, j, len: d, a: s.linkA * (0.6 + rand() * 0.8), ph: rand() * Math.PI * 2 });
                }
            }
            const packets = [];
            links.forEach((l, li) => {
                if (rand() < 0.42) {
                    const n = l.len > 190 ? 2 : 1;
                    for (let k = 0; k < n; k++)
                        packets.push({ li, off: rand(), dur: 4 + rand() * 5, hue: Math.floor(rand() * PALETTE.length) });
                }
            });
            layers.push({ depth: s.depth, nodes, links, packets });
        }
    }
    function render(t) {
        ctx.clearRect(0, 0, w, h);
        for (const L of layers) {
            const k = L.depth;
            ctx.save();
            ctx.translate((mx - w / 2) * 0.05 * k, (my - h / 2) * 0.05 * k);
            // wobble sutil de cada nodo (vida, sin mover los enlaces)
            for (const n of L.nodes) {
                n.wx = n.x + Math.sin(t * 0.5 + n.ph) * n.wob;
                n.wy = n.y + Math.cos(t * 0.42 + n.ph) * n.wob;
            }
            // enlaces (respiran muy lentamente)
            ctx.lineWidth = 1;
            const lineMul = isLight() ? 0.45 : 1.25;
            for (const l of L.links) {
                const a = L.nodes[l.i], b = L.nodes[l.j];
                ctx.strokeStyle = alphaColor('text-secondary', l.a * lineMul * (0.65 + 0.35 * Math.sin(t * 0.4 + l.ph)));
                ctx.beginPath();
                ctx.moveTo(a.wx, a.wy);
                ctx.lineTo(b.wx, b.wy);
                ctx.stroke();
            }
            // nodos
            const nodeMul = isLight() ? 0.5 : 1;
            for (const n of L.nodes) {
                ctx.fillStyle = alphaColor(PALETTE[n.hue], n.a * nodeMul);
                ctx.beginPath();
                ctx.arc(n.wx, n.wy, n.r, 0, Math.PI * 2);
                ctx.fill();
                if (n.gw) {
                    ctx.strokeStyle = alphaColor(PALETTE[n.hue], n.a * nodeMul * 0.5);
                    ctx.lineWidth = 1;
                    ctx.beginPath();
                    ctx.arc(n.wx, n.wy, n.r + 3 + Math.sin(t * 1.2 + n.ph) * 1.2, 0, Math.PI * 2);
                    ctx.stroke();
                }
            }
            // paquetes de datos viajando por los enlaces
            for (const p of L.packets) {
                const l = L.links[p.li];
                const a = L.nodes[l.i], b = L.nodes[l.j];
                const frac = (p.off + t / p.dur) % 1;
                const col = PALETTE[p.hue];
                ctx.save();
                ctx.shadowColor = getCssVar(col);
                ctx.shadowBlur = 8;
                ctx.fillStyle = alphaColor(col, 0.9);
                ctx.beginPath();
                ctx.arc(a.wx + (b.wx - a.wx) * frac, a.wy + (b.wy - a.wy) * frac, 1.8, 0, Math.PI * 2);
                ctx.fill();
                ctx.restore();
            }
            // ráfagas ocasionales (evento que recorre un enlace)
            if (L.depth >= 0.7) {
                for (const b of bursts) {
                    if (b.layer !== L.depth)
                        continue;
                    const l = L.links[b.li];
                    if (!l)
                        continue;
                    const a = L.nodes[l.i], bb = L.nodes[l.j];
                    const prog = (t - b.t0) / b.dur;
                    if (prog >= 0 && prog <= 1) {
                        ctx.save();
                        ctx.shadowColor = getCssVar('accent');
                        ctx.shadowBlur = 14;
                        ctx.fillStyle = alphaColor('accent', 0.95 * (1 - prog));
                        ctx.beginPath();
                        ctx.arc(a.wx + (bb.wx - a.wx) * prog, a.wy + (bb.wy - a.wy) * prog, 2.6 * (1 - prog * 0.5), 0, Math.PI * 2);
                        ctx.fill();
                        ctx.restore();
                    }
                }
            }
            ctx.restore();
        }
        bursts = bursts.filter((b) => t - b.t0 < b.dur);
    }
    function maybeBurst(t) {
        const L = layers[1] || layers[layers.length - 1];
        if (!L || L.links.length === 0)
            return;
        bursts.push({ layer: L.depth, li: Math.floor(rand() * L.links.length), t0: t, dur: 1.6 });
    }
    function resize() {
        w = window.innerWidth;
        h = window.innerHeight;
        canvas.width = Math.round(w * dpr);
        canvas.height = Math.round(h * dpr);
        ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
        buildLayout();
        if (reduce)
            render(0);
    }
    resize();
    window.addEventListener('resize', resize);
    document.addEventListener('mousemove', (e) => { tmx = e.clientX; tmy = e.clientY; }, { passive: true });
    document.addEventListener('touchmove', (e) => { if (e.touches[0]) {
        tmx = e.touches[0].clientX;
        tmy = e.touches[0].clientY;
    } }, { passive: true });
    if (reduce)
        return;
    let nextBurst = 3 + rand() * 4;
    function loop(now) {
        const t = now / 1000;
        mx += (tmx - mx) * 0.06;
        my += (tmy - my) * 0.06;
        if (t > nextBurst) {
            maybeBurst(t);
            nextBurst = t + 5 + rand() * 6;
        }
        render(t);
        requestAnimationFrame(loop);
    }
    requestAnimationFrame(loop);
}
/* ---------- count-up hero ---------- */
// #2476: el marcado dice QUÉ número enseña cada hueco (data-canon), no cuál es.
// Los valores salen del bloque generado desde el canon de la app, que es la
// misma demo a la que lleva el botón de arriba.
function canonHero() {
    return {
        health: DEMO_HEALTH,
        downMbps: DEMO_WAN.downMbps,
        upMbps: DEMO_WAN.upMbps,
        latencyMs: DEMO_WAN.latencyMs,
        devices: DEMO_DEVICES,
    };
}
function heroCountUps() {
    const valores = canonHero();
    document.querySelectorAll('#heroStrip [data-canon]').forEach(el => {
        const target = valores[el.dataset.canon];
        if (target === undefined)
            return;
        const decimals = parseInt(el.dataset.decimals || '0', 10);
        const suffix = el.dataset.suffix || '';
        animateNumber(el, target, { decimals, suffix, duration: 1400 });
    });
}
// La línea del pie repite los mismos cuatro números. No lleva palabras, así que
// no pasa por i18n; sí pasa por el canon.
function renderFootDemo() {
    const el = document.getElementById('footDemo');
    if (!el)
        return;
    const v = canonHero();
    el.textContent = `demo: ${v.health}/100 · ${v.downMbps}↓ Mbps · ${v.latencyMs} ms · ${v.devices} devs`;
}
/* ---------- ticker ---------- */
function renderTicker() {
    const el = document.getElementById('ticker');
    if (!el)
        return;
    const items = [
        `<span><i class="dot" style="background:rgb(var(--ok))"></i><i>${t('strip.health')}</i>&nbsp;<i class="font-mono">92/100</i></span>`,
        `<span><i class="dot" style="background:rgb(var(--accent))"></i><i>${t('strip.down')}</i>&nbsp;<i class="font-mono">84.2 Mbps</i></span>`,
        `<span><i class="dot" style="background:rgb(var(--tunnel))"></i><i>${t('strip.up')}</i>&nbsp;<i class="font-mono">12.6 Mbps</i></span>`,
        `<span><i class="dot" style="background:rgb(var(--info))"></i><i>${t('strip.latency')}</i>&nbsp;<i class="font-mono">8 ms</i></span>`,
        `<span><i class="dot" style="background:rgb(var(--text-secondary))"></i><i>${t('strip.devices')}</i>&nbsp;<i class="font-mono">65</i></span>`,
        `<span><i class="dot" style="background:rgb(var(--danger))"></i><i>AdGuard</i>&nbsp;<i class="font-mono">60/65 ${t('adguard.clients')}</i></span>`,
        `<span><i class="dot" style="background:rgb(var(--warn))"></i><i>DNS</i>&nbsp;<i class="font-mono">14 ms</i></span>`,
        `<span><i class="dot" style="background:rgb(var(--ok))"></i><i>WireGuard</i>&nbsp;<i class="font-mono">peer phone · ${t('alerts.ago')} 2 min</i></span>`,
    ];
    el.innerHTML = items.join('') + items.join('');
}
/* ---------- stage 0: health ring + advertencias + ancho de banda ---------- */
let ringPlayed = false;
function playRing() {
    if (ringPlayed)
        return;
    ringPlayed = true;
    const arc = document.getElementById('ringArc');
    const num = document.getElementById('ringNum');
    const C = 590.6;
    const score = DEMO_HEALTH;
    animateNumber(document.getElementById('hDown'), DEMO_WAN.downMbps, { decimals: 1, duration: 1400 });
    animateNumber(document.getElementById('hUp'), DEMO_WAN.upMbps, { decimals: 1, duration: 1400 });
    animateNumber(document.getElementById('hLat'), DEMO_WAN.latencyMs, { duration: 1400 });
    if (reduceMotion) {
        arc.style.strokeDashoffset = String(C * (1 - score / 100));
        num.textContent = String(score);
        return;
    }
    const dur = 1300;
    const start = performance.now();
    function frame(now) {
        const p = Math.min(1, (now - start) / dur);
        const e = easeOutCubic(p);
        const v = score * e;
        num.textContent = String(Math.round(v));
        arc.style.strokeDashoffset = String(C * (1 - v / 100));
        if (p < 1)
            requestAnimationFrame(frame);
    }
    requestAnimationFrame(frame);
}
/* ---------- stage 1: tráfico WAN por rango (1h/24h/7d/30d) ---------- */
let trafficPlayed = false;
let trafficTimer = null;
let trafficRange = '24h';
const TRAFFIC_TICKS = { '1h': 5, '24h': 6, '7d': 7, '30d': 5 };
const NS_T = 'http://www.w3.org/2000/svg';
function renderTrafficChart(animate) {
    const data = DEMO_TRAFFIC[trafficRange];
    if (!data || data.length < 2)
        return;
    const W = 480, H = 200, padL = 8, padR = 8, padT = 14, padB = 26;
    const max = Math.max(1, ...data.map((p) => Math.max(p.down, p.up))) * 1.15;
    const stepX = (W - padL - padR) / (data.length - 1);
    const X = (i) => padL + i * stepX;
    const Y = (v) => padT + (H - padT - padB) * (1 - v / max);
    const path = (key) => data.map((p, i) => `${i ? 'L' : 'M'}${X(i).toFixed(1)} ${Y(p[key]).toFixed(1)}`).join(' ');
    const down = path('down'), up = path('up');
    const lineDown = document.getElementById('lineDown');
    const lineUp = document.getElementById('lineUp');
    const areaDown = document.getElementById('areaDown');
    const areaUp = document.getElementById('areaUp');
    const x0 = X(0).toFixed(1), xN = X(data.length - 1).toFixed(1);
    lineDown.setAttribute('d', down);
    lineUp.setAttribute('d', up);
    areaDown.setAttribute('d', `${down} L${xN} ${H} L${x0} ${H} Z`);
    areaUp.setAttribute('d', `${up} L${xN} ${H} L${x0} ${H} Z`);
    // rejilla horizontal
    const grid = document.getElementById('trafficGrid');
    grid.innerHTML = '';
    for (let g = 1; g <= 3; g++) {
        const gy = padT + (H - padT - padB) * (g / 4);
        const el = document.createElementNS(NS_T, 'line');
        el.setAttribute('x1', String(padL));
        el.setAttribute('x2', String(W - padR));
        el.setAttribute('y1', String(gy));
        el.setAttribute('y2', String(gy));
        el.setAttribute('stroke', 'rgb(var(--border))');
        el.setAttribute('stroke-dasharray', '3 6');
        el.setAttribute('opacity', '0.5');
        grid.appendChild(el);
    }
    // ticks del eje X
    const ticks = document.getElementById('trafficXTicks');
    ticks.innerHTML = '';
    const n = TRAFFIC_TICKS[trafficRange] || 5;
    for (let k = 0; k < n; k++) {
        const idx = Math.round((k * (data.length - 1)) / (n - 1));
        const tx = document.createElementNS(NS_T, 'text');
        tx.setAttribute('x', String(X(idx)));
        tx.setAttribute('y', String(H - 8));
        tx.setAttribute('text-anchor', 'middle');
        tx.textContent = data[idx].t;
        ticks.appendChild(tx);
    }
    if (animate) {
        const Ld = lineDown.getTotalLength();
        const Lu = lineUp.getTotalLength();
        lineDown.style.strokeDasharray = String(Ld);
        lineDown.style.strokeDashoffset = String(Ld);
        lineUp.style.strokeDasharray = String(Lu);
        lineUp.style.strokeDashoffset = String(Lu);
        const start = performance.now(), dur = 1400;
        function frame(now) {
            const p = Math.min(1, (now - start) / dur);
            const e = easeOutCubic(p);
            lineDown.style.strokeDashoffset = String(Ld * (1 - e));
            lineUp.style.strokeDashoffset = String(Lu * (1 - e));
            areaDown.setAttribute('opacity', String(e * 0.9));
            areaUp.setAttribute('opacity', String(e * 0.8));
            if (p < 1)
                requestAnimationFrame(frame);
        }
        requestAnimationFrame(frame);
    }
    else {
        lineDown.style.strokeDasharray = '';
        lineDown.style.strokeDashoffset = '';
        lineUp.style.strokeDasharray = '';
        lineUp.style.strokeDashoffset = '';
        areaDown.setAttribute('opacity', '0.9');
        areaUp.setAttribute('opacity', '0.8');
    }
}
function renderWanFooter() {
    const w = DEMO_WAN;
    const set = (id, v) => { const el = document.getElementById(id); if (el)
        el.textContent = v; };
    set('wanPeak', `${w.peakTodayMbps} Mbps ↓`);
    set('wanAvg', `${w.avgDownMbps} Mbps ↓`);
    // El canon da bytes. Antes aquí había "1,32 TB" pegado a mano, con la coma
    // española servida igual en los diez idiomas (#2476).
    set('wanTotal', `${fmtLocale(w.total24h / 1e12, 2)} TB`);
    set('wanLoss', `${w.lossPct} %`);
}
function playTraffic() {
    if (trafficPlayed)
        return;
    trafficPlayed = true;
    renderTrafficChart(true);
    renderWanFooter();
    animateNumber(document.getElementById('wanDown'), DEMO_WAN.downMbps, { decimals: 1, duration: 1400 });
    animateNumber(document.getElementById('wanUp'), DEMO_WAN.upMbps, { decimals: 1, duration: 1400 });
    animateNumber(document.getElementById('wanLat'), DEMO_WAN.latencyMs, { duration: 1400 });
    if (reduceMotion)
        return;
    trafficTimer = setInterval(() => {
        const downEl = document.getElementById('wanDown');
        if (!downEl.isConnected)
            return;
        const d = Math.max(55, DEMO_WAN.downMbps + (Math.random() - 0.5) * 7);
        const u = Math.max(9, DEMO_WAN.upMbps + (Math.random() - 0.5) * 2.5);
        downEl.textContent = d.toFixed(1);
        document.getElementById('wanUp').textContent = u.toFixed(1);
    }, 2600);
}
function setTrafficRange(r) {
    if (trafficRange === r)
        return;
    trafficRange = r;
    document.querySelectorAll('#trafficRanges button').forEach((b) => b.classList.toggle('on', b.dataset.range === r));
    renderTrafficChart(false);
}
/* ---------- stage 2: topologia fiel a la app (model.ts + TopologyMap.tsx) ---------- */
let routersBuilt = false;
let routersPlayed = false;
/* ===== tráfico WAN por rango: mock del front, no está en el canon (#2476) ===== */
const DEMO_TRAFFIC = { "1h": [{ "t": "21:30", "down": 68, "up": 9 }, { "t": "21:33", "down": 74, "up": 10 }, { "t": "21:36", "down": 81, "up": 11 }, { "t": "21:39", "down": 92, "up": 12 }, { "t": "21:42", "down": 88, "up": 10 }, { "t": "21:45", "down": 96, "up": 13 }, { "t": "21:48", "down": 104, "up": 14 }, { "t": "21:51", "down": 98, "up": 12 }, { "t": "21:54", "down": 90, "up": 11 }, { "t": "21:57", "down": 86, "up": 10 }, { "t": "22:00", "down": 82, "up": 11 }, { "t": "22:03", "down": 78, "up": 12 }, { "t": "22:06", "down": 84, "up": 13 }, { "t": "22:09", "down": 91, "up": 14 }, { "t": "22:12", "down": 88, "up": 12 }, { "t": "22:15", "down": 84, "up": 11 }, { "t": "22:18", "down": 80, "up": 10 }, { "t": "22:21", "down": 83, "up": 12 }, { "t": "22:24", "down": 86, "up": 13 }, { "t": "22:27", "down": 84, "up": 12.6 }], "24h": [{ "t": "00", "down": 42, "up": 8 }, { "t": "01", "down": 28, "up": 6 }, { "t": "02", "down": 15, "up": 5 }, { "t": "03", "down": 9, "up": 4 }, { "t": "04", "down": 7, "up": 4 }, { "t": "05", "down": 8, "up": 5 }, { "t": "06", "down": 14, "up": 6 }, { "t": "07", "down": 32, "up": 9 }, { "t": "08", "down": 58, "up": 14 }, { "t": "09", "down": 74, "up": 18 }, { "t": "10", "down": 88, "up": 21 }, { "t": "11", "down": 96, "up": 24 }, { "t": "12", "down": 112, "up": 26 }, { "t": "13", "down": 124, "up": 28 }, { "t": "14", "down": 118, "up": 25 }, { "t": "15", "down": 132, "up": 27 }, { "t": "16", "down": 148, "up": 30 }, { "t": "17", "down": 176, "up": 34 }, { "t": "18", "down": 224, "up": 42 }, { "t": "19", "down": 298, "up": 55 }, { "t": "20", "down": 356, "up": 71 }, { "t": "21", "down": 412, "up": 96 }, { "t": "22", "down": 284, "up": 48 }, { "t": "23", "down": 122, "up": 21 }], "7d": [{ "t": "Mon", "down": 61, "up": 12 }, { "t": "Tue", "down": 58, "up": 11 }, { "t": "Wed", "down": 64, "up": 13 }, { "t": "Thu", "down": 71, "up": 15 }, { "t": "Fri", "down": 88, "up": 19 }, { "t": "Sat", "down": 96, "up": 22 }, { "t": "Sun", "down": 84, "up": 18 }], "30d": [{ "t": "1", "down": 54, "up": 10 }, { "t": "4", "down": 58, "up": 11 }, { "t": "7", "down": 62, "up": 12 }, { "t": "10", "down": 57, "up": 11 }, { "t": "13", "down": 66, "up": 13 }, { "t": "16", "down": 72, "up": 15 }, { "t": "19", "down": 68, "up": 14 }, { "t": "22", "down": 75, "up": 16 }, { "t": "25", "down": 81, "up": 18 }, { "t": "28", "down": 78, "up": 17 }, { "t": "30", "down": 84, "up": 19 }] };
/* === generado por build-demo-data.mjs desde app/src/data/demo-canon.json === */
// No editar a mano: `node build-demo-data.mjs` lo reescribe y el CI comprueba
// que sigue coincidiendo con el canon.
const DEMO_HEALTH = 92;
const DEMO_DEVICES = 68;
const DEMO_WAN = { "downMbps": 84.2, "upMbps": 12.6, "latencyMs": 8, "lossPct": 0, "peakTodayMbps": 412, "avgDownMbps": 61, "total24h": 1320000000000 };
const DEMO_ADGUARD = { "blockedPct": 18.6, "blocked24h": 15687, "queries24h": 84312, "trackersBlocked": 9204, "dnsLatencyMs": 14, "clientsUsing": 60, "topBlocked": [{ "domain": "graph.facebook.com", "count": 1204 }, { "domain": "adservice.google.com", "count": 986 }, { "domain": "metrics.icloud.com", "count": 731 }, { "domain": "telemetry.nvidia.com", "count": 512 }, { "domain": "ads.tiktok.com", "count": 448 }] };
const DEMO_ROUTERS = [
    { "id": "flint2", "name": "Gateway", "model": "GL.iNet Flint 2 (GL-MT6000)", "roleBadge": "Principal", "status": "online", "health": 98, "cpu": 23, "ram": 41, "temp": 54, "uptime": "32d 14h", "clients": 26, "sparkline": [8, 6, 5, 5, 6, 9, 18, 32, 41, 38, 35, 44, 52, 48, 45, 55, 68, 84, 96, 120, 150, 110, 84, 40] },
    { "id": "living", "name": "Salón", "model": "OpenWrt AP (Xiaomi AX3000T)", "roleBadge": "AP", "status": "online", "health": 95, "cpu": 12, "ram": 38, "temp": 47, "uptime": "32d 14h", "clients": 20, "sparkline": [4, 3, 3, 2, 3, 5, 10, 22, 28, 26, 24, 30, 38, 35, 33, 42, 55, 72, 88, 105, 132, 92, 61, 28] },
    { "id": "estudio", "name": "Estudio", "model": "OpenWrt (NanoPi R4S)", "roleBadge": "AP", "status": "online", "health": 92, "cpu": 18, "ram": 44, "temp": 51, "uptime": "11d 3h", "clients": 8, "sparkline": [2, 2, 1, 1, 2, 4, 8, 15, 22, 25, 24, 22, 26, 24, 21, 24, 28, 31, 29, 24, 18, 12, 8, 4] },
    { "id": "patio", "name": "Patio", "model": "OpenWrt (TP-Link EAP225)", "roleBadge": "AP", "status": "warn", "health": 68, "cpu": 31, "ram": 57, "temp": 71, "uptime": "4d 2h", "clients": 5, "sparkline": [1, 1, 1, 1, 1, 2, 3, 5, 7, 8, 8, 9, 10, 9, 8, 9, 11, 12, 13, 12, 9, 6, 4, 2] },
    { "id": "familia", "name": "Casa familia", "model": "GL.iNet Beryl AX (GL-MT3000)", "roleBadge": "Principal", "status": "online", "health": 91, "cpu": 16, "ram": 39, "temp": 49, "uptime": "19d 7h", "clients": 3, "sparkline": [3, 2, 2, 2, 3, 4, 6, 9, 12, 14, 13, 12, 15, 17, 16, 14, 18, 22, 26, 24, 19, 13, 8, 5] },
];
/* === fin del bloque generado === */
/* ===== topologia: captura del mapa real de la app (#2460) =====
   La landing tenia aqui su propia copia de buildTopologyModel y del render SVG,
   buildless a proposito, y nada avisaba cuando la copia y el producto dejaban de
   coincidir. Ya habian dejado de coincidir. Ahora se enseña una captura que sale
   del propio mapa de la app: web/tools/capture-topology.mjs. */
function statusColor(s) { if (s === 'warn')
    return '#FBBF24'; if (s === 'offline')
    return '#F87171'; return '#34D399'; }
function renderTopoShot() {
    const img = document.getElementById('topoShot');
    if (!img)
        return;
    const theme = document.documentElement.classList.contains('light') ? 'light' : 'dark';
    const src = `/assets/topology-${theme}.webp`;
    // Sin reasignar la misma src: en Chromium eso reinicia la decodificacion y
    // la imagen parpadea cada vez que se cambia de idioma.
    if (!img.src.endsWith(src))
        img.src = src;
    img.alt = t('topo.alt');
}
function buildTopo() {
    renderTopoShot();
}
// Lo llama i18n.ts al cambiar de idioma: lo unico traducible de la captura es
// su texto alternativo.
function renderTopoNames() {
    renderTopoShot();
}
function buildRouters() {
    const grid = document.getElementById('routerGrid');
    const C = 2 * Math.PI * 25; // r=25 para que el anillo (stroke 5) quepa en el viewBox 56x56 y no se recorte
    grid.innerHTML = DEMO_ROUTERS.map(r => {
        const isWarn = r.status === 'warn';
        const statusColor = isWarn ? 'rgb(var(--warn))' : 'rgb(var(--ok))';
        const healthDash = C * (1 - r.health / 100);
        const sparkPath = r.sparkline.map((v, i) => `${i === 0 ? 'M' : 'L'}${(i / (r.sparkline.length - 1)) * 100} ${28 - (v / 70) * 28}`).join(' ');
        return `
    <div class="rcard card ${isWarn ? 'warn' : ''}">
      <div class="rt">
        <div class="nameblock">
          <div class="iconbox">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M4 14h16v5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-5z"/><path d="M8 6h8"/><path d="M6 9h12"/><path d="M10 3h4"/></svg>
          </div>
          <div>
            <span class="name">${tName(r.name)}</span>
            <span class="model">${r.model}</span>
            <span class="rolepill">${t(r.roleBadge === 'Principal' ? 'routers.roleGW' : 'routers.roleAP')}</span>
          </div>
        </div>
        <div class="ring-wrap" style="width:56px;height:56px;">
          <svg width="56" height="56" viewBox="0 0 56 56" style="transform:rotate(-90deg);">
            <circle cx="28" cy="28" r="25" fill="none" stroke="rgb(var(--border))" stroke-width="5"/>
            <circle class="router-health-ring" cx="28" cy="28" r="25" fill="none" stroke="${statusColor}" stroke-width="5" stroke-linecap="round"
              stroke-dasharray="${C}" stroke-dashoffset="${C}" data-target="${healthDash}"/>
          </svg>
          <div class="ring-center" style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center;">
            <span class="font-mono" style="font-size:0.78rem;font-weight:700;">${r.health}</span>
          </div>
        </div>
      </div>
      <div class="minimetrics">
        <div class="${r.cpu > 40 ? 'hot' : ''}"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4" width="16" height="16" rx="2"/><path d="M9 9h6v6H9z"/><path d="M9 1v3"/><path d="M15 1v3"/><path d="M9 20v3"/><path d="M15 20v3"/><path d="M20 9h3"/><path d="M20 15h3"/><path d="M1 9h3"/><path d="M1 15h3"/></svg> CPU <span class="font-mono">${r.cpu}%</span></div>
        <div class="${r.ram > 60 ? 'hot' : ''}"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z"/><path d="M9 7h6"/><path d="M9 11h6"/></svg> RAM <span class="font-mono">${r.ram}%</span></div>
        <div class="${r.temp > 70 ? 'hot' : ''}"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M14 4v10.54a4 4 0 1 1-4 0V4a2 2 0 0 1 4 0"/></svg> ${t('routers.temp')} <span class="font-mono">${r.temp}°C</span></div>
        <div><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M23 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/></svg> ${t('routers.clients')} <span class="font-mono">${r.clients}</span></div>
      </div>
      <div class="bottom">
        <svg class="spark" viewBox="0 0 100 28" preserveAspectRatio="none"><path d="${sparkPath}" vector-effect="non-scaling-stroke"/></svg>
        <span class="font-mono" style="font-size:0.75rem;color:rgb(var(--text-muted));">${r.uptime}</span>
        <!-- El canon dice "online", no "ok": comparando con "ok" los cuatro
             routers salían rotulados AVISO en producción, y la clase CSS caía
             fuera de .ok/.warn, así que ni el color verde se aplicaba (#2476).
             isWarn ya mira el valor bueno, así que se reutiliza. -->
        <span class="statuspill ${isWarn ? 'warn' : 'ok'}"><span class="dot"></span>${t(isWarn ? 'routers.warn' : 'routers.online')}</span>
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="width:1rem;height:1rem;color:rgb(var(--text-muted));"><path d="m9 18 6-6-6-6"/></svg>
      </div>
    </div>
    `;
    }).join('');
    routersBuilt = true;
}
function fillRouterBars(instant) {
    const grid = document.getElementById('routerGrid');
    grid.querySelectorAll('.router-health-ring').forEach(ring => {
        const target = ring.dataset.target;
        if (instant || reduceMotion)
            ring.style.strokeDashoffset = target;
        else
            setTimeout(() => ring.style.strokeDashoffset = target, 80);
    });
}
function renderRouterNames() {
    if (!routersBuilt)
        return;
    buildRouters();
    if (routersPlayed)
        fillRouterBars(true);
}
function playRouters() {
    buildRouters();
    routersBuilt = true;
    if (routersPlayed) {
        fillRouterBars(true);
        return;
    }
    routersPlayed = true;
    fillRouterBars(false);
}
/* ---------- stage 4: adguard (como la tarjeta de la app) ---------- */
let agPlayed = false;
const AG_DONUT_C = 248.2;
function renderAdGuardTexts() {
    const ag = DEMO_ADGUARD;
    const set = (id, v) => { const el = document.getElementById(id); if (el)
        el.textContent = v; };
    set('agBlockedPct', fmtLocale(ag.blockedPct, 1) + '%');
    set('agBlockedOf', t('adguard.blockedOf', { blocked: fmtLocale(ag.blocked24h), total: fmtLocale(ag.queries24h) }));
    set('agTrackers', fmtLocale(ag.trackersBlocked));
    set('agDns', fmtLocale(ag.dnsLatencyMs) + ' ms');
}
function playAdGuard() {
    renderAdGuardTexts();
    const ag = DEMO_ADGUARD;
    const arc = document.getElementById('agDonutArc');
    if (agPlayed)
        return;
    agPlayed = true;
    // animación del arco del donut
    if (reduceMotion) {
        arc.style.strokeDashoffset = String(AG_DONUT_C * (1 - ag.blockedPct / 100));
    }
    else {
        const start = performance.now(), dur = 1100;
        function frame(now) {
            const p = Math.min(1, (now - start) / dur);
            const e = easeOutCubic(p);
            arc.style.strokeDashoffset = String(AG_DONUT_C * (1 - (ag.blockedPct / 100) * e));
            if (p < 1)
                requestAnimationFrame(frame);
        }
        requestAnimationFrame(frame);
    }
    // barras de dominios bloqueados
    const bars = document.getElementById('agBars');
    if (!bars.childElementCount) {
        const max = ag.topBlocked[0].count;
        bars.innerHTML = ag.topBlocked.map((x) => `
      <div class="ag-bar-row">
        <span class="d">${x.domain}</span>
        <div class="bar"><i data-w="${Math.round((x.count / max) * 100)}"></i></div>
        <span class="n">${fmtLocale(x.count)}</span>
      </div>
    `).join('');
    }
    bars.querySelectorAll('.bar i').forEach((bar, i) => {
        const w = bar.dataset.w;
        if (reduceMotion) {
            bar.style.width = w + '%';
            return;
        }
        setTimeout(() => { bar.style.width = w + '%'; }, 200 + i * 120);
    });
}
/* ---------- stage 6: agente OpenWrt (terminal) ---------- */
let agentPlayed = false;
function playAgent() {
    if (agentPlayed)
        return;
    agentPlayed = true;
    const lines = document.querySelectorAll('#stage6 .term-line');
    if (!lines.length)
        return;
    if (reduceMotion) {
        lines.forEach(l => l.style.opacity = '1');
        return;
    }
    lines.forEach((l, i) => {
        l.style.opacity = '0';
        setTimeout(() => { l.style.opacity = '1'; l.style.transition = 'opacity 180ms ease'; }, 200 + i * 160);
    });
}
const ALERT_ICONS = {
    warn: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>',
    ok: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 6 9 17 4 12"/></svg>',
    info: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg>',
    accent: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/></svg>',
};
function renderAlerts() {
    const feed = document.getElementById('alertFeed');
    if (!feed)
        return;
    const items = [
        { tone: 'warn', text: t('alerts.a1'), sub: `2 min ${t('alerts.ago')}` },
        { tone: 'accent', text: t('alerts.a2'), sub: `11 min ${t('alerts.ago')}` },
        { tone: 'info', text: t('alerts.a3'), sub: `1 h ${t('alerts.ago')}` },
        { tone: 'ok', text: t('alerts.a4'), sub: `2 h ${t('alerts.ago')}` },
    ];
    feed.innerHTML = items.map(a => `
    <div class="alert-item ${a.tone}">
      <span class="ico">${ALERT_ICONS[a.tone]}</span>
      <span><span class="t">${a.text}</span><span class="s" style="display:block;">${a.sub}</span></span>
    </div>
  `).join('');
    if (alertsPlayed)
        feed.querySelectorAll('.alert-item').forEach(el => el.classList.add('on'));
}
let alertsPlayed = false;
function playAlerts() {
    renderAlerts();
    if (alertsPlayed)
        return;
    alertsPlayed = true;
    document.querySelectorAll('#alertFeed .alert-item').forEach((el, i) => {
        if (reduceMotion) {
            el.classList.add('on');
            return;
        }
        setTimeout(() => el.classList.add('on'), 150 + i * 260);
    });
}
/* ---------- teatro: control de stages por scroll ---------- */
const STAGE_PLAYERS = [playRing, playTraffic, buildTopo, playRouters, playAdGuard, playAlerts, playAgent];
let currentStage = -1;
function setStage(i) {
    if (i === currentStage)
        return;
    currentStage = i;
    document.querySelectorAll('.stage').forEach((s, idx) => s.classList.toggle('active', idx === i));
    document.querySelectorAll('.tstep').forEach(s => {
        s.style.opacity = parseInt(s.dataset.stage, 10) === i ? '1' : '';
    });
    STAGE_PLAYERS[i]();
}
function initTheater() {
    const steps = [...document.querySelectorAll('.tstep')];
    if (!steps.length)
        return;
    if (!('IntersectionObserver' in window)) {
        setStage(0);
        return;
    }
    const io = new IntersectionObserver(entries => {
        entries.forEach(en => { if (en.isIntersecting)
            setStage(parseInt(en.target.dataset.stage, 10)); });
    }, { rootMargin: '-42% 0px -42% 0px', threshold: 0 });
    steps.forEach(s => io.observe(s));
    setStage(0);
}
/* ---------- reveals on scroll ---------- */
function initReveals() {
    const els = document.querySelectorAll('.reveal');
    if (reduceMotion || !('IntersectionObserver' in window)) {
        els.forEach(e => e.classList.add('in'));
        return;
    }
    const io = new IntersectionObserver(entries => {
        entries.forEach(en => { if (en.isIntersecting) {
            en.target.classList.add('in');
            io.unobserve(en.target);
        } });
    }, { threshold: 0.12 });
    els.forEach(e => io.observe(e));
}
/* ---------- widget apariencia ---------- */
const MODE_KEY = 'netpulse-web-theme-mode';
let themeMode = 'dark';
function readStore(k) { try {
    return localStorage.getItem(k);
}
catch {
    return null;
} }
function writeStore(k, v) { try {
    localStorage.setItem(k, v);
}
catch { /* privado */ } }
function applyTheme() {
    const root = document.documentElement;
    let light = false;
    if (themeMode === 'light')
        light = true;
    else if (themeMode === 'system')
        light = window.matchMedia('(prefers-color-scheme: light)').matches;
    root.classList.toggle('light', light);
    const meta = document.querySelector('meta[name="theme-color"]');
    if (meta)
        meta.content = light ? '#F3F5F9' : '#070B12';
    if (typeof renderShot === 'function')
        renderShot();
    if (typeof renderHashots === 'function')
        renderHashots();
    if (typeof renderTopoShot === 'function')
        renderTopoShot();
}
function updateAppearancePanel() {
    document.querySelectorAll('#themeSeg button').forEach(b => b.classList.toggle('on', b.dataset.mode === themeMode));
}
function setMode(m) {
    themeMode = m;
    writeStore(MODE_KEY, m);
    applyTheme();
    updateAppearancePanel();
}
window.setMode = setMode;
function initAppearance() {
    themeMode = readStore(MODE_KEY) || 'dark';
    applyTheme();
    updateAppearancePanel();
    const fab = document.getElementById('appFab');
    const panel = document.getElementById('appPanel');
    // Páginas sin el panel de apariencia (el changelog, #2148) no lo tienen: el
    // tema guardado se sigue aplicando arriba, solo se salta el control.
    if (!fab || !panel)
        return;
    fab.addEventListener('click', () => { panel.classList.toggle('open'); fab.setAttribute('aria-expanded', String(panel.classList.contains('open'))); });
    document.addEventListener('click', e => { if (!panel.contains(e.target) && !fab.contains(e.target))
        panel.classList.remove('open'); });
    document.addEventListener('keydown', e => { if (e.key === 'Escape')
        panel.classList.remove('open'); });
    document.querySelectorAll('#themeSeg button').forEach(b => b.addEventListener('click', () => setMode(b.dataset.mode)));
    window.matchMedia('(prefers-color-scheme: light)').addEventListener('change', () => { if (themeMode === 'system')
        applyTheme(); });
}
/* ---------- copiar comando ---------- */
// #1631 F-30: el comando es una constante del bundle, no texto leído del DOM.
const INSTALL_CMD = 'curl -fsSL https://raw.githubusercontent.com/gnacho/netpulse/main/install.sh | sh';
const AGENT_CMD = 'opkg install netpulse-agent';
function initCopy() {
    const btn = document.getElementById('copyBtn');
    if (!btn)
        return;
    btn.addEventListener('click', async () => {
        copyText(INSTALL_CMD, btn);
    });
    const agentBtn = document.getElementById('agentCopyBtn');
    if (agentBtn) {
        agentBtn.addEventListener('click', async () => {
            copyText(AGENT_CMD, agentBtn);
        });
    }
}
async function copyText(text, btn) {
    try {
        await navigator.clipboard.writeText(text);
    }
    catch {
        const ta = document.createElement('textarea');
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        ta.remove();
    }
    const orig = t('misc.copy');
    btn.textContent = t('misc.copied');
    setTimeout(() => { btn.textContent = orig; }, 1600);
}
/* ---------- boot ---------- */
function initTrafficRanges() {
    const wrap = document.getElementById('trafficRanges');
    if (!wrap)
        return;
    wrap.addEventListener('click', (e) => {
        const btn = e.target.closest('button[data-range]');
        if (btn)
            setTrafficRange(btn.dataset.range);
    });
}
/* ---------- slider de capturas ---------- */
const SHOT_SLIDES = ['overview', 'routers', 'devices', 'topology', 'alerts', 'settings'];
const SHOT_ALT = {
    overview: { es: 'Panel de NetPulse: salud, tráfico y dispositivos de la red', en: 'NetPulse overview: network health, traffic and devices' },
    routers: { es: 'Vista de routers: flota, salud y métricas por router', en: 'Routers view: fleet, health and per-router metrics' },
    devices: { es: 'Vista de dispositivos: clientes, banda y señal', en: 'Devices view: clients, band and signal' },
    topology: { es: 'Topología: el mapa vivo de tu red, inferido del FDB', en: 'Topology: the live map of your network, inferred from the FDB' },
    alerts: { es: 'Feed de alertas: lo que pasa en tu red, en vivo', en: 'Alerts feed: what happens in your network, live' },
    settings: { es: 'Ajustes: apariencia, usuarios, routers y servicios', en: 'Settings: appearance, users, routers and services' },
};
let shotIndex = 0;
function shotUrl(view) {
    const raw = (document.documentElement.lang || 'en').slice(0, 2);
    const lang = (raw === 'es' || raw === 'en') ? raw : 'en'; // solo existen capturas es/en
    const theme = document.documentElement.classList.contains('light') ? 'light' : 'dark';
    return `/assets/shot-${view}-${lang}-${theme}.webp`;
}
// Capturas propias de una página estática: <img data-hashot="device"> se sirve
// en el idioma y el tema activos, igual que el carrusel de la portada.
function renderHashots() {
    const raw = (document.documentElement.lang || 'en').slice(0, 2);
    const lang = (raw === 'es' || raw === 'en') ? raw : 'en';
    const theme = document.documentElement.classList.contains('light') ? 'light' : 'dark';
    document.querySelectorAll('img[data-hashot]').forEach(img => {
        img.src = `/assets/ha-${img.dataset.hashot}-${lang}-${theme}.webp`;
    });
}
function renderShot(i) {
    if (typeof i === 'number')
        shotIndex = (i + SHOT_SLIDES.length) % SHOT_SLIDES.length;
    const view = SHOT_SLIDES[shotIndex];
    const img = document.getElementById('shotImg');
    const cap = document.getElementById('shotCaption');
    if (!img)
        return;
    const lang = (document.documentElement.lang || 'en').slice(0, 2);
    img.src = shotUrl(view);
    img.alt = (SHOT_ALT[view] && SHOT_ALT[view][lang]) || view;
    if (cap)
        cap.textContent = t(`shots.s${shotIndex + 1}`);
    document.querySelectorAll('#shotThumbs .thumb').forEach((th, idx) => {
        th.classList.toggle('active', idx === shotIndex);
    });
}
function initSlider() {
    const img = document.getElementById('shotImg');
    if (!img)
        return;
    document.querySelectorAll('#shotThumbs img[data-view]').forEach((el) => {
        el.src = shotUrl(el.dataset.view);
    });
    document.getElementById('shotPrev').addEventListener('click', () => renderShot(shotIndex - 1));
    document.getElementById('shotNext').addEventListener('click', () => renderShot(shotIndex + 1));
    document.querySelectorAll('#shotThumbs .thumb').forEach((th) => {
        th.addEventListener('click', () => renderShot(parseInt(th.dataset.slide, 10)));
    });
    renderShot(0);
}
/* ---------- lightbox de capturas ---------- */
function initLightbox() {
    const lightbox = document.getElementById('lightbox');
    const lightboxImg = document.getElementById('lightboxImg');
    const lightboxCaption = document.getElementById('lightboxCaption');
    const lightboxClose = document.getElementById('lightboxClose');
    const lightboxPrev = document.getElementById('lightboxPrev');
    const lightboxNext = document.getElementById('lightboxNext');
    if (!lightbox || !lightboxImg)
        return;
    function syncLightbox() {
        const src = shotUrl(SHOT_SLIDES[shotIndex]);
        const lang = (document.documentElement.lang || 'en').slice(0, 2);
        lightboxImg.src = src;
        lightboxImg.alt = (SHOT_ALT[SHOT_SLIDES[shotIndex]] && SHOT_ALT[SHOT_SLIDES[shotIndex]][lang]) || SHOT_SLIDES[shotIndex];
        lightboxCaption.textContent = t(`shots.s${shotIndex + 1}`);
    }
    function openLightbox(img) {
        shotIndex = SHOT_SLIDES.indexOf(img.dataset.view) >= 0 ? SHOT_SLIDES.indexOf(img.dataset.view) : shotIndex;
        syncLightbox();
        lightbox.hidden = false;
        lightbox.setAttribute('aria-hidden', 'false');
        if (lightboxClose)
            lightboxClose.focus();
        document.body.style.overflow = 'hidden';
    }
    function closeLightbox() {
        lightbox.hidden = true;
        lightbox.setAttribute('aria-hidden', 'true');
        document.body.style.overflow = '';
    }
    function nav(dir) {
        renderShot(shotIndex + dir);
        syncLightbox();
    }
    document.querySelectorAll('img[data-shot]').forEach((img) => {
        img.addEventListener('click', () => openLightbox(img));
    });
    if (lightboxClose)
        lightboxClose.addEventListener('click', closeLightbox);
    if (lightboxPrev)
        lightboxPrev.addEventListener('click', () => nav(-1));
    if (lightboxNext)
        lightboxNext.addEventListener('click', () => nav(1));
    lightbox.addEventListener('click', (e) => { if (e.target === lightbox)
        closeLightbox(); });
    document.addEventListener('keydown', (e) => {
        if (lightbox.hidden)
            return;
        if (e.key === 'Escape')
            closeLightbox();
        if (e.key === 'ArrowLeft')
            nav(-1);
        if (e.key === 'ArrowRight')
            nav(1);
    });
}
/* ---------- badges de GitHub (stars + última release) ---------- */
/* fail-silent: si no hay red o la API limita, los chips quedan ocultos */
async function initGhMeta() {
    const show = (id, text) => {
        const el = document.getElementById(id);
        if (!el)
            return;
        el.querySelector('[data-n]').textContent = text;
        el.hidden = false;
    };
    try {
        const r = await fetch('https://api.github.com/repos/gnacho/netpulse', { headers: { Accept: 'application/vnd.github+json' } });
        if (r.ok) {
            const d = await r.json();
            if (typeof d.stargazers_count === 'number') {
                show('ghStars', `★ ${d.stargazers_count}`);
                const nav = document.getElementById('navStar');
                const c = nav && nav.querySelector('[data-n]');
                if (c) {
                    c.textContent = d.stargazers_count;
                    c.hidden = false;
                }
            }
        }
        const rel = await fetch('https://api.github.com/repos/gnacho/netpulse/releases/latest', { headers: { Accept: 'application/vnd.github+json' } });
        if (rel.ok) {
            const rd = await rel.json();
            if (rd.tag_name)
                show('ghRel', rd.tag_name);
        }
    }
    catch { /* sin red */ }
}
/* ---------- evento de clic en la demo ---------- */
// El clic en la demo es la señal de intención más fuerte de la landing y hasta
// ahora solo contaba como visita normal: se manda como evento de GoatCounter
// (path demo-click) para verlo en las estadísticas y poder filtrar solo
// eventos en goatdash. Delegado y en fase de captura para que funcione con
// cualquier CTA presente o futuro y antes de cualquier navegación.
function initDemoEvent() {
    document.addEventListener('click', (e) => {
        const target = e.target;
        if (!target || typeof target.closest !== 'function')
            return;
        if (!target.closest('a[href*="demo.netpulse.cloudless.club"]'))
            return;
        const gc = window.goatcounter;
        if (!gc || typeof gc.count !== 'function')
            return;
        gc.count({ path: 'demo-click', title: 'Demo click', event: true });
    }, true);
}
/* ---------- menú de navegación en móvil ---------- */
function initNav() {
    const btn = document.getElementById('navBurger');
    const links = document.getElementById('navLinks');
    if (!btn || !links)
        return;
    const setOpen = (open) => {
        links.classList.toggle('open', open);
        btn.setAttribute('aria-expanded', open ? 'true' : 'false');
    };
    const isOpen = () => links.classList.contains('open');
    btn.addEventListener('click', () => setOpen(!isOpen()));
    links.addEventListener('click', (e) => {
        if (e.target.closest('a'))
            setOpen(false);
    });
    document.addEventListener('keydown', (e) => {
        if (e.key === 'Escape' && isOpen()) {
            setOpen(false);
            btn.focus();
        }
    });
    document.addEventListener('click', (e) => {
        const t = e.target;
        if (isOpen() && !links.contains(t) && !btn.contains(t))
            setOpen(false);
    });
    window.matchMedia('(min-width: 861px)').addEventListener('change', (e) => {
        if (e.matches)
            setOpen(false);
    });
}
/* ---------- hero: vídeo de 40 s ----------
   En silencio y en bucle solo mientras se ve; "con sonido" lo reinicia con
   audio y controles. Con movimiento reducido o ahorro de datos no arranca solo. */
function initHeroVideo() {
    const video = document.getElementById('heroVideo');
    const sound = document.getElementById('heroSound');
    const playBtn = document.getElementById('heroPlay');
    if (!video || !sound)
        return;
    const saveData = navigator.connection?.saveData;
    const showPlay = () => { if (playBtn)
        playBtn.hidden = false; };
    const hidePlay = () => { if (playBtn)
        playBtn.hidden = true; };
    const play = () => {
        const p = video.play();
        if (p && typeof p.catch === 'function')
            p.catch(() => { showPlay(); });
    };
    const pause = () => video.pause();
    video.addEventListener('playing', hidePlay);
    if (reduceMotion || saveData) {
        video.loop = false;
        video.controls = true;
        hidePlay();
    }
    else {
        // El vídeo vive debajo del hero: precarga al acercarse, no al cargar.
        if ('IntersectionObserver' in window) {
            const warm = new IntersectionObserver((entries) => {
                entries.forEach((e) => {
                    if (!e.isIntersecting)
                        return;
                    warm.disconnect();
                    if (video.paused && video.preload !== 'auto') {
                        video.preload = 'auto';
                        try {
                            video.load();
                        }
                        catch { /* noop */ }
                    }
                });
            }, { rootMargin: '150px 0px' });
            warm.observe(video);
        }
        let inView = false;
        // Histéresis: arranca al 50% visible y para al 20%, para no parpadear
        // en el borde. Con sonido no se reanuda solo: manda el usuario.
        const setState = (ratio) => {
            if (ratio >= 0.5) {
                inView = true;
                if (video.muted) {
                    play();
                    // Hay navegadores que ignoran play() en silencio sin rechazar.
                    window.setTimeout(() => { if (video.muted && video.paused)
                        showPlay(); }, 1200);
                }
            }
            else if (ratio <= 0.2) {
                inView = false;
                pause();
            }
        };
        if ('IntersectionObserver' in window) {
            new IntersectionObserver((entries) => {
                entries.forEach((e) => setState(e.isIntersecting ? e.intersectionRatio : 0));
            }, { threshold: [0, 0.2, 0.5] }).observe(video);
        }
        else {
            inView = true;
            play();
        }
        document.addEventListener('visibilitychange', () => {
            if (document.visibilityState === 'hidden')
                pause();
            else if (inView && video.muted)
                play();
        });
    }
    sound.addEventListener('click', () => {
        hidePlay();
        video.muted = false;
        video.loop = false;
        video.controls = true;
        try {
            video.currentTime = 0;
        }
        catch { /* noop */ }
        play();
        video.parentElement?.classList.add('has-sound');
    });
    if (playBtn) {
        playBtn.addEventListener('click', () => {
            hidePlay();
            video.muted = true;
            play();
        });
    }
}
document.addEventListener('DOMContentLoaded', () => {
    initAppearance();
    initNav();
    initBackgroundCanvas();
    renderTicker();
    renderAlerts();
    initReveals();
    initTheater();
    initCopy();
    initTrafficRanges();
    initSlider();
    initLightbox();
    initDemoEvent();
    heroCountUps();
    renderFootDemo();
    initGhMeta();
    initHeroVideo();
});
