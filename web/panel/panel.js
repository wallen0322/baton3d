(function () {
  'use strict';
  var $ = function (id) { return document.getElementById(id); };
  function el(tag, attrs, kids) {
    var n = document.createElement(tag);
    Object.keys(attrs || {}).forEach(function (k) {
      if (k === 'text') n.textContent = attrs[k];
      else if (k.slice(0, 2) === 'on') n.addEventListener(k.slice(2), attrs[k]);
      else if (attrs[k] !== false && attrs[k] != null) n.setAttribute(k, attrs[k] === true ? '' : attrs[k]);
    });
    (kids || []).forEach(function (c) { if (c) n.appendChild(typeof c === 'string' ? document.createTextNode(c) : c); });
    return n;
  }
  function clone(o) { return JSON.parse(JSON.stringify(o)); }
  function same(a, b) { return JSON.stringify(a) === JSON.stringify(b); }
  function fail(e) { $('warn').hidden = false; $('warn').textContent = '出错了：' + (e && e.message || e); }

  // ================= 传输：独立网页走 HTTP；内嵌在宿主里走 MCP Apps 的 postMessage =================
  var embedded = window.parent !== window;
  var codex = !embedded && location.pathname === '/codex/tune' && window.codexRound;
  var host = { context: {}, capabilities: {}, pending: {}, seq: 0 };
  function rpcSend(msg) { window.parent.postMessage(msg, '*'); }
  function rpc(method, params) {
    return new Promise(function (resolve, reject) {
      var id = ++host.seq;
      host.pending[id] = { resolve: resolve, reject: reject };
      rpcSend({ jsonrpc: '2.0', id: id, method: method, params: params || {} });
    });
  }
  function rpcNotify(method, params) { rpcSend({ jsonrpc: '2.0', method: method, params: params || {} }); }
  window.addEventListener('message', function (e) {
    if (!embedded || e.source !== window.parent) return;
    var m = e.data;
    if (!m || m.jsonrpc !== '2.0') return;
    if (m.method === undefined) {
      var p = host.pending[m.id];
      if (!p) return;
      delete host.pending[m.id];
      if (m.error) { var err = new Error(m.error.message || '宿主拒绝了请求'); err.code = m.error.code; p.reject(err); } else p.resolve(m.result);
    } else if (m.id !== undefined) {
      if (m.method === 'ui/resource-teardown' || m.method === 'ping') rpcSend({ jsonrpc: '2.0', id: m.id, result: {} });
      else rpcSend({ jsonrpc: '2.0', id: m.id, error: { code: -32601, message: 'Method not found' } });
    } else if (m.method === 'ui/notifications/host-context-changed') {
      Object.assign(host.context, m.params || {});
      syncDisplayMode();
    } else if (m.method === 'ui/notifications/tool-result') {
      var sc = (m.params || {}).structuredContent || {};
      if (sc.reason) { $('info').hidden = false; $('info').textContent = 'AI 替你调了面板：' + sc.reason; }
    }
  });
  function connectHost() {
    var hello = rpc('ui/initialize', {
      protocolVersion: '2026-01-26',
      appInfo: { name: 'baton3d', version: '0.0.1' },
      appCapabilities: { availableDisplayModes: ['inline', 'fullscreen'] }
    });
    var timeout = new Promise(function (_, reject) { setTimeout(function () { reject(new Error('宿主没有回应面板的握手')); }, 10000); });
    return Promise.race([hello, timeout]).then(function (r) {
      host.context = (r && r.hostContext) || {};
      host.capabilities = (r && r.hostCapabilities) || {};
      rpcNotify('ui/notifications/initialized');
      document.body.classList.add('embedded');
      syncDisplayMode();
      if (window.ResizeObserver) {
        new ResizeObserver(function () {
          rpcNotify('ui/notifications/size-changed', { width: Math.ceil(document.documentElement.scrollWidth), height: Math.ceil(document.documentElement.scrollHeight) });
        }).observe(document.body);
      }
    });
  }
  function syncDisplayMode() {
    var modes = host.context.availableDisplayModes || [];
    $('fullscreen').hidden = modes.indexOf('fullscreen') < 0;
    $('fullscreen').textContent = host.context.displayMode === 'fullscreen' ? '收起面板' : '放大面板';
  }
  function api(op, args) {
    if (codex) return codex.api(op, args);
    if (embedded) {
      return rpc('tools/call', { name: 'tuner_api', arguments: { op: op, args: args || {} } }).then(function (r) {
        if (r.isError) throw new Error(((r.content || [])[0] || {}).text || '工具调用失败');
        return r.structuredContent;
      });
    }
    return fetch('/api/' + op, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(args || {}) })
      .then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error || r.status); return j; }); });
  }
  function tellModelQuietly(text) {   // 把现状悄悄同步给模型，不打断对话
    if (embedded && text) rpc('ui/update-model-context', { content: [{ type: 'text', text: text }] }).catch(function () {});
  }

  // ================= 小数学：机位、投影、插值 =================
  function sub(a, b) { return [a[0] - b[0], a[1] - b[1], a[2] - b[2]]; }
  function add(a, b) { return [a[0] + b[0], a[1] + b[1], a[2] + b[2]]; }
  function mul(a, k) { return [a[0] * k, a[1] * k, a[2] * k]; }
  function dot(a, b) { return a[0] * b[0] + a[1] * b[1] + a[2] * b[2]; }
  function cross(a, b) { return [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]]; }
  function len(a) { return Math.sqrt(dot(a, a)); }
  function norm(a) { var l = len(a) || 1; return mul(a, 1 / l); }
  function r4(v) { return Math.round(v * 10000) / 10000; }
  function tidyCam(c) { return { pos: c.pos.map(r4), target: c.target.map(r4), lens: Math.round(c.lens * 10) / 10 }; }
  function polar(c) { var d = sub(c.pos, c.target), L = len(d); return { dist: L, az: Math.atan2(d[1], d[0]), el: Math.asin(Math.max(-1, Math.min(1, d[2] / L))) }; }
  function fromPolar(target, p, lens) {
    var c = Math.cos(p.el);
    return { pos: [target[0] + p.dist * c * Math.cos(p.az), target[1] + p.dist * c * Math.sin(p.az), target[2] + p.dist * Math.sin(p.el)], target: target.slice(), lens: lens };
  }
  function camAxes(c) { var f = norm(sub(c.target, c.pos)), r = norm(cross(f, [0, 0, 1])); return { f: f, r: r, u: cross(r, f) }; }
  function project(world, c) {   // 世界坐标 -> 画面上的位置（0~1，原点在左上）。和 Blender 的镜头算法一致
    var ax = camAxes(c), d = sub(world, c.pos), z = dot(d, ax.f);
    if (z <= 0.001) return null;
    var hw = scene.sensor / 2 / c.lens, hh = hw / scene.aspect;
    return [0.5 + dot(d, ax.r) / z / (2 * hw), 0.5 - dot(d, ax.u) / z / (2 * hh)];
  }
  var EASE = {
    linear: { label: '匀速', f: function (t) { return t; } },
    inout: { label: '缓入缓出', f: function (t) { return t * t * (3 - 2 * t); } },
    out: { label: '先快后慢', f: function (t) { return 1 - (1 - t) * (1 - t); } },
    'in': { label: '先慢后快', f: function (t) { return t * t; } }
  };
  var DEG = Math.PI / 180;
  function wrapPi(a) { while (a > Math.PI) a -= 2 * Math.PI; while (a < -Math.PI) a += 2 * Math.PI; return a; }
  function totalTime(sh) { return Math.round(sh.segs.reduce(function (a, g) { return a + g.seconds; }, 0) * 10) / 10; }
  function segAt(sh, t) {   // 整段的第 t 刻（0~1）落在第几段、这一段里走了多少（0~1）
    var x = Math.max(0, Math.min(1, t)) * totalTime(sh), acc = 0, last = sh.segs.length - 1;
    for (var k = 0; k <= last; k++) {
      var d = sh.segs[k].seconds;
      if (x <= acc + d + 1e-9 || k === last) return { k: k, u: Math.max(0, Math.min(1, (x - acc) / d)) };
      acc += d;
    }
  }
  function segTurn(sh, k) {   // 这一段里镜头绕主体转了多少。叠加过“左绕/右绕”时记着总量，可以超过半圈
    var g = sh.segs[k];
    return g.daz != null ? g.daz : wrapPi(polar(sh.points[k + 1]).az - polar(sh.points[k]).az);
  }
  function poseAt(sh, t) {
    var at = segAt(sh, t), g = sh.segs[at.k], a = sh.points[at.k], b = sh.points[at.k + 1];
    var e = (EASE[g.ease] || EASE.inout).f(at.u), pa = polar(a), pb = polar(b);
    var target = [0, 1, 2].map(function (j) { return a.target[j] + (b.target[j] - a.target[j]) * e; });
    return tidyCam(fromPolar(target, { dist: pa.dist * Math.pow(pb.dist / pa.dist, e), az: pa.az + segTurn(sh, at.k) * e, el: pa.el + (pb.el - pa.el) * e },
      a.lens + (b.lens - a.lens) * e));
  }
  function tidyShots(sh) {   // 旧格式（整条路线一个时长、一个节奏）换成一段一段的
    if (!sh || !sh.points || sh.points.length < 2) return null;
    var n = sh.points.length - 1;
    if (!sh.segs || sh.segs.length !== n) {
      var each = Math.max(0.5, Math.round((sh.seconds || 4) / n * 2) / 2);
      sh.segs = sh.points.slice(1).map(function () { return { seconds: each, ease: n > 1 ? 'linear' : (sh.ease || 'inout'), moves: [], custom: true }; });
    }
    delete sh.seconds; delete sh.ease; delete sh.preset;
    return sh;
  }
  // 可以叠加的基本运动。都是“在这一段落点现在的位置上再走一步”，所以点几个就叠几个，同一个点两次就是走两步
  function repolar(c, change) { var p = polar(c); change(p); return fromPolar(c.target, p, c.lens); }
  function truck(c, k) { var s = mul(camAxes(c).r, polar(c).dist * k); return { pos: add(c.pos, s), target: add(c.target, s), lens: c.lens }; }
  var MOVES = [
    { name: '推近', tip: '离主体更近', f: function (c) { return repolar(c, function (p) { p.dist *= 0.72; }); } },
    { name: '拉远', tip: '离主体更远', f: function (c) { return repolar(c, function (p) { p.dist /= 0.72; }); } },
    { name: '左绕', tip: '绕着主体往左转 30°', daz: -30 * DEG, f: function (c) { return repolar(c, function (p) { p.az -= 30 * DEG; }); } },
    { name: '右绕', tip: '绕着主体往右转 30°', daz: 30 * DEG, f: function (c) { return repolar(c, function (p) { p.az += 30 * DEG; }); } },
    { name: '升高', tip: '镜头升高，更俯视', f: function (c) { return repolar(c, function (p) { p.el = Math.min(1.35, p.el + 10 * DEG); }); } },
    { name: '降低', tip: '镜头降低，更平视', f: function (c) { return repolar(c, function (p) { p.el = Math.max(0.02, p.el - 10 * DEG); }); } },
    { name: '左移', tip: '镜头整体往左平移', f: function (c) { return truck(c, -0.18); } },
    { name: '右移', tip: '镜头整体往右平移', f: function (c) { return truck(c, 0.18); } }
  ];
  function tally(list) {   // ['右绕','右绕','推近'] -> '右绕 ×2 + 推近'
    var order = [], count = {};
    list.forEach(function (m) { if (!count[m]) { count[m] = 0; order.push(m); } count[m]++; });
    return order.map(function (m) { return m + (count[m] > 1 ? ' ×' + count[m] : ''); }).join(' + ');
  }
  function samplePoses(shots, count) {
    var out = [];
    for (var i = 0; i < count; i++) out.push(poseAt(shots, count === 1 ? 0 : i / (count - 1)));
    return out;
  }

  // ================= 状态 =================
  var panel, base, state, scene = null;
  var history = [], shown = -1, busy = false;
  var tabs = [], tab = null, mode = 'photo';
  var armed = null;          // 标记：等用户点画面时要放下去的那句话
  var selected = null;       // 摆放：当前选中的东西
  var updaters = [];         // 当前这组参数的“按状态刷新显示”函数
  var flip = null, playing = null;
  function S() { var st = state._stage; if (st.shots && !st.shots.segs) st.shots = tidyShots(st.shots); return st; }
  function baseCam() { return scene && scene.camera; }
  var shotView = null;       // 运镜里正在看什么：{ i: 第几个机位 }（选中了，拖画面就是在调它）或 { t: 0~1 }（路线上的某一刻）
  function shotOn() { return tab === 'shots' && !!S().shots && !!shotView; }
  function shotSel() { return shotOn() && shotView.i != null && S().shots.points[shotView.i] ? shotView.i : null; }
  function shotName(i, n) { return i === 0 ? '起点' : (i === n - 1 ? '落点' : '机位 ' + i); }
  function segIndex() {   // 现在在弄的是第几段：选中一个机位时，是“走到它”的那一段
    var sh = S().shots;
    if (!sh || !shotOn()) return 0;
    return shotView.i != null ? Math.max(0, Math.min(sh.segs.length - 1, shotView.i - 1)) : segAt(sh, shotView.t).k;
  }
  function newShots() {   // 起点先用“取景”里定的画面，第 1 段先原地不动
    var c = tidyCam(S().camera || baseCam());
    S().shots = { points: [c, clone(c)], segs: [{ seconds: 3, ease: 'inout', moves: [] }] };
    shotView = { i: 1 };
  }
  function applyMove(m) {   // 给当前这一段叠加一种运动：把它的落点再往前走一步。后面的段整体跟着走，它们各自的运动不变
    var k = playing && playing.seg != null ? playing.seg : null;
    stopPlay();
    if (!S().shots) newShots();
    var sh = S().shots;
    if (k == null || !sh.segs[k]) k = segIndex();
    var g = sh.segs[k], turn = segTurn(sh, k);
    for (var j = k + 1; j < sh.points.length; j++) sh.points[j] = tidyCam(m.f(sh.points[j]));
    g.moves.push(m.name);
    g.daz = r4(turn + (m.daz || 0));
    shotView = { i: k + 1 };
    if (mode !== 'box') setMode('box');
    buildPane(); sync();
    play(pointTime(sh, k), pointTime(sh, k + 1), k);  // 马上把这一段播一遍
  }
  function curCam() { var i = shotSel(); return i != null ? S().shots.points[i] : (S().camera || baseCam()); }
  function viewCam() { return shotOn() && shotView.t != null ? poseAt(S().shots, shotView.t) : curCam(); }
  function shownCam() { var h = history[shown]; return (h && h.state._stage.camera) || baseCam(); }
  function setCam(c) {
    c = tidyCam(c);
    var i = shotSel();
    if (i != null) {
      var sh = S().shots;
      sh.points[i] = c;
      [i - 1, i].forEach(function (k) { if (sh.segs[k]) { sh.segs[k].custom = true; delete sh.segs[k].daz; } });
      sync(); return;
    }
    var b = baseCam();
    S().camera = (b && len(sub(c.pos, b.pos)) < 0.0015 && len(sub(c.target, b.target)) < 0.0015 && Math.abs(c.lens - b.lens) < 0.2) ? null : c;
    sync();
  }
  function thing(id) { return Object.assign({ dx: 0, dy: 0, dz: 0, turn: 0, scale: 1, hidden: false }, S().things[id]); }
  function setThing(id, patch) {
    var t = Object.assign(thing(id), patch);
    t.dx = r4(t.dx); t.dy = r4(t.dy); t.dz = r4(t.dz); t.turn = Math.round(t.turn); t.scale = Math.round(t.scale * 100) / 100;
    if (!t.dx && !t.dy && !t.dz && !t.turn && t.scale === 1 && !t.hidden) delete S().things[id]; else S().things[id] = t;
    sync();
  }
  function imageKey(s) { var c = clone(s); c._stage.pins = []; c._stage.shots = null; return JSON.stringify(c); }
  function controlsKey(s) { var c = clone(s); delete c._stage; return JSON.stringify(c); }
  function stale() { return shown >= 0 && imageKey(state) !== imageKey(history[shown].state); }
  function ctlChanged(c) { return c.type !== 'request' && !same(state[c.id], base[c.id]); }
  function touched(id) {
    var s = S();
    function any(cat) { return controlsIn(cat).some(ctlChanged); }
    if (id === 'cam') return !!s.camera || any('镜头');
    if (id === 'place') return Object.keys(s.things).length > 0 || (s.split || []).length > 0;
    if (id === 'light') return Math.abs(s.light_turn) > 0.5;
    if (id === 'shots') return !!s.shots;
    if (id === 'pins') return s.pins.length > 0;
    if (id === 'c:质感' && s.pins.some(function (p) { return p.kind === 'look'; })) return true;
    if (id.slice(0, 2) === 'c:') return any(id.slice(2));
    return false;
  }

  function sync(lite) {   // lite：正在画面上的输入框里打字，不能重画标记，否则输入框会丢焦点
    if (codex) codex.changed();
    updaters.forEach(function (f) { f(); });
    tabs.forEach(function (t) { if (t.node) t.node.classList.toggle('touched', touched(t.id)); });
    cats.forEach(function (c) { c.node.classList.toggle('touched', catTouched(c.name)); });
    var dirty = stale();
    $('stage').classList.toggle('dirty', dirty && mode === 'photo');
    if (!lite) { drawPins(); box.apply(); drawMap(); }
    if (dirty && $('auto').checked && mode === 'photo' && !flip) scheduleAuto();
    scheduleSave();
  }
  // 每次改动稍等一下就存到服务端并同步给模型：用户不点按钮、直接在对话里说“就这样”，模型也读得到最新的
  var saveTimer = null, savedKey = null;
  function scheduleSave() {
    if (!$('sent').hidden && !$('done').disabled) notice('');   // 交出去之后又动了东西：那句“已放进输入框”就不作数了
    clearTimeout(saveTimer);
    saveTimer = setTimeout(function () {
      var key = JSON.stringify(state);
      if (key === savedKey) return;
      api('sync', { state: clone(state) }).then(function (r) { savedKey = key; tellModelQuietly(r.context); }).catch(function () {});
    }, 1200);
  }
  var autoTimer = null;
  function scheduleAuto() { clearTimeout(autoTimer); autoTimer = setTimeout(function () { if (!busy) render(); }, 500); }

  // ================= 预览、历史、放大 =================
  function setBusy(on, text) {
    busy = on;
    $('stage').dataset.busy = text || '渲染中…';
    $('stage').classList.toggle('busy', on);
    $('render').disabled = on;
  }
  function stopFlip() {
    if (flip) { clearInterval(flip); flip = null; if (shown >= 0) $('img-main').src = history[shown].image; }
    $('stage').classList.remove('flip');
    var clip = $('clip');
    if (!clip.hidden) { clip.pause(); clip.hidden = true; }
  }
  function show(i) {
    stopFlip();
    shown = i;
    var h = history[i];
    $('img-main').src = h.image;
    $('badge').textContent = i === 0 ? '成品' : '预览 ' + i;
    $('timing').textContent = (h.q ? h.q + ' · ' : '') + '出图 ' + h.seconds.toFixed(2) + ' 秒';   // 用户据此知道“点一下渲染要等多久”
    $('zoom').hidden = true; $('zoom-mark').hidden = true;
    $('strip').innerHTML = '';
    history.forEach(function (x, j) {
      var b = el('button', { type: 'button', title: j === 0 ? '成品' : '预览 ' + j,
        onclick: function () { state = clone(x.state); show(j); buildPane(); sync(); if (mode === 'box') setMode('box'); } }, [el('img', { src: x.image, alt: '' })]);
      if (j === i) b.className = 'on';
      $('strip').appendChild(b);
    });
    if ($('strip').lastChild) $('strip').lastChild.scrollIntoView({ block: 'nearest', inline: 'end' });
  }
  // ---------- 预览清晰度 ----------
  var presets = [], quality = null, timed = {}, lastTimed = null;
  function qKey(q) { return q.height + '/' + q.samples; }
  function guess(q) {   // 这一档大概要等几秒：出过就用实测的，没出过按“像素 × 采样”从最近一次实测推算
    if (timed[qKey(q)]) return timed[qKey(q)];
    if (!lastTimed) return null;
    var fixed = Math.min(0.35, lastTimed.t * 0.6), work = function (x) { return x.height * x.height * x.samples; };
    return fixed + (lastTimed.t - fixed) * work(q) / work(lastTimed.q);
  }
  function secs(t) { return t < 10 ? t.toFixed(1) : String(Math.round(t)); }
  function qLabel(q) { var p = presets.filter(function (x) { return qKey(x) === qKey(q); })[0]; return p ? p.label : q.height + 'p'; }
  function buildQuality() {
    var sel = $('quality'), isPreset = presets.some(function (p) { return qKey(p) === qKey(quality); });
    sel.innerHTML = '';
    presets.forEach(function (p) {
      var t = guess(p);
      sel.appendChild(el('option', { value: qKey(p), selected: qKey(p) === qKey(quality) }, [p.label + (t ? ' · ' + (timed[qKey(p)] ? '' : '约 ') + secs(t) + ' 秒' : '')]));
    });
    sel.appendChild(el('option', { value: 'custom', selected: !isPreset }, ['自定义…']));
    $('custom').hidden = isPreset;
    if (document.activeElement !== $('q-height')) $('q-height').value = quality.height;
    if (document.activeElement !== $('q-samples')) $('q-samples').value = quality.samples;
  }
  $('quality').addEventListener('change', function () {
    var p = presets.filter(function (x) { return qKey(x) === $('quality').value; })[0];
    quality = p ? { height: p.height, samples: p.samples } : { height: quality.height + 10, samples: quality.samples };   // 自定义：从当前这档出发，自己改
    buildQuality();
    if (!p) $('q-height').focus();
  });
  ['q-height', 'q-samples'].forEach(function (id) {
    $(id).addEventListener('change', function () {
      quality = { height: Math.max(240, Math.min(2160, Math.round(Number($('q-height').value) || 480))), samples: Math.max(4, Math.min(512, Math.round(Number($('q-samples').value) || 32))) };
      buildQuality();
    });
  });
  function noteTime(q, t) { timed[qKey(q)] = t; lastTimed = { q: q, t: t }; buildQuality(); }

  function render() {
    if (busy) return Promise.resolve();
    if (shotOn()) return peekShot();      // 在运镜里：出正在看的这个机位的真图
    var snapshot = clone(state);
    setBusy(true);
    var q = clone(quality);
    return api('render', { state: snapshot, quality: q, keep_quality: true }).then(function (r) {
      tellModelQuietly(r.context);
      noteTime(q, r.total_seconds);
      history.push({ image: r.image, state: snapshot, seconds: r.total_seconds, hidden: r.hidden || [], q: qLabel(q) });
      show(history.length - 1);
      setMode('photo', true);
      sync();
    }).catch(fail).then(function () { setBusy(false); });
  }
  $('render').addEventListener('click', render);
  $('reset').addEventListener('click', function () { if (!state) return; state = clone(base); selected = null; editing = null; buildPane(); sync(); if (mode === 'box') setMode('box'); });
  function hold(on) { if (mode === 'photo') $('stage').classList.toggle('holding', on); }
  ['mousedown', 'touchstart'].forEach(function (e) { $('hold').addEventListener(e, function (ev) { ev.preventDefault(); hold(true); }); });
  ['mouseup', 'mouseleave', 'touchend', 'touchcancel'].forEach(function (e) { $('hold').addEventListener(e, function () { hold(false); }); });
  function typing(e) { return /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName) && e.target.type !== 'range' && e.target.type !== 'checkbox'; }
  document.addEventListener('keydown', function (e) {
    if (e.code === 'Space' && !typing(e)) { e.preventDefault(); hold(true); }
    if (e.key === 'Escape' && armed) { armed = null; buildPane(); }
  });
  document.addEventListener('keyup', function (e) { if (e.code === 'Space') hold(false); });

  $('stage').addEventListener('click', function (e) {
    if (mode !== 'photo' || busy || shown < 0 || e.target.closest('.zoom') || e.target.closest('.pin') || e.target.closest('.pin-edit')) return;
    if (e.target.id === 'clip') return;                      // 视频自己的播放条
    if (flip) { show(shown); if (tabInfo(tab).box) setMode('box'); sync(); return; }   // 小样或机位真图：点一下回去
    if (tabInfo(tab).box) return setMode('box');              // 正在摆机位或摆东西：点画面回到白模接着摆
    if (editing) { editing = null; drawPins(); return; }
    var rect = $('stage').getBoundingClientRect();
    var x = (e.clientX - rect.left) / rect.width, y = (e.clientY - rect.top) / rect.height;
    if (tab === 'pins') return placePin(x, y);
    var cur = history[shown];
    setBusy(true);
    api('render', { state: cur.state, zoom: [x, y] }).then(function (r) {
      $('img-zoom').src = r.image; $('zoom').hidden = false;
      var m = $('zoom-mark');
      m.style.left = r.crop[0] * 100 + '%'; m.style.top = r.crop[1] * 100 + '%';
      m.style.width = r.crop[2] * 100 + '%'; m.style.height = r.crop[3] * 100 + '%';
      m.hidden = false;
    }).catch(fail).then(function () { setBusy(false); });
  });
  $('zoom-close').addEventListener('click', function (e) { e.stopPropagation(); $('zoom').hidden = true; $('zoom-mark').hidden = true; });

  // ================= 标记：点一下画面，写一句话，可以附一张参考图 =================
  var editing = null;        // 正在画面上改字的那个标记
  var refCache = {};         // 参考图文件名 -> 图片内容，免得每次重画都向服务端要
  // 一样东西默认整体动。面板定义里写了 parts 的，可以“拆开”成几个部分各自动；状态里的 split 记着哪些拆开了
  function splitList() { return S().split || []; }
  function isSplit(id) { return splitList().indexOf(id) >= 0; }
  function sceneThing(id) { return scene ? scene.things.filter(function (x) { return x.id === id; })[0] : null; }
  function partsOf(id) { return scene ? scene.things.filter(function (x) { return x.parent === id; }) : []; }
  function ownerOf(thingId, partId) { return partId && isSplit(thingId) ? partId : (thingId || null); }   // 这块网格现在跟着谁动
  function activeThings() {   // 现在各自能动的单位：拆开了的东西换成它的各个部分，排在它原来的位置上
    var out = [];
    if (scene) scene.things.forEach(function (t) { if (!t.parent) out = out.concat(isSplit(t.id) && partsOf(t.id).length ? partsOf(t.id) : [t]); });
    return out;
  }
  function rel(from, to, s) {   // “to 的落脚点”在以 from 为中心转、缩放之后去了哪：返回新的位置
    var a = s.turn * Math.PI / 180, c = Math.cos(a), n = Math.sin(a), x = to[0] - from[0], y = to[1] - from[1], z = to[2] - from[2];
    return [from[0] + s.scale * (c * x - n * y), from[1] + s.scale * (n * x + c * y), from[2] + s.scale * z];
  }
  function splitThing(id) {   // 拆开：各部分留在原地不动，只是从此各管各的
    var whole = sceneThing(id), s = thing(id), parts = partsOf(id);
    if (!whole || !parts.length || isSplit(id)) return;
    parts.forEach(function (p) {
      var at = rel(whole.pivot, p.pivot, s);
      var t = { dx: r4(at[0] + s.dx - p.pivot[0]), dy: r4(at[1] + s.dy - p.pivot[1]), dz: r4(at[2] + s.dz - p.pivot[2]), turn: s.turn, scale: s.scale, hidden: s.hidden };
      if (t.dx || t.dy || t.dz || t.turn || t.scale !== 1 || t.hidden) S().things[p.id] = t;
    });
    delete S().things[id];
    S().split = splitList().concat([id]);
    S().pins.forEach(function (p) {   // 原来标在整体上的标记，归到离它最近的那个部分
      if (p.on !== id || !p.world) return;
      var best = parts[0], far = Infinity;
      parts.forEach(function (q) { var d = Math.pow(p.world[0] - q.pivot[0], 2) + Math.pow(p.world[1] - q.pivot[1], 2); if (d < far) { far = d; best = q; } });
      p.on = best.id;
    });
    selected = parts[0].id;
    buildPane(); sync();
  }
  function mergeThing(id) {   // 合并：以第一个部分现在的位置为准，其余部分回到和它原来的相对位置
    var whole = sceneThing(id), parts = partsOf(id);
    if (!whole || !parts.length || !isSplit(id)) return;
    var main = parts[0], s = thing(main.id), at = rel(whole.pivot, main.pivot, s);
    var t = { dx: r4(main.pivot[0] + s.dx - at[0]), dy: r4(main.pivot[1] + s.dy - at[1]), dz: r4(main.pivot[2] + s.dz - at[2]), turn: s.turn, scale: s.scale, hidden: s.hidden };
    parts.forEach(function (p) { delete S().things[p.id]; S().pins.forEach(function (q) { if (q.on === p.id) q.on = id; }); });
    if (t.dx || t.dy || t.dz || t.turn || t.scale !== 1 || t.hidden) S().things[id] = t;
    S().split = splitList().filter(function (x) { return x !== id; });
    if (!S().split.length) delete S().split;
    selected = id;
    buildPane(); sync();
  }
  function pivotOf(id) { var t = scene && scene.things.filter(function (x) { return x.id === id; })[0]; return t && t.pivot; }
  function carry(point, on, things, back) {   // back：从画面上的位置换回成品摆放下的位置
    var t = on && things[on], c = pivotOf(on);
    if (!t || !c) return point;
    var k = t.scale || 1, a = (t.turn || 0) * Math.PI / 180 * (back ? -1 : 1), cs = Math.cos(a), sn = Math.sin(a), x, y, z;
    if (back) {
      x = point[0] - c[0] - (t.dx || 0); y = point[1] - c[1] - (t.dy || 0); z = point[2] - c[2] - (t.dz || 0);
      return [r4((cs * x - sn * y) / k + c[0]), r4((sn * x + cs * y) / k + c[1]), r4(z / k + c[2])];
    }
    x = (point[0] - c[0]) * k; y = (point[1] - c[1]) * k; z = (point[2] - c[2]) * k;
    return [cs * x - sn * y + c[0] + (t.dx || 0), sn * x + cs * y + c[1] + (t.dy || 0), z + c[2] + (t.dz || 0)];
  }
  function thingGone(id) {   // 标记所在的那样东西，现在画面里是不是看不到了
    if (!id || !scene) return false;
    if (mode === 'box') return thing(id).hidden || !scene.meshes.some(function (m) { return m.thing === id || m.part === id; });
    var h = history[shown];
    return !!h && (h.hidden || []).indexOf(id) >= 0;
  }
  function grow(t) { t.style.height = 'auto'; t.style.height = Math.min(140, Math.max(30, t.scrollHeight)) + 'px'; }

  function refImg(name) {
    var img = el('img', { alt: '参考图', draggable: 'false' });
    if (refCache[name]) img.src = refCache[name];
    else api('ref', { ref: name }).then(function (r) { refCache[name] = r.image; img.src = r.image; }).catch(function () { img.alt = '参考图不在了'; });
    return img;
  }
  function readImage(file) {   // 缩到长边 1280 以内再传，够 AI 看清材质和造型，也不会把消息撑得太大
    return new Promise(function (resolve, reject) {
      var bad = function () { reject(new Error('这张图打不开，换一张 JPG 或 PNG 试试')); };
      var reader = new FileReader();
      reader.onerror = bad;
      reader.onload = function () {
        var img = new Image();
        img.onerror = bad;
        img.onload = function () {
          var k = Math.min(1, 1280 / Math.max(img.naturalWidth, img.naturalHeight));
          var c = document.createElement('canvas');
          c.width = Math.max(1, Math.round(img.naturalWidth * k)); c.height = Math.max(1, Math.round(img.naturalHeight * k));
          var g = c.getContext('2d');
          g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height);   // 透明底的图垫成白底
          g.drawImage(img, 0, 0, c.width, c.height);
          resolve(c.toDataURL('image/jpeg', 0.86));
        };
        img.src = reader.result;
      };
      reader.readAsDataURL(file);
    });
  }
  function attachRef(p, file) {
    if (!file || !/^image\//.test(file.type)) return fail('参考图需要是一张图片');
    readImage(file).then(function (data) {
      return api('attach', { image: data }).then(function (r) { refCache[r.ref] = data; p.ref = r.ref; buildPane(); sync(); });
    }).catch(fail);
  }
  function pickImage(p) {
    var f = el('input', { type: 'file', accept: 'image/*', hidden: true });
    f.addEventListener('change', function () { var file = f.files && f.files[0]; f.remove(); if (file) attachRef(p, file); });
    document.body.appendChild(f);
    f.click();
  }
  function pasteImage(p) {   // 在输入框里直接粘贴一张图，也算附参考图
    return function (e) {
      var items = (e.clipboardData && e.clipboardData.items) || [];
      for (var i = 0; i < items.length; i++) {
        if (items[i].kind === 'file' && /^image\//.test(items[i].type)) { e.preventDefault(); attachRef(p, items[i].getAsFile()); return; }
      }
    };
  }
  function refControl(p) {
    if (!p.ref) return btn('＋ 参考图', function () { pickImage(p); }, 'small ghost');
    return el('span', { 'class': 'refchip', title: '参考图。AI 会照这张图的样子来做' }, [refImg(p.ref),
      el('button', { type: 'button', 'aria-label': '去掉参考图', onclick: function (e) { e.stopPropagation(); delete p.ref; buildPane(); sync(); } }, ['✕'])]);
  }

  // 材质参考图：想要某张图里的材质或质感。面板没法把一张图变成材质，所以它和标记一样交给 AI 下一版做，只是不用在画面上点位置
  function pickLook() {
    var f = el('input', { type: 'file', accept: 'image/*', hidden: true });
    f.addEventListener('change', function () {
      var file = f.files && f.files[0]; f.remove();
      if (!file) return;
      var p = { id: nextPinId(), text: '', world: null, on: (panel.things || [])[0] ? panel.things[0].id : null, kind: 'look' };
      S().pins.push(p);
      attachRef(p, file);
    });
    document.body.appendChild(f);
    f.click();
  }
  function lookRefs(pane) {
    pane.appendChild(row([el('span', { 'class': 'dim', text: '想要某张图里的材质或质感？附上图，交给 AI 下一版照着做（这里预览不了）。' }),
      el('span', { 'class': 'grow' }), btn('＋ 照一张参考图来', pickLook, 'small ghost')]));
    S().pins.forEach(function (p, i) {
      if (p.kind !== 'look') return;
      var who = el('select', { 'class': 'small', 'aria-label': '参考图用在哪样东西上', onchange: function () { p.on = who.value || null; sync(); } },
        [el('option', { value: '' }, ['整个画面'])].concat((panel.things || []).map(function (t) { return el('option', { value: t.id }, [t.label]); })));
      who.value = p.on || '';
      var say = el('input', { type: 'text', maxlength: 200, placeholder: '想要图里的什么？例如：这种哑光的金属质感', 'aria-label': '对这张参考图的说明',
        oninput: function () { p.text = say.value; sync(); }, onpaste: pasteImage(p) });
      say.value = p.text;
      pane.appendChild(el('div', { 'class': 'lookrow' }, [refControl(p), who, say,
        el('button', { type: 'button', 'class': 'small ghost', 'aria-label': '去掉这条材质参考', onclick: function () { S().pins.splice(i, 1); buildPane(); sync(); } }, ['✕'])]));
    });
  }

  function drawPins() {
    var layer = $('pins');
    layer.innerHTML = '';
    if (!scene || shown < 0 || flip || playing) return;
    var cam = mode === 'box' ? viewCam() : shownCam();
    var things = mode === 'box' ? S().things : history[shown].state._stage.things;
    var rect = $('stage').getBoundingClientRect();
    S().pins.forEach(function (p, i) {
      if (!p.world) return;
      var xy = project(carry(p.world, p.on, things), cam);
      if (!xy || xy[0] < 0 || xy[0] > 1 || xy[1] < 0 || xy[1] > 1) return;
      var open = editing === p.id && mode === 'photo';
      var node = el('div', { 'class': 'pin' + (xy[0] > 0.55 ? ' flip' : '') + (thingGone(p.on) ? ' ghost' : '') + (open ? ' editing' : ''),
        style: 'left:' + xy[0] * 100 + '%;top:' + xy[1] * 100 + '%' }, [String(i + 1)]);
      if (!open && (p.text || p.ref)) {
        node.appendChild(el('span', { 'class': 'label' }, [p.ref ? refImg(p.ref) : null, el('b', { text: p.text || '照参考图来' })]));
      }
      bindPin(node, p);
      layer.appendChild(node);
      if (open) layer.appendChild(pinEditor(p, xy, rect));
    });
    var f = layer.querySelector('[data-pin-edit]');
    if (f) {
      grow(f);
      if (document.activeElement !== f) { f.focus(); f.setSelectionRange(f.value.length, f.value.length); }
    }
  }
  function pinEditor(p, xy, rect) {   // 输入框贴着标记，但整体留在画面里：靠边时往里收，靠下时改到标记上方
    var w = Math.min(290, rect.width - 12), left = Math.max(6, Math.min(rect.width - w - 6, xy[0] * rect.width - w / 2));
    var place = xy[1] > 0.55 ? 'bottom:' + ((1 - xy[1]) * rect.height + 17) + 'px' : 'top:' + (xy[1] * rect.height + 17) + 'px';
    function close() { editing = null; drawPins(); }
    function stop(e) { e.stopPropagation(); }
    var ta = el('textarea', { rows: 1, placeholder: '写一句话：加什么、改什么、换成什么', maxlength: 200, 'data-pin-edit': p.id,
      oninput: function () { p.text = ta.value; grow(ta); sync(true); },
      onkeydown: function (e) { if ((e.key === 'Enter' && !e.shiftKey && !e.isComposing) || e.key === 'Escape') { e.preventDefault(); close(); } },
      onpaste: pasteImage(p) });
    ta.value = p.text;
    return el('div', { 'class': 'pin-edit', style: 'left:' + left + 'px;width:' + w + 'px;' + place, onclick: stop, onpointerdown: stop }, [ta,
      el('div', { 'class': 'edit-bar' }, [refControl(p), el('span', { 'class': 'grow' }),
        btn('删除', function () { editing = null; S().pins.splice(S().pins.indexOf(p), 1); buildPane(); sync(); }, 'small ghost'),
        btn('好', close, 'small primary')])]);
  }
  function bindPin(node, p) {   // 点一下改字，拖动换位置
    node.addEventListener('click', function (e) { e.stopPropagation(); });
    node.addEventListener('pointerdown', function (e) {
      if (tab !== 'pins' || mode !== 'photo' || busy) return;
      e.preventDefault();
      var rect = $('stage').getBoundingClientRect(), sx = e.clientX, sy = e.clientY, moved = false;
      function at(ev) { return [Math.max(0, Math.min(1, (ev.clientX - rect.left) / rect.width)), Math.max(0, Math.min(1, (ev.clientY - rect.top) / rect.height))]; }
      function move(ev) {
        if (Math.abs(ev.clientX - sx) + Math.abs(ev.clientY - sy) > 4) moved = true;
        if (moved) { var q = at(ev); node.style.left = q[0] * 100 + '%'; node.style.top = q[1] * 100 + '%'; }
      }
      function up(ev) {
        window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', up);
        // 等这次点击事件走完再换成输入框，否则点击会落到画面上把输入框关掉
        if (!moved) { setTimeout(function () { editing = editing === p.id ? null : p.id; drawPins(); }, 0); return; }
        var q = at(ev);
        setBusy(true, '看看挪到了哪里…');
        api('pick', { state: history[shown].state, x: q[0], y: q[1] }).then(function (r) {
          if (r.hit) { p.on = ownerOf(r.thing, r.part); p.world = carry(r.point, p.on, history[shown].state._stage.things, true); }
          buildPane(); sync();
        }).catch(fail).then(function () { setBusy(false); });
      }
      window.addEventListener('pointermove', move); window.addEventListener('pointerup', up);
    });
  }
  function nextPinId() { return S().pins.reduce(function (m, p) { return Math.max(m, p.id); }, 0) + 1; }
  function placePin(x, y) {
    var text = armed || '';
    setBusy(true, '看看点到了哪里…');
    api('pick', { state: history[shown].state, x: x, y: y }).then(function (r) {
      if (!r.hit) { $('hud').textContent = '这里是背景，没有可以放东西的地方。请点在台面或物体上。'; return; }
      var id = nextPinId();
      var on = ownerOf(r.thing, r.part);
      S().pins.push({ id: id, text: text, world: carry(r.point, on, history[shown].state._stage.things, true), on: on });
      armed = null;
      editing = text ? null : id;      // 没带现成说法：输入框直接出现在标记点旁边
      buildPane(); sync();
    }).catch(fail).then(function () { setBusy(false); });
  }
  function thingLabel(id) { var t = sceneThing(id) || (panel.things || []).filter(function (x) { return x.id === id; })[0]; return t ? t.label : id; }

  // ================= 白模：只管“在哪”，不管好不好看 =================
  var box = (function () {
    var T = window.THREE, ready = false, failed = null;
    var renderer, world, camera, groups = {}, drops = {}, lightGroup, ring, raf = null;
    function need() { if (!raf) raf = requestAnimationFrame(function () { raf = null; draw(); }); }
    function decode(b64, Type) {
      var bin = atob(b64), bytes = new Uint8Array(bin.length);
      for (var i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      return new Type(bytes.buffer);
    }
    function reset() {   // 换场景时丢掉上一个场景的白模
      if (ready) { world = null; groups = {}; drops = {}; lightGroup = null; ring = null; ready = false; }
      var layer = $('gizmo'); layer.innerHTML = ''; layer._key = null;
    }
    function init() {
      if (ready || failed || !scene) return;
      if (!T) { failed = '这份页面里没有带三维库，白模用不了'; return; }
      try {
        T.Object3D.DefaultUp.set(0, 0, 1);            // 和 Blender 一样 Z 朝上，坐标不用换算
        if (!renderer) {
          renderer = new T.WebGLRenderer({ canvas: $('gl'), antialias: true });
          renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
          renderer.outputEncoding = T.sRGBEncoding;
          if (window.ResizeObserver) new ResizeObserver(resize).observe($('stage'));
          bindPointer();
        }
      } catch (e) { failed = '浏览器没能打开三维画布：' + e.message; return; }
      world = new T.Scene();
      world.background = new T.Color(0x1c1d20);
      world.add(new T.HemisphereLight(0xffffff, 0x3a3a40, 0.95));
      var sun = new T.DirectionalLight(0xffffff, 0.55); sun.position.set(-1, -1.5, 2.5); world.add(sun);
      var ground = new T.Mesh(new T.PlaneGeometry(6, 6), new T.MeshStandardMaterial({ color: 0x33353a, roughness: 1 }));
      ground.position.z = scene.ground.z - 0.0005; world.add(ground);
      var grid = new T.GridHelper(2, 40, 0x5a5d66, 0x44464d); grid.rotation.x = Math.PI / 2; grid.position.z = scene.ground.z; world.add(grid);
      scene.meshes.forEach(function (m) {
        var geo = new T.BufferGeometry();
        geo.setAttribute('position', new T.BufferAttribute(decode(m.v, Float32Array), 3));
        geo.setIndex(new T.BufferAttribute(decode(m.i, Uint32Array), 1));
        geo.computeVertexNormals();
        var c = new T.Color(m.colour[0], m.colour[1], m.colour[2]).lerp(new T.Color(0.62, 0.62, 0.62), 0.55);
        var mesh = new T.Mesh(geo, new T.MeshStandardMaterial({ color: c, roughness: 0.85, side: T.DoubleSide }));
        var key = m.part || m.thing;
        if (key && !groups[key]) { var g = new T.Group(); g.matrixAutoUpdate = false; g.userData = { thing: m.thing, part: m.part || null }; groups[key] = g; world.add(g); }
        (groups[key] || world).add(mesh);
      });
      lightGroup = new T.Group(); lightGroup.matrixAutoUpdate = false; world.add(lightGroup);
      var aim = scene.camera.target;
      scene.lights.forEach(function (l) {
        var geo = new T.BufferGeometry();
        geo.setAttribute('position', new T.BufferAttribute(new Float32Array([].concat.apply([], l.corners)), 3));
        geo.setIndex([0, 1, 2, 0, 2, 3]);
        lightGroup.add(new T.Mesh(geo, new T.MeshBasicMaterial({ color: 0xffd27a, side: T.DoubleSide, transparent: true, opacity: 0.85 })));
        var line = new T.BufferGeometry().setFromPoints([new T.Vector3(l.pos[0], l.pos[1], l.pos[2]), new T.Vector3(aim[0], aim[1], aim[2])]);
        lightGroup.add(new T.Line(line, new T.LineBasicMaterial({ color: 0xffd27a, transparent: true, opacity: 0.35 })));
      });
      var loop = [];
      for (var q = 0; q < 72; q++) loop.push(new T.Vector3(Math.cos(q / 72 * 6.2832), Math.sin(q / 72 * 6.2832), 0));
      ring = new T.LineLoop(new T.BufferGeometry().setFromPoints(loop), new T.LineBasicMaterial({ color: 0xf1b55f, transparent: true, opacity: 0.9, depthTest: false }));
      ring.renderOrder = 5; ring.visible = false; world.add(ring);
      // 白模里没有影子，抬高的东西看不出悬空：给每样东西备一条落到台面的竖线和一块地面投影，抬高了才显示
      scene.things.forEach(function (t) {
        var line = new T.Line(new T.BufferGeometry().setFromPoints([new T.Vector3(0, 0, 0), new T.Vector3(0, 0, 1)]),
          new T.LineBasicMaterial({ color: 0xf1b55f, transparent: true, opacity: 0.75 }));
        var shade = new T.Mesh(new T.CircleGeometry(1, 40), new T.MeshBasicMaterial({ color: 0x000000, transparent: true, opacity: 0.28, depthWrite: false }));
        line.visible = shade.visible = false;
        world.add(line); world.add(shade);
        drops[t.id] = { line: line, shade: shade };
      });
      camera = new T.PerspectiveCamera(30, scene.aspect, 0.01, 80);
      ready = true;
      resize();
    }
    function resize() {
      if (!ready) return;
      var r = $('stage').getBoundingClientRect();
      if (r.width < 2) return;
      renderer.setSize(r.width, r.height, false);
      need();
    }
    function aboutPivot(pivot, turn, scale, dx, dy, dz) {
      var m = new T.Matrix4().makeTranslation(pivot[0] + dx, pivot[1] + dy, pivot[2] + (dz || 0));
      m.multiply(new T.Matrix4().makeRotationZ(turn * Math.PI / 180));
      m.multiply(new T.Matrix4().makeScale(scale, scale, scale));
      return m.multiply(new T.Matrix4().makeTranslation(-pivot[0], -pivot[1], -pivot[2]));
    }
    function useCam(c) {
      var hfov = 2 * Math.atan(scene.sensor / 2 / c.lens);
      camera.fov = 2 * Math.atan(Math.tan(hfov / 2) / scene.aspect) * 180 / Math.PI;
      camera.position.set(c.pos[0], c.pos[1], c.pos[2]);
      camera.up.set(0, 0, 1);
      camera.lookAt(c.target[0], c.target[1], c.target[2]);
      camera.updateProjectionMatrix();
    }
    function apply(camOverride) {
      if (!ready || mode !== 'box') return;
      Object.keys(groups).forEach(function (key) {
        var g = groups[key], owner = ownerOf(g.userData.thing, g.userData.part), t = sceneThing(owner), s = thing(owner);
        if (!t) return;
        g.matrix.copy(aboutPivot(t.pivot, s.turn, s.scale, s.dx, s.dy, s.dz));
        g.visible = !s.hidden;
        g.children.forEach(function (m) { m.material.emissive.setHex(selected === owner && tab === 'place' ? 0x6b4a10 : 0x000000); });
      });
      var live = activeThings();
      scene.things.forEach(function (t) {
        var s = thing(t.id), d = drops[t.id], up = live.indexOf(t) >= 0 && !s.hidden && Math.abs(s.dz) > 1e-4;
        var r = Math.sqrt(t.size[0] * t.size[0] + t.size[1] * t.size[1]) / 2 * s.scale * 0.8;
        d.line.visible = d.shade.visible = up;
        if (up) {
          d.line.position.set(t.pivot[0] + s.dx, t.pivot[1] + s.dy, t.pivot[2]); d.line.scale.set(1, 1, s.dz);
          d.shade.position.set(t.pivot[0] + s.dx, t.pivot[1] + s.dy, t.pivot[2] + 0.0006); d.shade.scale.set(r, r, 1);
        }
      });
      var c = scene.camera.target;
      lightGroup.matrix.copy(aboutPivot([c[0], c[1], 0], S().light_turn || 0, 1, 0, 0));
      lightGroup.visible = tab === 'light';
      useCam(camOverride || viewCam());
      gizmo();
      need();
    }
    function draw() { if (ready && mode === 'box') renderer.render(world, camera); }

    // ---------- 手柄：选中的东西脚下一个圆环，环上拖转向和大小，头顶拖高度；灯位里环上拖的是整组灯 ----------
    function spec() {
      if (playing) return null;
      if (tab === 'place' && selected) {
        var t = scene.things.filter(function (x) { return x.id === selected; })[0], s = thing(selected);
        if (!t || s.hidden) return null;
        var r0 = Math.max(0.012, Math.sqrt(t.size[0] * t.size[0] + t.size[1] * t.size[1]) / 2 * 1.1);
        return { kind: 'thing', id: selected, label: thingLabel(selected), c: [t.pivot[0] + s.dx, t.pivot[1] + s.dy, t.pivot[2] + s.dz], ground: t.pivot[2],
          r0: r0, r: r0 * s.scale, a: (s.turn - 90) * Math.PI / 180, top: t.size[2] * s.scale,
          reach: Math.max(0.02, 1.5 * Math.max(t.size[0], t.size[1], t.size[2])), state: s };
      }
      if (tab === 'light' && scene.lights.length) {
        var tg = scene.camera.target, cam = viewCam();
        var key = scene.lights.filter(function (l) { return /key/i.test(l.name); })[0] || scene.lights[0];
        var a0 = Math.atan2(key.pos[1] - tg[1], key.pos[0] - tg[0]);
        return { kind: 'light', id: '', c: [tg[0], tg[1], scene.ground.z], ground: scene.ground.z, r: 0.2 * len(sub(cam.pos, cam.target)),
          a0: a0, a: a0 + (S().light_turn || 0) * Math.PI / 180 };
      }
      return null;
    }
    function onScreen(p) {
      camera.updateMatrixWorld();
      var v = new T.Vector3(p[0], p[1], p[2]).project(camera);
      return v.z > 1 ? null : [(v.x + 1) / 2, (1 - v.y) / 2];
    }
    function hitPlane(e, z) {
      var r = $('gl').getBoundingClientRect(), ray = new T.Raycaster(), hit = new T.Vector3();
      ray.setFromCamera(new T.Vector2((e.clientX - r.left) / r.width * 2 - 1, -((e.clientY - r.top) / r.height * 2 - 1)), camera);
      return ray.ray.intersectPlane(new T.Plane(new T.Vector3(0, 0, 1), -z), hit) ? hit : null;
    }
    function wrap(deg) { return ((deg + 180) % 360 + 360) % 360 - 180; }
    function handle(cls, text, tip, onMove) {
      var node = el('div', { 'class': 'h ' + cls, title: tip, role: 'button', 'aria-label': tip }, [text]);
      node.addEventListener('pointerdown', function (e) {
        if (playing || busy) return;
        e.preventDefault(); e.stopPropagation();
        var from = spec();
        if (!from) return;
        from.x = e.clientX; from.y = e.clientY;
        function move(ev) { onMove(ev, from); }
        function up() { window.removeEventListener('pointermove', move); window.removeEventListener('pointerup', up); }
        window.addEventListener('pointermove', move); window.addEventListener('pointerup', up);
      });
      return node;
    }
    function build(g) {
      var layer = $('gizmo');
      layer.innerHTML = '';
      layer._h = {};
      if (g.kind === 'thing') {
        layer._h.turn = handle('turn', '↻', '拖着它绕圈：改转向', function (ev, f) {
          var hit = hitPlane(ev, f.c[2]);
          if (hit) setThing(f.id, { turn: wrap(Math.round(Math.atan2(hit.y - f.c[1], hit.x - f.c[0]) * 180 / Math.PI + 90)) });
        });
        layer._h.size = handle('size', '⤢', '往外拖放大，往里拖缩小', function (ev, f) {
          var hit = hitPlane(ev, f.c[2]);
          if (hit) setThing(f.id, { scale: Math.max(0.3, Math.min(2.5, Math.sqrt(Math.pow(hit.x - f.c[0], 2) + Math.pow(hit.y - f.c[1], 2)) / f.r0)) });
        });
        layer._h.lift = handle('lift', '↕', '往上拖抬高，往下拖放低', function (ev, f) {
          var a = onScreen(f.c), b = onScreen([f.c[0], f.c[1], f.c[2] + 0.1]), h = $('gl').getBoundingClientRect().height;
          var perMetre = a && b ? Math.abs(a[1] - b[1]) * h / 0.1 : 0;       // 这样东西所在的位置，画面上一米有多少像素
          if (perMetre > 1) setThing(f.id, { dz: Math.max(-0.5 * f.reach, Math.min(f.reach, f.state.dz + (f.y - ev.clientY) / perMetre)) });
        });
        layer._acts = el('div', { 'class': 'acts' }, [
          el('button', { type: 'button', 'class': 'small', onclick: function () { setThing(selected, { hidden: true }); buildPane(); } }, ['拿掉它']),
          el('button', { type: 'button', 'class': 'small', onclick: function () { delete S().things[selected]; sync(); } }, ['复位'])]);
      } else {
        layer._h.lamp = handle('lamp', '灯', '拖着它绕圈：整组灯跟着转', function (ev, f) {
          var hit = hitPlane(ev, f.c[2]);
          if (!hit) return;
          S().light_turn = wrap(Math.round((Math.atan2(hit.y - f.c[1], hit.x - f.c[0]) - f.a0) * 180 / Math.PI / 5) * 5);
          sync();
        });
        layer._acts = el('div', { 'class': 'acts' }, [
          el('button', { type: 'button', 'class': 'small', onclick: function () { S().light_turn = 0; sync(); } }, ['回到成品的打法'])]);
      }
      Object.keys(layer._h).forEach(function (k) { layer.appendChild(layer._h[k]); });
      layer.appendChild(layer._acts);
    }
    function put(node, p) {
      var xy = onScreen(p);
      node.hidden = !xy || xy[0] < -0.05 || xy[0] > 1.05 || xy[1] < -0.05 || xy[1] > 1.05;
      if (!node.hidden) { node.style.left = xy[0] * 100 + '%'; node.style.top = xy[1] * 100 + '%'; }
    }
    function gizmo() {
      var g = spec(), layer = $('gizmo'), key = g ? g.kind + ':' + g.id : null;
      ring.visible = !!g;
      if (layer._key !== key) { layer._key = key; if (g) build(g); else layer.innerHTML = ''; }
      if (!g) return;
      ring.position.set(g.c[0], g.c[1], g.c[2] + 0.0008); ring.scale.set(g.r, g.r, 1);
      function on(a) { return [g.c[0] + g.r * Math.cos(a), g.c[1] + g.r * Math.sin(a), g.c[2]]; }
      if (g.kind === 'thing') {
        put(layer._h.turn, on(g.a));
        put(layer._h.size, on(g.a + Math.PI / 2));
        put(layer._h.lift, [g.c[0], g.c[1], g.c[2] + g.top + g.r * 0.35]);
        var cm = g.state.dz * 100;
        $('hud').textContent = g.label + ' · 大小 ' + Math.round(g.state.scale * 100) + '% · 转向 ' + g.state.turn + '° · 高度 ' + (cm > 0 ? '+' : '') + cm.toFixed(1) + ' cm';
      } else {
        put(layer._h.lamp, on(g.a));
        $('hud').textContent = '灯光方向 ' + (S().light_turn || 0) + '° · 拖圆环上的“灯”，整组灯跟着转';
      }
    }

    // 拖动：在“摆放”里拖到东西就是挪它，否则都是转镜头
    function bindPointer() {
      var cv = $('gl'), drag = null, ray = new T.Raycaster();
      function ndc(e) { var r = cv.getBoundingClientRect(); return new T.Vector2((e.clientX - r.left) / r.width * 2 - 1, -((e.clientY - r.top) / r.height * 2 - 1)); }
      function onPlane(e, z) {
        ray.setFromCamera(ndc(e), camera);
        var hit = new T.Vector3();
        return ray.ray.intersectPlane(new T.Plane(new T.Vector3(0, 0, 1), -z), hit) ? hit : null;
      }
      cv.addEventListener('pointerdown', function (e) {
        if (playing || !ready) return;
        if (shotLocked()) return;
        try { cv.setPointerCapture(e.pointerId); } catch (err) { /* 合成事件没有可捕获的指针 */ }
        drag = { x: e.clientX, y: e.clientY, kind: (e.shiftKey || e.button !== 0) ? 'pan' : 'orbit', cam: clone(curCam()) };
        if (tab === 'place' && e.button === 0 && !e.shiftKey) {
          ray.setFromCamera(ndc(e), camera);
          var meshes = [];
          Object.keys(groups).forEach(function (id) { if (groups[id].visible) meshes = meshes.concat(groups[id].children); });
          var hit = ray.intersectObjects(meshes, false)[0];
          if (hit) {
            selected = ownerOf(hit.object.parent.userData.thing, hit.object.parent.userData.part);
            if (!selected) return;
            drag = { kind: 'move', id: selected, z: hit.point.z, start: onPlane(e, hit.point.z), from: clone(thing(selected)) };
            buildPane(); sync();
          }
        }
        e.preventDefault();
      });
      cv.addEventListener('pointermove', function (e) {
        if (!drag) return;
        if (drag.kind === 'move') {
          var now = onPlane(e, drag.z);
          if (now && drag.start) setThing(drag.id, { dx: drag.from.dx + now.x - drag.start.x, dy: drag.from.dy + now.y - drag.start.y });
          return;
        }
        var dx = e.clientX - drag.x, dy = e.clientY - drag.y, c = drag.cam, p = polar(c);
        if (drag.kind === 'orbit') {
          p.az -= dx * 0.006;
          p.el = Math.max(0.02, Math.min(1.5, p.el + dy * 0.006));
          setCam(fromPolar(c.target, p, c.lens));
        } else {
          var ax = camAxes(c), k = p.dist * 0.0016;
          var shift = add(mul(ax.r, -dx * k), mul(ax.u, dy * k));
          setCam({ pos: add(c.pos, shift), target: add(c.target, shift), lens: c.lens });
        }
      });
      ['pointerup', 'pointercancel'].forEach(function (n) { cv.addEventListener(n, function () { drag = null; }); });
      cv.addEventListener('contextmenu', function (e) { e.preventDefault(); });
      cv.addEventListener('wheel', function (e) {
        if (playing) return;
        e.preventDefault();
        if (shotLocked()) return;
        dolly(Math.exp(e.deltaY * 0.0012));
      }, { passive: false });
    }
    return { init: init, apply: apply, resize: resize, reset: reset, why: function () { return failed; },
      peek: function (id) {   // 给自测用：这样东西在白模里实际被画在哪
        var g = groups[id];
        if (!g) return null;
        world.updateMatrixWorld(true);
        var box3 = new T.Box3().setFromObject(g), all = 0;
        world.traverse(function (o) { if (o.isMesh) all++; });
        return { lo: box3.min.toArray().map(r4), hi: box3.max.toArray().map(r4), kids: g.children.length, inWorld: g.parent === world, visible: g.visible, meshes: all };
      },
      // 给自测用：白模镜头把一个世界坐标投到画面上的位置，用来核对和 Blender 的镜头是否一致
      project: function (p) { if (!ready) return null; useCam(curCam()); camera.updateMatrixWorld(); var v = new T.Vector3(p[0], p[1], p[2]).project(camera); return [(v.x + 1) / 2, (1 - v.y) / 2]; } };
  })();
  function shotLocked() {
    if (tab !== 'shots' || !S().shots || shotSel() != null) return false;
    $('hud').textContent = '先点一个机位（时间线上的圆点，或下面的“起点”“落点”），再拖动画面来摆它。';
    return true;
  }
  function dolly(k) {
    var c = curCam(), p = polar(c);
    p.dist = Math.max(0.08, Math.min(8, p.dist * k));
    setCam(fromPolar(c.target, p, c.lens));
  }

  function tabInfo(id) { return tabs.filter(function (t) { return t.id === id; })[0] || {}; }
  var proxyKey = null;       // 白模是按哪一组参数取的
  function setMode(m, quiet) {
    var was = mode;
    if (m === 'box' && scene && controlsKey(state) !== proxyKey) {
      // 颜色、文字、道具显隐这些变了：白模重新向 Blender 要一份，形状和成品保持一致
      proxyKey = controlsKey(state);
      setBusy(true, '更新白模…');
      api('scene', { state: clone(state) }).then(function (sc) { scene = sc; box.reset(); }).catch(fail)
        .then(function () { setBusy(false); setMode('box'); });
      return;
    }
    mode = m;
    if (m === 'box') {
      stopFlip();
      editing = null;
      box.init();
      if (box.why()) { mode = 'photo'; fail(box.why()); }
    }
    $('stage').classList.toggle('box', mode === 'box');
    $('stage').classList.toggle('pinning', mode === 'photo' && tab === 'pins');
    $('mode-photo').classList.toggle('on', mode === 'photo');
    $('mode-box').classList.toggle('on', mode === 'box');
    $('hud').textContent = mode === 'box'
      ? (tab === 'place' ? '点一样东西选中它：拖它挪位置，拖圆环上的手柄改转向和大小，拖头顶的箭头调高度。拖空白处转镜头。'
        : tab === 'light' ? '拖圆环上的“灯”，整组灯跟着转。拖别处是转镜头。'
        : '拖动转镜头，滚轮推拉，按住 Shift 拖动平移。画面边框就是成片的取景。摆好点“渲染”看真图。')
      : (tabInfo(tab).box ? '点画面回到白模接着摆' : '');   // 打标记时不在画面上放提示，免得挡住标记
    if (mode === 'box') { box.resize(); box.apply(); $('badge').textContent = '白模'; }
    else if (shown >= 0 && !flip) $('badge').textContent = shown === 0 ? '成品' : '预览 ' + shown;
    if (shown >= 0) $('stage').classList.toggle('dirty', mode === 'photo' && stale());
    drawPins();
    drawMap();
    // 从白模切回来，或者要在画面上打标记：画面必须是当前这组参数的，过期了就先重出一张
    if (!quiet && mode === 'photo' && (was === 'box' || tab === 'pins' || tab === 'tell' || tab === 'out') && stale() && !busy) render();
  }
  $('mode-photo').addEventListener('click', function () { if (state) setMode('photo'); });
  $('mode-box').addEventListener('click', function () { if (state) setMode('box'); });

  // ================= 参数区：先选大类，再选里面的一组，只显示这一组 =================
  function slider(opts) {   // opts: label, left, right, min, max, step, get, set, fmt, changed, reset, tip
    var input = el('input', { type: 'range', min: opts.min, max: opts.max, step: opts.step || 1, 'aria-label': opts.label,
      oninput: function () { opts.set(Number(input.value)); } });
    var val = el('span', { 'class': 'val' });
    var undo = opts.reset ? el('button', { type: 'button', 'class': 'undo', title: '恢复这一项', 'aria-label': '恢复' + opts.label, onclick: opts.reset }, ['↺']) : null;
    var node = el('div', { 'class': 'ctl', title: opts.tip || null }, [
      el('div', { 'class': 'ctl-head' }, [el('span', { 'class': 'name', text: opts.label }), undo, val]), input,
      el('div', { 'class': 'ends' }, [el('span', { text: opts.left || '' }), el('span', { text: opts.right || '' })])]);
    updaters.push(function () {
      var v = opts.get();
      if (Number(input.value) !== v) input.value = v;
      input.style.setProperty('--p', Math.max(0, Math.min(100, (v - opts.min) / (opts.max - opts.min) * 100)) + '%');
      val.textContent = opts.fmt ? opts.fmt(v) : String(v);
      node.classList.toggle('changed', !!(opts.changed && opts.changed()));
    });
    return node;
  }
  function isHex(v) { return typeof v === 'string' && /^#[0-9a-f]{6}$/i.test(v); }
  function rgbHex(rgb) { return '#' + rgb.map(function (v) { var n = Math.round(Math.max(0, Math.min(1, v)) * 255); return (n < 16 ? '0' : '') + n.toString(16); }).join(''); }
  function linearHex(v) {   // 渲染器里的线性颜色 -> 屏幕上的颜色。从现成的色块进取色器时用，保证起点和现在渲出来的一模一样
    return rgbHex(v.slice(0, 3).map(function (c) { return c <= 0.0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - 0.055; }));
  }
  function hexHsv(hex) {
    var r = parseInt(hex.slice(1, 3), 16) / 255, g = parseInt(hex.slice(3, 5), 16) / 255, b = parseInt(hex.slice(5, 7), 16) / 255;
    var hi = Math.max(r, g, b), lo = Math.min(r, g, b), d = hi - lo, h = 0;
    if (d) h = hi === r ? ((g - b) / d + 6) % 6 : (hi === g ? (b - r) / d + 2 : (r - g) / d + 4);
    return [h * 60, hi ? d / hi : 0, hi];
  }
  function hsvHex(h, s, v) {
    function f(n) { var k = (n + h / 60) % 6; return v - v * s * Math.max(0, Math.min(k, 4 - k, 1)); }
    return rgbHex([f(5), f(3), f(1)]);
  }
  function colourPath(c) {   // 这个色块控件能不能自己取色：每个选项都只改同一个颜色属性时才行（和服务端同一条规则）
    if (c.type !== 'swatches' || c.custom === false) return null;
    var key = null, ok = c.options.every(function (o) {
      var ks = Object.keys(o.set);
      if (ks.length !== 1 || !Array.isArray(o.set[ks[0]]) || (key && key !== ks[0])) return false;
      key = ks[0]; return true;
    });
    return ok ? key : null;
  }
  var pickerOpen = null;       // 哪个颜色控件的取色器开着
  function colourPicker(c, path) {
    var v0 = state[c.id], start = isHex(v0) ? v0 : linearHex(c.options.filter(function (o) { return o.id === v0; })[0].set[path]);
    var hsv = hexHsv(start), dot = el('i'), sq = el('div', { 'class': 'sv' }, [dot]);
    var hue = el('input', { type: 'range', min: 0, max: 360, step: 1, 'class': 'hue', 'aria-label': c.label + '的色相' });
    var code = el('input', { type: 'text', maxlength: 7, spellcheck: 'false', 'aria-label': c.label + '的颜色值' });
    function paint(hex) {
      sq.style.setProperty('--h', hsv[0]);
      dot.style.left = hsv[1] * 100 + '%'; dot.style.top = (1 - hsv[2]) * 100 + '%'; dot.style.background = hex;
      hue.value = Math.round(hsv[0]);
      if (document.activeElement !== code) code.value = hex.toUpperCase();
    }
    function commit() { var hex = hsvHex(hsv[0], hsv[1], hsv[2]); state[c.id] = hex; paint(hex); sync(); }
    function drag(e) {
      var r = sq.getBoundingClientRect();
      hsv[1] = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
      hsv[2] = Math.max(0, Math.min(1, 1 - (e.clientY - r.top) / r.height));
      commit();
    }
    sq.addEventListener('pointerdown', function (e) {
      e.preventDefault(); drag(e);
      function up() { window.removeEventListener('pointermove', drag); window.removeEventListener('pointerup', up); }
      window.addEventListener('pointermove', drag); window.addEventListener('pointerup', up);
    });
    hue.addEventListener('input', function () { hsv[0] = Number(hue.value); commit(); });
    code.addEventListener('input', function () {
      var t = code.value.trim(); if (t && t[0] !== '#') t = '#' + t;
      if (!isHex(t)) return;
      var keep = hsv[0]; hsv = hexHsv(t); if (!hsv[1]) hsv[0] = keep;      // 灰色没有色相，留着原来的，免得色相条乱跳
      state[c.id] = t.toLowerCase(); paint(t.toLowerCase()); sync();
    });
    paint(start);
    return el('div', { 'class': 'picker' }, [sq, hue, el('div', { 'class': 'foot' }, [code, el('span', { 'class': 'grow' }), btn('收起', function () { pickerOpen = null; buildPane(); }, 'small ghost')])]);
  }
  function controlNode(c) {
    function back() { state[c.id] = clone(base[c.id]); sync(); }
    if (c.type === 'slider') {
      return slider({ label: c.label, left: c.left, right: c.right, min: 0, max: 100, get: function () { return state[c.id]; },
        set: function (v) { state[c.id] = v; sync(); }, changed: function () { return ctlChanged(c); }, reset: back });
    }
    var val = el('span', { 'class': 'val' }), body;
    if (c.type === 'text') {
      body = el('input', { type: 'text', maxlength: c.max || 40, 'aria-label': c.label, oninput: function () { state[c.id] = body.value; sync(); } });
      updaters.push(function () { if (document.activeElement !== body) body.value = state[c.id]; });
    } else {
      body = el('div', { 'class': c.type === 'swatches' ? 'swatches' : 'chips' });
      c.options.forEach(function (o) {
        var b = el('button', { type: 'button', title: o.label, 'aria-label': o.label, onclick: function () { state[c.id] = o.id; sync(); } },
          c.type === 'swatches' ? [] : [o.label]);
        if (c.type === 'swatches') b.style.background = o.swatch;
        body.appendChild(b);
        updaters.push(function () { b.classList.toggle('on', state[c.id] === o.id); });
      });
      var path = colourPath(c);
      if (path) {
        var mine = el('button', { type: 'button', 'class': 'custom', title: '自己取一个颜色', 'aria-label': '自己取一个颜色', onclick: function () {
          pickerOpen = pickerOpen === c.id ? null : c.id; buildPane();
        } });
        body.appendChild(mine);
        updaters.push(function () { var on = isHex(state[c.id]); mine.classList.toggle('on', on); mine.style.background = on ? state[c.id] : ''; });
        if (pickerOpen === c.id) body = el('div', {}, [body, colourPicker(c, path)]);
      }
      updaters.push(function () {
        var v = state[c.id], o = c.options.filter(function (x) { return x.id === v; })[0];
        val.textContent = c.type !== 'swatches' ? '' : (isHex(v) ? '自定义 ' + v.toUpperCase() : (o ? o.label : ''));
      });
    }
    var undo = el('button', { type: 'button', 'class': 'undo', title: '恢复这一项', 'aria-label': '恢复' + c.label, onclick: back }, ['↺']);
    var node = el('div', { 'class': 'ctl' }, [el('div', { 'class': 'ctl-head' }, [el('span', { 'class': 'name', text: c.label }), undo, val]), body]);
    updaters.push(function () { node.classList.toggle('changed', ctlChanged(c)); });
    return node;
  }
  function hint(text) { return el('p', { 'class': 'hint', text: text }); }
  function chipRow(items) { return el('div', { 'class': 'chips' }, items); }
  function row(items) { return el('div', { 'class': 'rowline' }, items); }
  function btn(label, fn, cls) { return el('button', { type: 'button', 'class': cls || '', onclick: fn }, [label]); }
  function cell(label, body) { return el('div', { 'class': 'ctl' }, [el('div', { 'class': 'ctl-head' }, [el('span', { 'class': 'name', text: label })]), body]); }
  function grid(items) { return el('div', { 'class': 'grid' }, items); }

  // 场景自己的控件归到哪一类。面板定义里可以用 tab 写明；没写就按组名猜，猜不到算“质感”
  var STD = ['质感', '光影', '镜头', '布置'];
  var GUESS = { '光影': '光影', '灯光': '光影', '镜头': '镜头', '场景': '布置', '环境': '布置' };
  function catOf(c) { return c.tab || GUESS[c.group] || '质感'; }
  function controlsIn(cat) { return panel.controls.filter(function (c) { return c.type !== 'request' && catOf(c) === cat; }); }

  var PANES = {
    cam: function (pane) {
      function view(az, elev) {
        return function () {
          var c = curCam(), p = polar(c), b = polar(baseCam());
          setCam(fromPolar(c.target, { dist: p.dist, az: b.az + az * Math.PI / 180, el: elev == null ? p.el : elev * Math.PI / 180 }, c.lens));
        };
      }
      var back = btn('回到成品机位', function () { S().camera = null; sync(); }, 'small ghost');
      updaters.push(function () { back.disabled = !S().camera; });
      pane.appendChild(chipRow([btn('正面', view(0)), btn('左前', view(-40)), btn('右前', view(40)), btn('俯视', view(0, 55)), btn('低机位', view(0, 4)),
        el('span', { 'class': 'grow' }), back]));
      // 远近 = 主体在画面里的大小；透视感 = 焦段。调透视感时镜头会自动前后挪，主体大小不变，变的只是近大远小的程度和背景虚化
      function ratio(c) { return polar(c).dist / c.lens; }
      var items = [
        slider({ label: '远近', left: '近，主体大', right: '远，主体小', min: 40, max: 250,
          get: function () { return Math.round(ratio(curCam()) / ratio(baseCam()) * 100); },
          set: function (v) { var c = curCam(), p = polar(c); p.dist = ratio(baseCam()) * v / 100 * c.lens; setCam(fromPolar(c.target, p, c.lens)); },
          fmt: function (v) { return v + '%'; }, changed: function () { return !!S().camera && Math.abs(ratio(S().camera) / ratio(baseCam()) - 1) > 0.02; } }),
        slider({ label: '透视感', left: '广角，近大远小', right: '长焦，规整', min: 18, max: 135,
          tip: '改的是焦段。镜头会自动前后挪，主体大小不变；变的是近大远小的程度，长焦时背景也更虚。',
          get: function () { return Math.round(curCam().lens); },
          set: function (v) { var c = curCam(), p = polar(c); p.dist = p.dist * v / c.lens; setCam(fromPolar(c.target, p, v)); },
          fmt: function (v) { return v + ' mm'; }, changed: function () { return !!S().camera && Math.abs(S().camera.lens - baseCam().lens) > 0.5; } })];
      controlsIn('镜头').forEach(function (c) { items.push(controlNode(c)); });   // 场景自己的镜头项（比如背景虚化）放在一起，要点“渲染”才看得到
      pane.appendChild(grid(items));
    },
    place: function (pane) {
      if (selected && activeThings().every(function (t) { return t.id !== selected; })) selected = null;
      pane.appendChild(chipRow(activeThings().map(function (t) {
        var b = btn(t.label, function () { selected = t.id; buildPane(); sync(); });
        updaters.push(function () { b.classList.toggle('on', selected === t.id); b.style.opacity = thing(t.id).hidden ? 0.5 : 1; });
        return b;
      })));
      if (!selected) { pane.appendChild(hint('在白模里点一样东西选中它，就能直接在画面上挪、转、缩放、抬高。下面的滑块用来精确微调。')); return; }
      var id = selected;
      var info = scene && scene.things.filter(function (t) { return t.id === id; })[0];
      var reach = Math.max(0.02, info ? 1.5 * Math.max(info.size[0], info.size[1], info.size[2]) : 0.2);   // 高度滑块的量程跟着这样东西的大小走
      if (thing(id).hidden) {   // 拿掉了的东西在画面上点不到，只能从这里放回来
        pane.appendChild(row([hint('“' + thingLabel(id) + '”已经拿掉了。'), btn('放回来', function () { setThing(id, { hidden: false }); buildPane(); }, 'small')]));
        return;
      }
      if (info && info.parent) {
        pane.appendChild(row([hint('“' + thingLabel(info.parent) + '”已经拆开，现在调的是其中的“' + thingLabel(id) + '”。'), el('span', { 'class': 'grow' }),
          btn('合并回“' + thingLabel(info.parent) + '”', function () { mergeThing(info.parent); }, 'small ghost')]));
      } else if (partsOf(id).length) {
        pane.appendChild(row([hint('“' + thingLabel(id) + '”现在是整体一起动。它由' + partsOf(id).map(function (p) { return '“' + p.label + '”'; }).join('、') + '组成，可以拆开分别摆。'),
          el('span', { 'class': 'grow' }), btn('拆开', function () { splitThing(id); }, 'small ghost')]));
      }
      pane.appendChild(grid([
        slider({ label: thingLabel(id) + ' · 大小', left: '小', right: '大', min: 30, max: 250, get: function () { return Math.round(thing(id).scale * 100); },
          set: function (v) { setThing(id, { scale: v / 100 }); }, fmt: function (v) { return v + '%'; }, changed: function () { return Math.abs(thing(id).scale - 1) > 0.005; } }),
        slider({ label: thingLabel(id) + ' · 转向', left: '向右转', right: '向左转', min: -180, max: 180, get: function () { return thing(id).turn; },
          set: function (v) { setThing(id, { turn: v }); }, fmt: function (v) { return v + '°'; }, changed: function () { return Math.abs(thing(id).turn) > 0.5; } }),
        slider({ label: thingLabel(id) + ' · 高度', left: '放低', right: '抬高', min: -50, max: 100, get: function () { return Math.round(thing(id).dz / reach * 100); },
          tip: '上下挪。往下会陷进台面里，一般只在悬空的东西上用。',
          set: function (v) { setThing(id, { dz: v / 100 * reach }); }, fmt: function () { var cm = thing(id).dz * 100; return (cm > 0 ? '+' : '') + cm.toFixed(1) + ' cm'; },
          changed: function () { return Math.abs(thing(id).dz) > 1e-4; }, reset: function () { setThing(id, { dz: 0 }); } })]));
    },
    light: function (pane) {
      function to(v) { return function () { S().light_turn = v; sync(); }; }
      pane.appendChild(grid([
        slider({ label: '灯光方向', left: '顺时针', right: '逆时针', min: -180, max: 180, step: 5, get: function () { return S().light_turn || 0; },
          tip: '整组灯绕着主体转。白模里黄色的方块是灯，光的效果要点“渲染”才看得到。',
          set: function (v) { S().light_turn = v; sync(); }, fmt: function (v) { return v + '°'; }, changed: function () { return Math.abs(S().light_turn) > 0.5; }, reset: to(0) }),
        cell('常用', chipRow([btn('成品的打法', to(0)), btn('转 45°', to(45)), btn('反转 45°', to(-45)), btn('逆光变顺光', to(180))]))]));
      pane.appendChild(hint('整组灯绕着主体转。白模里黄色的方块是灯，光的效果要点“渲染”才看得到。'));
    },
    shots: function (pane) {
      var sh = S().shots;
      function moveChips(cls) {
        return MOVES.map(function (m) {
          var b = btn(m.name, function () { applyMove(m); }, cls);
          b.title = m.tip;
          return b;
        });
      }
      if (!sh) {
        pane.appendChild(hint('运镜由一段一段组成。每一段是镜头从一个机位走到下一个机位，可以同时叠加几种运动（比如边右绕边推近）。先给第 1 段选一种运动，起点就是“取景”里定的画面。'));
        pane.appendChild(chipRow(moveChips('').concat([el('span', { 'class': 'grow' }), btn('自己摆起点和落点', function () {
          newShots(); buildPane(); sync();
        }, 'small ghost')])));
        return;
      }

      // 路线：起点 —第 1 段→ 机位 —第 2 段→ 落点。点机位是选中它（拖画面就是在摆它），同时选中的是“走到它的这一段”
      var n = sh.points.length, route = [];
      sh.points.forEach(function (p, i) {
        if (i) {
          var arrow = el('span', { 'class': 'arrow' });
          updaters.push(function () { arrow.textContent = '— ' + sh.segs[i - 1].seconds + ' 秒 →'; arrow.classList.toggle('on', segIndex() === i - 1); });
          route.push(arrow);
        }
        var b = btn(shotName(i, n), function () { stopPlay(); shotView = { i: i }; if (mode !== 'box') setMode('box'); refreshShot(); });
        updaters.push(function () { b.classList.toggle('on', shotSel() === i); });
        route.push(b);
      });
      var more = btn('＋ 接一段', function () {
        var last = sh.segs[sh.segs.length - 1];
        sh.points.push(clone(sh.points[n - 1]));                       // 新的一段先原地不动，接着给它叠加运动，或者拖画面摆它的落点
        sh.segs.push({ seconds: last.seconds, ease: last.ease, moves: [] });
        shotView = { i: n }; buildPane(); sync();
      }, 'small ghost');
      more.title = '在最后再接一段运动';
      route.push(more, el('span', { 'class': 'grow' }), btn('▶ 播放全程', function () { play(); }, 'small'), btn('全程真图小样', draft, 'small primary'));
      pane.appendChild(el('div', { 'class': 'chips route' }, route));

      var tip = hint(''), wipe = btn('清掉这段的运动', function () {
        var k = segIndex();
        sh.points[k + 1] = clone(sh.points[k]); sh.segs[k].moves = []; delete sh.segs[k].daz; delete sh.segs[k].custom;
        if (sh.segs[k + 1]) delete sh.segs[k + 1].daz;
        shotView = { i: k + 1 }; sync();
      }, 'small ghost'), drop = btn('去掉这个机位', function () {
        var i = shotSel();
        if (i == null || sh.points.length <= 2) return;
        sh.points.splice(i, 1); sh.segs.splice(Math.max(0, i - 1), 1);
        if (i > 0 && i < sh.points.length) { var g = sh.segs[i - 1]; g.custom = true; g.moves = []; delete g.daz; }   // 去掉中间的机位：前后两段并成一段
        shotView = { i: Math.min(i, sh.points.length - 1) }; buildPane(); sync();
      }, 'small ghost');
      updaters.push(function () {
        var k = segIndex(), g = sh.segs[k], i = shotSel(), m = sh.points.length;
        var what = g.moves.length ? tally(g.moves) + (g.custom ? '（还手动调过机位）' : '') : (g.custom ? '手动摆的' : '还没有运动');
        tip.textContent = '第 ' + (k + 1) + ' 段（' + shotName(k, m) + ' → ' + shotName(k + 1, m) + '）：' + what + '。'
          + (i === 0 ? '现在选中的是起点，拖画面摆的是它。' : i != null ? '现在选中“' + shotName(i, m) + '”，拖画面摆的是它。' : '');
        drop.hidden = i == null || m <= 2;
      });
      pane.appendChild(row([tip, el('span', { 'class': 'grow' }), drop,
        btn('清空运镜', function () { stopPlay(); S().shots = null; shotView = null; buildPane(); sync(); }, 'small ghost')]));

      pane.appendChild(row([el('span', { 'class': 'dim', text: '叠加' })].concat(moveChips('small')).concat([el('span', { 'class': 'grow' }), wipe])));
      pane.appendChild(grid([
        slider({ label: '这一段的时长', left: '快', right: '慢', min: 0.5, max: 8, step: 0.5, get: function () { return sh.segs[segIndex()].seconds; },
          set: function (v) { sh.segs[segIndex()].seconds = v; sync(); }, fmt: function (v) { return v + ' 秒 · 全程 ' + totalTime(sh) + ' 秒'; } }),
        cell('这一段的节奏 · 想让两段之间不停顿，都选“匀速”', chipRow(Object.keys(EASE).map(function (k) {
          var b = btn(EASE[k].label, function () { sh.segs[segIndex()].ease = k; sync(); }, 'small');
          updaters.push(function () { b.classList.toggle('on', sh.segs[segIndex()].ease === k); });
          return b;
        })))]));
    },
    pins: function (pane) {
      var opts = [];
      panel.controls.forEach(function (c) { if (c.type === 'request') opts = opts.concat(c.options || []); });
      pane.appendChild(hint(armed ? '现在点画面上的位置，把“' + armed + '”放过去。按 Esc 取消。'
        : '点画面上想改的位置，在旁边写一句话；想照着某张图来，就附一张参考图（也可以直接粘贴）。'));
      if (opts.length) {
        pane.appendChild(chipRow(opts.map(function (o) {
          var b = btn(o, function () { armed = armed === o ? null : o; buildPane(); });
          if (armed === o) b.className = 'on';
          return b;
        }).concat([el('span', { 'class': 'grow' }), btn('＋ 不指定位置的一条', function () {
          var id = nextPinId();
          S().pins.push({ id: id, text: armed || '', world: null, on: null });
          armed = null; buildPane(); sync();
          var n = document.querySelector('[data-pin="' + id + '"]'); if (n) n.focus();
        }, 'small ghost')])));
      }
      if (!S().pins.length) return;
      var list = el('div', { 'class': 'pinlist' });
      S().pins.forEach(function (p, i) {
        var ta = el('textarea', { rows: 1, placeholder: '写一句话，例如：换成参考图里的材质', 'data-pin': p.id, maxlength: 200, 'aria-label': '标记 ' + (i + 1) + ' 的说明',
          onfocus: function () { if (editing) { editing = null; drawPins(); } },
          oninput: function () { p.text = ta.value; sync(); }, onpaste: pasteImage(p) });
        ta.value = p.text;
        var where = el('span', { 'class': 'where' });
        updaters.push(function () {
          if (document.activeElement !== ta && ta.value !== p.text) ta.value = p.text;
          grow(ta);
          where.textContent = p.kind === 'look' ? '材质参考 · ' + (p.on ? thingLabel(p.on) : '整个画面') : !p.world ? '位置不限' : (p.on ? (thingGone(p.on) ? thingLabel(p.on) + '现在被隐藏了' : '在' + thingLabel(p.on) + '上') : '在台面上');
        });
        list.appendChild(el('div', { 'class': 'pinrow' }, [el('span', { 'class': 'n', text: String(i + 1) }), el('div', { 'class': 'body' }, [ta, where]), refControl(p),
          el('button', { type: 'button', 'class': 'small ghost', 'aria-label': '删除标记 ' + (i + 1), onclick: function () { S().pins.splice(i, 1); editing = null; buildPane(); sync(); } }, ['✕'])]));
      });
      pane.appendChild(list);
    },
    out: function (pane) {
      var marks = S().pins.length;
      panel.controls.forEach(function (c) { if (c.type === 'request') marks += (state[c.id] || []).length; });
      pane.appendChild(hint('面板里看得到的改动（颜色、材质、光影、机位、摆放、运镜），可以不经过 AI，直接按成品规格出。画面上方的预览就是要出的样子。'));
      if (marks) pane.appendChild(hint('注意：有 ' + marks + ' 条标记或要添加的东西，这里出不了，它们不会出现在成品里。那些要点“调好了，按这个改”交给 AI。'));
      function choice(kind) {
        return chipRow(FINALS[kind].map(function (q, i) {
          var b = btn(q.label, function () { pickFinal[kind] = i; updaters.forEach(function (f) { f(); }); }, 'small');
          b.title = q.height + ' 高，' + q.samples + ' 采样';
          updaters.push(function () { b.classList.toggle('on', pickFinal[kind] === i); });
          return b;
        }));
      }
      function about(kind) { var g = finalGuess(kind); return g == null ? '' : ' · 约 ' + span(g); }
      var goImage = btn('', function () { startFinal('image'); }, 'primary'), goVideo = btn('', function () { startFinal('video'); }, 'primary');
      var cells = [cell('成品图（PNG）', el('div', { 'class': 'chips' }, [choice('image'), goImage]))];
      if (S().shots) cells.push(cell('运镜视频（MP4，每秒 ' + FPS + ' 帧）', el('div', { 'class': 'chips' }, [choice('video'), goVideo])));
      pane.appendChild(grid(cells));
      if (!S().shots) pane.appendChild(hint('想出视频，先在“镜头 → 运镜”里设一条运镜。'));
      var bar = el('div', { 'class': 'jobbar' }, [el('i')]), text = el('span'), cancel = btn('取消', function () {
        if (job) api('final_cancel', { job: job.id }).catch(function () {});
      }, 'small ghost'), line = el('div', { 'class': 'jobline', hidden: true }, [bar, text, cancel]);
      pane.appendChild(line);
      updaters.push(function () {
        var run = !!job && job.status === 'running';
        goImage.textContent = '出成品图' + about('image');
        goVideo.textContent = '出视频 · ' + finalFrames() + ' 帧' + about('video');
        goImage.disabled = goVideo.disabled = run;
        line.hidden = !job;
        if (!job) return;
        line.className = 'jobline' + (job.status === 'done' ? ' ok' : '');
        bar.hidden = !run; cancel.hidden = !run || job.kind !== 'video';
        bar.className = 'jobbar' + (job.kind === 'image' ? ' wait' : '');
        bar.firstChild.style.width = job.kind === 'video' ? (job.done / job.total * 100) + '%' : '';
        text.textContent = jobText();
      });
      pane.appendChild(row([el('span', { 'class': 'grow' }), btn('再调调', function () { selectTab(lastTab || tabs[0].id); }, 'small ghost')]));
    },
    tell: function (pane) {
      var n = cats.filter(function (c) { return catTouched(c.name); }).map(function (c) { return c.name; });
      pane.appendChild(hint(n.length ? '你调过：' + n.join('、') + '。下面是要告诉 AI 的内容，它会沿这个方向出一版新的成品和新的面板。'
        : '还没有调过任何东西。可以直接写一句话告诉 AI 想怎么改。'));
      var preview = el('pre', { 'class': 'out', text: '正在整理…' });
      pane.appendChild(preview);
      api('sync', { state: clone(state) }).then(function (r) { preview.textContent = r.context.split('\n').slice(1).join('\n'); }).catch(function () { preview.hidden = true; });
      var note = el('textarea', { 'class': 'note', placeholder: '还想补充的话，可以不写。例如：整体再干净一点', 'aria-label': '给 AI 的补充说明', oninput: function () { grow(note); } });
      var out = el('pre', { 'class': 'out', hidden: true }), chip = el('span', { 'class': 'chip-state', hidden: true });
      var go = btn('整理好，复制给 AI', function () {
        go.disabled = true;
        deliver(note.value).then(function (r) {
          function showText(msg) { preview.hidden = true; out.textContent = r.text; out.hidden = false; chip.textContent = msg; chip.hidden = false; }
          if (r.sent) { chip.textContent = SENT; chip.hidden = false; return; }
          if (navigator.clipboard && navigator.clipboard.writeText) {
            return navigator.clipboard.writeText(r.text).then(function () { showText('已复制，贴给 AI 即可。文件存在 ' + r.folder); },
              function () { showText('已整理好，请手动复制下面的文字。文件存在 ' + r.folder); });
          }
          showText('已整理好，请手动复制下面的文字。文件存在 ' + r.folder);
        }).catch(fail).then(function () { go.disabled = false; });
      }, 'primary');
      pane.appendChild(note);
      pane.appendChild(row([go, btn('再调调', function () { selectTab(lastTab || tabs[0].id); }, 'small ghost'), chip]));
      pane.appendChild(out);
    }
  };
  function buildPane() {
    if (!tab) return;
    var pane = $('pane');
    pane.innerHTML = '';
    updaters = [];
    if (tab.slice(0, 2) === 'c:') { pane.appendChild(grid(controlsIn(tab.slice(2)).map(controlNode))); if (tab === 'c:质感') lookRefs(pane); }
    else PANES[tab](pane);
    updaters.forEach(function (f) { f(); });
  }
  var cats = [], lastTab = null, lastIn = {};
  // 把调整交给 AI：服务端整理成一段话（顺带出一张当前参数的预览、另存一份工程），再请宿主放进对话。
  // 宿主怎么处理这条消息由它定：Claude 桌面端是放进输入框等用户按发送，面板没办法替用户发出去。
  var SENT = '已放进对话的输入框。想补充就直接接着写，按回车发送，AI 才会开始改。';
  function deliver(note) {
    var body = { state: clone(state), note: note || '', brief: embedded };   // 在对话里：约定已经写在工具说明里，这段话只说改了什么
    if (S().shots) body.poses = samplePoses(S().shots, Math.min(480, Math.round(totalTime(S().shots) * 24)));
    return api('handoff', body).then(function (r) {
      if (!embedded) return { sent: false, text: r.text, folder: r.folder };
      var block = { type: 'text', text: r.text };   // 内容块的形状各宿主不一致：先按列表发，宿主说参数不对再按单个发
      return rpc('ui/message', { role: 'user', content: [block] }).catch(function (err) {
        if (err.code !== -32602) throw err;
        return rpc('ui/message', { role: 'user', content: block });
      }).then(function () { return { sent: true, text: r.text, folder: r.folder }; },
        function () { return { sent: false, text: r.text, folder: r.folder }; });
    });
  }
  function notice(text, kind) {   // 按钮下面的一行结果提示
    var n = $('sent');
    n.hidden = !text; n.textContent = text || ''; n.className = 'sent' + (kind ? ' ' + kind : '');
  }
  // ================= 直接出成品：不经过 AI，按成品规格出图 / 出运镜视频。慢，所以在后台出，这里隔一秒问一次进度 =================
  var FINALS = { image: [{ label: '1080p', height: 1080, samples: 256 }, { label: '4K', height: 2160, samples: 256 }],
                 video: [{ label: '720p', height: 720, samples: 64 }, { label: '1080p', height: 1080, samples: 96 }] };
  var FPS = 24, pickFinal = { image: 0, video: 0 }, job = null, jobTimer = null;
  function span(t) { t = Math.max(1, Math.round(t)); return t < 90 ? t + ' 秒' : Math.floor(t / 60) + ' 分' + (t % 60 ? ' ' + (t % 60) + ' 秒' : '钟'); }
  function size(n) { return n > 1048576 ? (n / 1048576).toFixed(1) + ' MB' : Math.round(n / 1024) + ' KB'; }
  function finalFrames() { var sh = S().shots; return sh ? Math.max(2, Math.round(totalTime(sh) * FPS)) : 0; }
  function finalGuess(kind) {   // 大概要等多久：从最近一次预览的实测耗时，按像素和采样数推算
    var one = guess(FINALS[kind][pickFinal[kind]]);
    return one == null ? null : (kind === 'video' ? one * finalFrames() + 3 : one + 1);
  }
  function jobText() {
    if (!job) return '';
    var what = job.kind === 'video' ? '运镜视频' : '成品图';
    if (job.status === 'running') {
      return job.kind === 'video' ? '正在出' + what + '：第 ' + Math.min(job.done + 1, job.total) + ' / ' + job.total + ' 帧' + (job.left != null ? '，还要约 ' + span(job.left) : '')
        : '正在出' + what + '（' + job.label + '）…已经 ' + span(job.elapsed || 0);
    }
    if (job.status === 'done') {
      return what + '出好了，用时 ' + span(job.seconds) + '，' + size(job.bytes) + '。存在这台电脑：' + job.path
        + (job.kind === 'video' ? '（每一帧的图留在渲染机 ' + job.where + ' 的 ' + job.remote + '/frames）' : '');
    }
    if (job.status === 'cancelled') return '已取消，出了 ' + job.done + ' / ' + job.total + ' 帧，没有生成视频。';
    return '没出成：' + (job.error || '未知原因');
  }
  function showJob() {
    var run = !!job && job.status === 'running';
    $('out').textContent = !run ? '直接出成品' : (job.kind === 'video' ? '出视频 ' + job.done + '/' + job.total : '正在出图…');
    if (tab !== 'out') return;
    updaters.forEach(function (f) { f(); });
    if (!job || mode !== 'photo') return;
    if (run && !job.view) { $('badge').textContent = job.kind === 'video' ? '正在出运镜视频…' : '正在出成品图…'; return; }
    if (!job.view) return;
    if (!job.clip) $('img-main').src = job.view;       // 画面上跟着显示最新出好的那一张
    if (!flip) flip = { peek: true };
    $('pins').innerHTML = '';
    $('stage').classList.add('flip');
    $('badge').textContent = run ? (job.kind === 'video' ? '正在出运镜视频 · 第 ' + job.done + ' / ' + job.total + ' 帧' : '正在出成品图')
      : (job.status === 'done' ? (job.kind === 'video' ? '运镜视频' : '成品图') + ' · ' + job.label + ' · 点画面回到预览' : '点画面回到预览');
  }
  function startFinal(kind) {
    if ((job && job.status === 'running') || busy) return;
    var q = FINALS[kind][pickFinal[kind]], body = { state: clone(state), kind: kind, spec: { height: q.height, samples: q.samples, fps: FPS } };
    if (kind === 'video') body.poses = samplePoses(S().shots, finalFrames());
    stopPlay(); stopFlip();
    api('final_start', body).then(function (r) { r.label = q.label; job = r; showJob(); pollJob(); }).catch(fail);
  }
  function pollJob() {
    clearTimeout(jobTimer);
    jobTimer = setTimeout(function () {
      var cur = job;
      api('final_status', { job: cur.id, have: cur.view_no || 0 }).then(function (r) {
        if (job !== cur) return;
        r.label = cur.label; r.view = r.view || cur.view;
        job = r; showJob();
        if (r.status === 'running') return pollJob();
        if (r.status !== 'done') return;
        tellModelQuietly(r.context);
        if (r.kind !== 'video') return;
        api('final_file', { job: r.id }).then(function (f) {      // 视频拿过来在画面上播；太大或宿主不让播，就只告诉用户存在哪
          if (job !== r || !f.video) return;
          var clip = $('clip');
          clip.onerror = function () { clip.hidden = true; job.clip = false; };
          clip.src = f.video; job.clip = true;
          if (tab === 'out' && mode === 'photo') { clip.hidden = false; clip.play().catch(function () {}); }
        }).catch(function () {});
      }).catch(function (e) { if (job === cur) { job = Object.assign({}, cur, { status: 'error', error: e && e.message || String(e) }); showJob(); } });
    }, 1000);
  }
  $('out').addEventListener('click', function () { if (state && tab) selectTab(tab === 'out' ? (lastTab || tabs[0].id) : 'out'); });
  function catTouched(name) { return tabs.some(function (t) { return t.cat === name && touched(t.id); }); }
  function selectTab(id) {
    var info = tabInfo(id);
    if (id !== 'tell' && id !== 'out') { lastTab = id; lastIn[info.cat] = id; }
    if (tab === 'out' && id !== 'out' && flip && flip.peek) { show(shown); }   // 离开“直接出成品”：画面换回正在调的那张预览，后台接着出
    tab = id;
    shotView = (id === 'shots' && S().shots) ? { i: 0 } : null;      // 进运镜默认选中起点
    cats.forEach(function (c) { c.node.classList.toggle('on', c.name === info.cat); });
    // 第二层：这一类里有几组就列几组，只有一组时不显示
    var sub = $('subtabs'), list = tabs.filter(function (t) { return t.cat === info.cat; });
    sub.innerHTML = '';
    sub.hidden = list.length < 2;
    tabs.forEach(function (t) { t.node = null; });
    if (list.length >= 2) list.forEach(function (t) {
      t.node = el('button', { type: 'button', 'data-tab': t.id, 'class': t.id === id ? 'on' : '', onclick: function () { selectTab(t.id); } }, [t.label]);
      sub.appendChild(t.node);
    });
    $('done').classList.toggle('on', id === 'tell');
    $('out').classList.toggle('on', id === 'out');
    if (id !== 'pins') { armed = null; editing = null; }
    stopPlay();
    buildPane();
    setMode(info.box ? 'box' : 'photo');
    sync();
  }
  $('done').addEventListener('click', function () {
    if (!state || !tab) return;
    if (codex) {
      var body = { state: clone(state), note: codex.note() };
      if (S().shots) body.poses = samplePoses(S().shots, Math.min(480, Math.round(totalTime(S().shots) * 24)));
      stopPlay();
      codex.submit('handoff', body);
      return;
    }
    if (!embedded) { selectTab(tab === 'tell' ? (lastTab || tabs[0].id) : 'tell'); return; }   // 独立网页没有对话可发，走“整理好再复制”
    // 在对话里：点一下就交出去，不再多问一遍。宿主的输入框本身就是最后一道确认
    var done = $('done'), label = done.textContent;
    if (done.disabled) return;
    if (!cats.some(function (c) { return catTouched(c.name); })) { notice('还没有调过任何东西。想让 AI 改什么，直接在对话里说就行。', 'plain'); return; }
    stopPlay();
    done.disabled = true; done.textContent = '正在整理…';
    notice('');
    deliver('').then(function (r) {
      if (r.sent) { notice(SENT); return; }
      notice('');
      selectTab('tell');     // 宿主没有接受：退回到能手动复制的那一页
    }).catch(fail).then(function () { done.disabled = false; done.textContent = label; });
  });
  function buildTabs() {
    var list = [], custom = [];
    panel.controls.forEach(function (c) { if (c.type !== 'request' && STD.indexOf(catOf(c)) < 0 && custom.indexOf(catOf(c)) < 0) custom.push(catOf(c)); });
    custom.forEach(function (k) { list.push({ id: 'c:' + k, cat: k, label: k }); });          // 场景特有的大类（比如“文字”）排在最前
    if (controlsIn('质感').length) list.push({ id: 'c:质感', cat: '质感', label: '质感' });
    if (controlsIn('光影').length) list.push({ id: 'c:光影', cat: '光影', label: '整体' });
    list.push({ id: 'light', cat: '光影', label: '灯位', box: true });
    list.push({ id: 'cam', cat: '镜头', label: '取景', box: true });
    list.push({ id: 'shots', cat: '镜头', label: '运镜', box: true });
    if (controlsIn('布置').length) list.push({ id: 'c:布置', cat: '布置', label: '环境' });
    if ((panel.things || []).length) list.push({ id: 'place', cat: '布置', label: '摆放', box: true });
    list.push({ id: 'pins', cat: '标记', label: '标记' });
    tabs = list;
    cats = []; lastIn = {};
    var nav = $('tabs');
    nav.innerHTML = '';
    list.forEach(function (t) {
      if (cats.some(function (c) { return c.name === t.cat; })) return;
      var c = { name: t.cat };
      c.node = el('button', { type: 'button', 'data-cat': t.cat, onclick: function () {
        selectTab(lastIn[c.name] || tabs.filter(function (x) { return x.cat === c.name; })[0].id);
      } }, [t.cat]);
      cats.push(c);
      nav.appendChild(c.node);
    });
  }

  // ================= 运镜：镜头从起点走到落点。白模里实时看，真图出小样 =================
  function refreshShot() { updaters.forEach(function (f) { f(); }); box.apply(); drawMap(); drawPins(); }
  function shotTime() {   // 现在看的是整段运镜的哪一刻（0~1）。选中某个机位时，就是镜头走到它的那一刻
    var sh = S().shots;
    if (!shotOn()) return 0;
    return shotView.t != null ? shotView.t : pointTime(sh, shotView.i);
  }
  function pointTime(sh, i) {   // 镜头走到第 i 个机位是整段的哪一刻（0~1）
    var acc = 0;
    for (var k = 0; k < i && k < sh.segs.length; k++) acc += sh.segs[k].seconds;
    return acc / totalTime(sh);
  }
  function drawPlayer() {
    var sh = S().shots, on = mode === 'box' && tab === 'shots' && !!sh && sh.points.length >= 2;
    $('player').hidden = !on;
    $('stage').classList.toggle('has-player', on);
    if (!on) return;
    var n = sh.points.length, t = shotTime(), ticks = $('ticks'), key = sh.segs.map(function (g) { return g.seconds; }).join('/');
    if (ticks._key !== key) {
      ticks._key = key;
      ticks.innerHTML = '';
      sh.points.forEach(function (p, i) {
        var b = el('button', { type: 'button', title: '选中“' + shotName(i, n) + '”来调它', 'aria-label': shotName(i, n), style: 'left:' + pointTime(sh, i) * 100 + '%',
          onclick: function () { stopPlay(); shotView = { i: i }; refreshShot(); } }, [i === 0 ? '起' : (i === n - 1 ? '落' : String(i))]);
        ticks.appendChild(b);
      });
    }
    Array.prototype.forEach.call(ticks.children, function (b, i) { b.classList.toggle('on', shotSel() === i); });
    $('scrub').value = Math.round(t * 1000);
    $('scrub').style.setProperty('--p', t * 100 + '%');
    $('clock').textContent = (t * totalTime(sh)).toFixed(1) + ' / ' + totalTime(sh) + ' 秒';
    $('play').textContent = playing ? '❚❚' : '▶';
    $('play').title = playing ? '停下' : '把所有的段从头到尾连着播一遍';
  }
  $('play').addEventListener('click', function () { if (playing) { var t = shotTime(); stopPlay(); shotView = { t: t }; refreshShot(); } else play(); });
  $('scrub').addEventListener('input', function () { stopPlay(); shotView = { t: Number($('scrub').value) / 1000 }; refreshShot(); });
  ['click', 'pointerdown'].forEach(function (n) { $('player').addEventListener(n, function (e) { e.stopPropagation(); }); });
  function stopPlay() { if (playing) { cancelAnimationFrame(playing.raf); playing = null; refreshShot(); } }
  function play(from, to, seg) {   // 默认从头到尾连着播；给了起止（0~1）就只播那一截（seg：这一截是第几段）
    var sh = S().shots;
    if (!sh || sh.points.length < 2) return;
    stopPlay();
    if (mode !== 'box') setMode('box');
    var a = from == null ? 0 : from, b = to == null ? 1 : to, whole = from == null;
    var ms = Math.max(200, (b - a) * totalTime(sh) * 1000), t0 = performance.now();
    playing = { raf: 0, seg: seg };
    (function step(now) {
      if (!playing) return;
      var k = Math.max(0, Math.min(1, (now - t0) / ms));
      shotView = { t: a + (b - a) * k };
      refreshShot();
      if (k >= 1) {   // 播完停在最后那个机位上
        playing = null;
        shotView = { i: whole ? sh.points.length - 1 : (seg != null ? seg : segAt(sh, b).k) + 1 };
        refreshShot();
        return;
      }
      playing.raf = requestAnimationFrame(step);
    })(t0);
  }
  function draft() {
    var sh = S().shots;
    if (!sh || sh.points.length < 2 || busy) return;
    stopPlay();
    var fps = 8, count = Math.min(96, Math.max(8, Math.round(totalTime(sh) * fps)));
    setMode('photo', true);
    setBusy(true, '正在出 ' + count + ' 张小图，大约 ' + Math.round(count * 0.45) + ' 秒…');
    api('frames', { state: clone(state), poses: samplePoses(sh, count) }).then(function (r) {
      stopFlip();
      var i = 0;
      $('badge').textContent = '运镜小样 · 循环播放，点画面回到白模';
      $('timing').textContent = count + ' 张 · ' + r.total_seconds + ' 秒';
      flip = setInterval(function () { $('img-main').src = r.frames[i]; i = (i + 1) % r.frames.length; }, 1000 / fps);
      $('pins').innerHTML = '';
      $('stage').classList.add('flip');
    }).catch(fail).then(function () { setBusy(false); });
  }
  function peekShot() {   // 在运镜里点“渲染”：出的是正在看的这个机位（或这一刻）的真图，不算进“出过的图”
    var sh = S().shots, i = shotSel(), pose = viewCam();
    var label = i != null ? shotName(i, sh.points.length) : '进度 ' + Math.round(shotView.t * 100) + '%';
    var snap = clone(state);
    snap._stage.camera = clone(pose);
    stopPlay();
    setBusy(true);
    return api('render', { state: snap, peek: true, quality: clone(quality) }).then(function (r) {
      setMode('photo', true);
      $('img-main').src = r.image;
      $('badge').textContent = '“' + label + '”的真图 · 点画面回到白模';
      $('timing').textContent = '出图 ' + r.total_seconds.toFixed(2) + ' 秒';
      flip = { peek: true };
      $('pins').innerHTML = '';
      $('stage').classList.add('flip');
    }).catch(fail).then(function () { setBusy(false); });
  }
  var mapNodes = [];
  $('map').addEventListener('click', function (e) {   // 在俯视图上点一个机位，也是选中它
    var r = $('map').getBoundingClientRect(), x = e.clientX - r.left, y = e.clientY - r.top, best = -1, far = 16;
    mapNodes.forEach(function (c, i) { var d = Math.sqrt(Math.pow(c[0] - x, 2) + Math.pow(c[1] - y, 2)); if (d < far) { far = d; best = i; } });
    e.stopPropagation();
    if (best >= 0) { stopPlay(); shotView = { i: best }; refreshShot(); }
  });
  function drawMap() {   // 右上角的俯视小图：东西在哪、镜头从哪走到哪
    drawPlayer();
    var cv = $('map'), sh = S().shots;
    var on = mode === 'box' && tab === 'shots' && !!scene && !!sh && sh.points.length >= 2;
    cv.hidden = !on;
    if (!on) return;
    var size = cv.clientWidth || 140, dpr = Math.min(window.devicePixelRatio || 1, 2);
    var px = Math.round(size * dpr);
    if (cv.width !== px || cv.height !== px) { cv.width = px; cv.height = px; }   // 画布默认是 300×150，宽高都要对
    var g = cv.getContext('2d');
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
    g.clearRect(0, 0, size, size);
    var path = samplePoses(sh, 28), spots = [];
    activeThings().forEach(function (t) { var s = thing(t.id); if (!s.hidden) spots.push({ at: [t.pivot[0] + s.dx, t.pivot[1] + s.dy], r: Math.max(t.size[0], t.size[1]) * s.scale / 2 }); });
    var all = path.map(function (p) { return p.pos; }).concat(sh.points.map(function (p) { return p.target; })).concat(spots.map(function (s) { return s.at; }));
    var xs = all.map(function (v) { return v[0]; }), ys = all.map(function (v) { return v[1]; });
    var x0 = Math.min.apply(null, xs), x1 = Math.max.apply(null, xs), y0 = Math.min.apply(null, ys), y1 = Math.max.apply(null, ys);
    var pad = 22, k = (size - pad * 2) / Math.max(x1 - x0, y1 - y0, 0.05);
    var ox = (size - (x1 - x0) * k) / 2, oy = (size - (y1 - y0) * k) / 2;
    function P(v) { return [ox + (v[0] - x0) * k, size - oy - (v[1] - y0) * k]; }
    mapNodes = sh.points.map(function (p) { return P(p.pos); });
    function dot(c, r, fill) { g.beginPath(); g.arc(c[0], c[1], r, 0, 6.2832); g.fillStyle = fill; g.fill(); }
    spots.forEach(function (s) { dot(P(s.at), Math.max(3, s.r * k), 'rgba(255,255,255,.2)'); });
    // 路线上相邻两个小点隔的时间一样：点密的地方镜头走得慢，稀的地方走得快
    path.forEach(function (p) { dot(P(p.pos), 1.5, 'rgba(241,181,95,.95)'); });
    var now = viewCam(), c0 = P(now.pos), a = Math.atan2(-(now.target[1] - now.pos[1]), now.target[0] - now.pos[0]);
    g.beginPath(); g.moveTo(c0[0], c0[1]); g.arc(c0[0], c0[1], 30, a - 0.3, a + 0.3); g.closePath();
    g.fillStyle = 'rgba(255,255,255,.26)'; g.fill();          // 现在看的位置和朝向
    var n = sh.points.length, sel = shotSel();
    g.font = '600 10px -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif'; g.textAlign = 'center'; g.textBaseline = 'middle';
    sh.points.forEach(function (p, i) {
      var c = P(p.pos);
      dot(c, 8, sel === i ? '#ffffff' : '#f1b55f');
      g.fillStyle = '#1c1304';
      g.fillText(i === 0 ? '起' : (i === n - 1 ? '落' : String(i)), c[0], c[1] + 0.5);
    });
    if (shotSel() == null) dot(c0, 3, '#ffffff');
    g.textAlign = 'left'; g.fillStyle = 'rgba(255,255,255,.55)'; g.font = '10px -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif';
    g.fillText('从上往下看', 7, 10);
  }

  // ================= 启动 =================
  $('fullscreen').addEventListener('click', function () {
    var want = host.context.displayMode === 'fullscreen' ? 'inline' : 'fullscreen';
    rpc('ui/request-display-mode', { mode: want }).then(function (r) { host.context.displayMode = (r && r.mode) || want; syncDisplayMode(); }).catch(function () {});
  });
  $('scene-pick').addEventListener('change', function () { start({ scene: $('scene-pick').value }); });
  $('reload-scenes').addEventListener('click', function () {
    $('empty-status').textContent = '正在重新加载…';
    start();
  });

  function start(args) {
    stopPlay(); stopFlip();
    setBusy(true, '正在打开场景…');
    history = []; shown = -1; scene = null; selected = null; armed = null; editing = null; tab = null; lastTab = null; proxyKey = null; refCache = {};
    box.reset();
    $('stage').classList.remove('box');
    $('strip').innerHTML = ''; $('warn').hidden = true;
    return api('load', args || {}).then(function (r) {
      $('workspace').hidden = !r.empty;
      $('topbar').hidden = $('tuner').hidden = !!r.empty;
      if (r.empty) {
        $('scene-dir').textContent = 'scenes/<id>/';
        if ($('empty-status').textContent) $('empty-status').textContent = '尚未发现新场景';
        return;
      }
      panel = r.panel; base = r.base; state = clone(base); savedKey = JSON.stringify(r.state);
      $('title').textContent = panel.title;
      document.title = panel.title + ' · 调节面板';
      $('worker').textContent = 'Blender ' + r.worker.blender + ' 常驻在' + r.worker.where + ' · ' + (r.worker.render.gpu[0] || 'CPU');
      var pick = $('scene-pick');
      pick.hidden = (r.scenes || []).length < 2;
      pick.innerHTML = '';
      (r.scenes || []).forEach(function (s) { pick.appendChild(el('option', { value: s.id, selected: s.id === r.scene }, [s.title])); });
      if (r.problems.length) { $('warn').hidden = false; $('warn').textContent = '面板和工程对不上：' + r.problems.join('；'); }
      buildTabs();
      // 先出成品（面板默认值），用来做“按住看最初成品”的对照；白模的数据同时取
      presets = (r.presets || []).map(function (p) { return { label: p.label, height: p.height, samples: p.samples }; });
      var fast = { height: presets[0].height, samples: presets[0].samples };   // 打开时自动出的图用最快的一档，免得上次选了 4K、这次一打开就等很久
      quality = r.quality || fast;
      timed = {}; lastTimed = null;
      buildQuality();
      var initial = codex && r.first;
      var first = (initial ? Promise.resolve(initial) : api('render', { state: base, quality: fast })).then(function (img) {
        if (!initial) noteTime(fast, img.total_seconds);
        $('img-first').src = img.image;
        history.push({ image: img.image, state: clone(base), seconds: img.total_seconds, hidden: img.hidden || [], q: initial ? '1080p' : qLabel(fast) });
        show(0);
      });
      var info = api('scene').then(function (s) { scene = s; proxyKey = controlsKey(base); });
      return Promise.all([first, info]).then(function () {
        selectTab(tabs[0].id);
        if (same(r.state, base)) return;
        state = clone(r.state);   // 面板之前已经被调过（用户上次调的，或 AI 替用户调的），接着那个状态继续
        buildPane(); sync();
        return api('render', { state: clone(state), quality: fast }).then(function (cur) {
          tellModelQuietly(cur.context);
          history.push({ image: cur.image, state: clone(state), seconds: cur.total_seconds, hidden: cur.hidden || [], q: qLabel(fast) });
          show(history.length - 1); sync();
        });
      });
    }).catch(fail).then(function () { setBusy(false); });
  }
  window.__tuner = { box: box, go: function (id) { selectTab(id); }, tabs: function () { return tabs.map(function (t) { return t.cat + '/' + t.label + '=' + t.id; }); }, state: function () { return state; }, scene: function () { return scene; }, project: function (p) { return project(p, curCam()); } };   // 只给自测脚本读
  if (codex) codex.mountPanel(function () { return state; });
  (embedded ? connectHost() : Promise.resolve()).then(function () { return start(); }).catch(fail);
})();
