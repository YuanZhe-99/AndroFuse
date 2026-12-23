// Status icon, compact flyout and full window share the active device and session list.
let pendingClick,
  miniPage = 'home';
const statusIcon = () =>
  `<button data-act="mini" class="mini-toggle" title="状态栏图标 · 单击快捷面板，双击主窗口，右键菜单" aria-label="状态栏图标" aria-expanded="${!!S.mini}"><img src="assets/mark.svg" alt="">${device()?.online ? '<b></b>' : ''}</button>`;
function hideMini() {
  clearTimeout(pendingClick);
  pendingClick = null;
  S.mini = false;
  miniPage = 'home';
  $('#mini').replaceChildren();
  $$('.mini-toggle').forEach((b) => b.setAttribute('aria-expanded', 'false'));
}
function toggleMini() {
  if (S.mini) {
    hideMini();
    return;
  }
  if (pendingClick) {
    hideMini();
    S.tray = false;
    render();
    return;
  }
  pendingClick = setTimeout(() => {
    pendingClick = null;
    S.mini = true;
    drawMini();
  }, 250);
}
function drawMini() {
  const root = $('#mini');
  if (!S.mini) {
    root.replaceChildren();
    return;
  }
  const d = device();
  const open = S.session.filter((w) => w.device === d?.id);
  const quick = (k, t, fn = 'launch', glyph = '') =>
    `<button data-act="${fn}" data-id="${k}" class="mini-shortcut" title="${t}">${glyph ? i(glyph, 23) : appIcon(k, 34)}<span>${t}</span></button>`;
  const record = S.transfers.find(
    (t) => t.device === d?.id && ['进行中', '已暂停', '等待连接'].includes(t.status),
  );
  const tools = d?.samsung ? ['mirror', 'dex', 'virtual', 'camera'] : ['mirror', 'virtual', 'camera'];
  const current = !d
    ? empty(
        'devices',
        '连接你的手机',
        '连接后即可快速打开手机应用。',
        btn('add-device', '添加设备', 'plus', 'primary'),
      )
    : `<div class="mini-device"><button data-act="mini-devices" title="切换设备">${thumb(d)}${devText(d)}${i('down', 15)}</button>${d.online && d.access.stats ? `<small>${i('battery', 19)}${d.battery}%</small>` : ''}${ib('tray', 'more', '托盘菜单')}</div>` +
      (d.online
        ? `<div class="mini-modes">${tools.map((k) => quick(k, k === 'dex' ? 'DeX' : modes[k])).join('')}</div>
    <div class="mini-section"><h4>收藏</h4>${btn('nav', '全部应用', '', 'ghost small', 'data-id="apps"')}</div>
    <div class="mini-apps">${
      d.fav
        .slice(0, 8)
        .map((k) => quick(k, nameOf(k)))
        .join('') || btn('add-fav', '添加收藏', 'plus', 'ghost accent')
    }</div>
    ${open.length ? `<div class="mini-section"><h4>正在运行</h4><small>${open.length}</small></div><div class="mini-running">${open.map((w) => `<div><button data-act="focus" data-id="${w.key}">${appIcon(w.id, 22)}<span>${winLabel(w)}</span></button>${ib('mini-end', 'close', '关闭' + winLabel(w), `data-id="${w.key}"`, 14)}</div>`).join('')}</div>` : ''}`
        : `<div class="mini-offline">${d.busy ? spin() : i('disconnect', 25)}<p>${d.busy ? '正在重新连接…' : '设备已断开，检查手机或网络连接。'}</p>${btn(d.busy ? 'mini-cancel' : 'mini-reconnect', d.busy ? '取消连接' : '重新连接', '', 'primary')}</div>`) +
      (record
        ? `<button class="mini-transfer" data-task-id="${record.key}" data-act="mini-transfers">${progress(record.status + ' · ' + esc(record.name), record.pct)}</button>`
        : '');
  const picker = `<div class="mini-section">${ib('mini-home', 'back', '返回快捷面板')}<strong>切换设备</strong><span class="stretch"></span>${ib('add-device', 'plus', '添加设备')}</div>${S.devices.map((x) => `<button class="menu-item dev" data-act="mini-switch" data-id="${x.id}">${thumb(x)}${devText(x)}${x === d ? i('check', 17) : ''}</button>`).join('')}`;
  root.innerHTML = `<section class="flyout" role="dialog" aria-label="快捷面板"><div class="mini-content">${miniPage === 'devices' ? picker : current}</div>
    <footer>${d?.online && miniPage === 'home' ? ib('send-file', 'send', '发送文件') + ib('new-clip', 'clip', '发送文本') + `<div class="mini-bell">${ib('nav', 'bell', '查看通知', 'data-id="bell"')}${count(d) ? '<b></b>' : ''}</div>` : ''}<div class="stretch"></div>${S.assistant ? ib('stop-assistant', 'power', '停止本地助手', '', 17, 'danger') : ''}${ib('nav', 'settings', '设置', 'data-id="settings"')}${btn('restore', '主窗口', 'pop', 'ghost small')}</footer></section>`;
  $$('.mini-toggle').forEach((b) => b.setAttribute('aria-expanded', 'true'));
}
function miniActions(a, id) {
  switch (a) {
    case 'mini':
      toggleMini();
      return true;
    case 'mini-open':
      S.mini = true;
      drawMini();
      return true;
    case 'mini-devices':
      miniPage = 'devices';
      drawMini();
      return true;
    case 'mini-home':
      miniPage = 'home';
      drawMini();
      return true;
    case 'mini-switch':
      S.prefs.mic = false;
      S.active = +id;
      miniPage = 'home';
      S.tab = 'fav';
      S.query = '';
      S.edit = false;
      if (!S.tray) navigate('apps');
      else render();
      writePrefs();
      return true;
    case 'mini-end':
      leaveWin(session(id), true);
      return true;
    case 'mini-cancel':
      clearTimeout(device().timer);
      device().busy = false;
      render();
      return true;
    case 'mini-reconnect':
      reconnect(device());
      return true;
    case 'mini-transfers':
      S.tray = false;
      hideMini();
      S.queue = true;
      navigate('files');
      return true;
    default:
      if (S.mini || pendingClick) hideMini();
      return false;
  }
}
function desktopTray() {
  return `<div class="desktop-hint">${btn('restore', '打开主窗口', 'pop', '')}${btn('mini-open', '打开快捷面板', 'apps', '')}</div><div class="taskbar"><span>单击图标打开快捷面板</span>${statusIcon()}${i('wifi', 16)}${i('volume', 16)}<small>10:32<br>2026/12/23</small></div>`;
}
