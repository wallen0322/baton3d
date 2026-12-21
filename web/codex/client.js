// 只注入 /codex 与 /codex/tune。会话的页面凭据在 URL 片段里，不进入请求日志。
(function () {
  'use strict';
  const $ = id => document.getElementById(id);
  const token = location.hash.slice(1);
  const tuner = location.pathname === '/codex/tune';
  const noteKey = 'tuner:' + token;
  let timer, sending = false, locked = false, lastJob = null, shownError = '', statusRequest = 0;
  let revision = 0, lastStatus = null, stateNow = null;
  const valid = /^[0-9a-f]{32}$/.test(token);
  const invalid = '请从 Codex 这轮对话里的链接打开，旧链接不能提交到新对话。';

  async function api(op, body) {
    if (!valid) throw Error(invalid);
    const response = await fetch('/api/codex/' + op, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(Object.assign({}, body, {token, revision}))
    });
    const data = await response.json();
    if (!response.ok) throw Error(data.error || '本机服务没有响应');
    return data;
  }
  function message(text, error) {
    $('message').textContent = text;
    $('message').classList.toggle('error', !!error);
  }
  function clearHint() {
    if (!locked && $('message').classList.contains('error')) message('');
  }
  function canonical(state) {
    return JSON.stringify(state, (_, v) => v && typeof v === 'object' && !Array.isArray(v)
      ? Object.fromEntries(Object.keys(v).sort().map(k => [k,v[k]])) : v);
  }
  function changed() {
    clearHint();
    if (!lastStatus || !tuner || sending || lastStatus.busy || lastStatus.action === 'cancelled') return;
    const current = stateNow();
    if (!current || !lastStatus.submitted || lastStatus.action !== 'handoff') return;
    const dirty = canonical(current) !== canonical(lastStatus.submitted) || !!$('direction').value.trim();
    $('done').disabled = !dirty;
    $('done').textContent = dirty ? '调好了，按这个改' : '这版已提交';
    if (dirty) {
      $('connection').textContent = lastStatus.waiting ? 'Codex 已连接' : '有新调整';
      message(lastStatus.waiting ? '' : '新调整可以提交，Codex 接收后会显示回执。');
    }
  }
  function lock(value) {
    locked = value;
    if (tuner) {
      $('done').disabled = value;
      $('done').textContent = value ? '正在提交…' : '调好了，按这个改';
    } else {
      document.querySelectorAll('#choices button, #choices select, #feedback button, #direction').forEach(n => n.disabled = value);
    }
    $('cancel').hidden = value;
  }
  function describe(r) {
    if (!r.action) return r.waiting ? 'Codex 已连接' : '等待 Codex 连接';
    if (r.action === 'cancelled') return '本轮已结束';
    if (r.action === 'final') return '成品已保存';
    return r.received ? 'Codex 已收到' : '已保存，等待 Codex 接收';
  }
  function update(r) {
    if (r.revision < revision) return;
    revision = r.revision || 0;
    lastStatus = r;
    $('connection').textContent = describe(r);
    $('connection').classList.toggle('connected', !!(r.waiting || r.received));
    lock(!!(r.busy || sending || r.action === 'cancelled' || (!tuner && r.action)));
    if (r.busy) {
      message(r.job ? '正在按选定的画面渲染成品…' : '正在整理预览和工程…');
      return;
    }
    if (r.action) {
      if (!tuner) { $('choices').hidden = true; $('feedback').hidden = true; $('spec').hidden = true; }
      if (r.action === 'final') {
        message('已按这一版直接出成品 · ' + r.seconds + ' 秒\n' + r.path);
        if (!tuner && r.job && r.job !== lastJob) {
          lastJob = r.job;
          api('final_status', {job:r.job}).then(j => {if (j.view) $('picture').src = j.view;}).catch(() => {});
        }
      } else if (r.action === 'cancelled') {
        if (tuner) {
          $('done').textContent = '本轮已结束';
          $('out').disabled = true;
        }
        message(r.revision > 1 ? '已结束等待。之前提交的版本已保留，继续修改请在 Codex 里打开新一轮。' : '已结束等待，没有提交修改。');
      } else {
        message(r.received ? '这一版已交给 Codex，可以接着调。' :
          '已保存本轮调整，等待接收。若对话已结束，请把这个目录发给 Codex。\n' + r.path);
      }
    } else if (r.failure && shownError !== r.failure) {
      shownError = r.failure;
      message(r.failure,true);
    }
    if (tuner && r.action === 'handoff') changed();
  }
  async function refresh() {
    clearTimeout(timer);
    const currentRequest = ++statusRequest;
    let again = true;
    try {
      const status = await api('status');
      if (currentRequest !== statusRequest) return;
      if (!sending) update(status);
      again = (tuner || !status.received) && status.action !== 'cancelled';
    } catch (e) {
      if (currentRequest !== statusRequest) return;
      $('connection').textContent = '连接已中断';
      message(e.message,true);
      again = valid && e instanceof TypeError;
    }
    if (again) timer = setTimeout(refresh, 1500);
  }
  async function submit(op, data) {
    if (sending || locked) return;
    statusRequest++;
    sending = true;
    lock(true);
    clearTimeout(timer);
    message(op === 'final_start' ? '正在按选定的画面渲染成品…' :
      op === 'cancel' ? '正在结束等待…' : '正在整理预览和工程…');
    try {
      const result = await api(op,data);
      if (result.revision) revision = result.revision;
      if (op === 'handoff' || op === 'revise') {
        if ($('direction').value.trim() === data.note.trim()) {
          $('direction').value = '';
          sessionStorage.removeItem(noteKey);
        }
      }
    } catch(e) {
      message(e.message,true);
    } finally {
      sending = false;
      await refresh();
    }
  }
  function connect() {
    $('direction').value = sessionStorage.getItem(noteKey) || '';
    $('direction').oninput = () => {
      changed();
      sessionStorage.setItem(noteKey, $('direction').value);
    };
    $('cancel').onclick = () => submit('cancel');
    refresh();
  }
  function mountPanel(readState) {
    stateNow = readState;
    const area = document.createElement('div');
    area.innerHTML = '<style>' +
      '.codex-line{display:flex;align-items:center;gap:8px;margin:10px 0 4px;flex-wrap:wrap}' +
      '.codex-line input{font:inherit;min-width:140px;flex:1;border:1px solid var(--line-2);background:var(--surface);border-radius:8px;padding:7px 10px;color:var(--text)}' +
      '#connection{color:var(--dim);font-size:12px}#connection.connected,#message{color:var(--ok)}' +
      '#message{overflow-wrap:anywhere;white-space:pre-wrap}#message.error{color:#ffb48e}' +
      '.bar{flex-wrap:wrap}.bar .done{color:var(--accent-ink);background:var(--accent)}.bar .done:hover:not(:disabled){background:#ffcb7f}' +
      '</style><div class="codex-line"><input id="direction" maxlength="4000" autocomplete="off" placeholder="给 Codex 补一句（可选）" aria-label="给 Codex 的补充说明">' +
      '<span id="connection" role="status"></span><button type="button" class="link" id="cancel" hidden>结束本轮</button></div><div id="message" role="status"></div>';
    $('sent').before(area);
    $('done').title = '把这一版、标记和补充说明直接交给当前 Codex 对话';
    connect();
  }
  async function review() {
    try {
      const r = await api('review');
      document.title = r.title + ' · Codex';
      $('name').textContent = r.title;
      $('picture').src = r.image;
      $('picture').hidden = false;
      $('load').hidden = true;
      $('choices').hidden = false;
      $('spec').textContent = '直接出图会保留现在的构图、材质和光影。';
      $('approve').onclick = () => submit('final_start',{kind:'image',spec:{height:Number($('resolution').value),samples:256}});
      $('tune').onclick = () => { location.assign('/codex/tune#' + token); };
      function feedback(show) {
        $('feedback').hidden = !show;
        $('choices').hidden = show;
        $('spec').hidden = show;
        $('revise').setAttribute('aria-expanded', String(show));
        if (show) $('direction').focus();
      }
      $('revise').onclick = () => feedback(true);
      $('back').onclick = () => feedback(false);
      $('feedback').onsubmit = e => {e.preventDefault(); submit('revise',{note:$('direction').value});};
      update(r);
      connect();
    } catch(e) {
      $('load').textContent = e.message;
      $('connection').textContent = '未连接';
    }
  }
  if (tuner) window.codexRound = {api,submit,mountPanel,changed,note:() => $('direction').value.trim()};
  else review();
})();
