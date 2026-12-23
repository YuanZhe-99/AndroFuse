// All records belong to this document. No device, OS clipboard or network APIs are used.
const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector, root = document) => Array.from(root.querySelectorAll(selector));
const esc = (value) =>
  String(value ?? '').replace(
    /[&<>"']/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c],
  );
const i = icon;
const modes = { mirror: '手机镜像', dex: 'Samsung DeX', virtual: '虚拟桌面', camera: '摄像头' };
const titles = {
  apps: '应用',
  files: '文件',
  bell: '通知',
  clip: '剪贴板',
  devices: '我的设备',
  settings: '设置',
  work: '窗口',
};
const sections = {
  general: '常规',
  picture: '画面与声音',
  sharing: '跨设备协同',
  network: '远程连接',
  advanced: '高级设置',
  privacy: '安全与隐私',
  about: '关于与诊断',
};
const sectionIcons = {
  general: 'settings',
  picture: 'screen',
  sharing: 'devices',
  network: 'globe',
  advanced: 'sliders',
  privacy: 'shield',
  about: 'info',
};
const appOrder =
  'alipay bilibili chrome douyin map mail jd keep qq red taobao wechat netease youtube meituan spotify teams zhihu phoneApp message gallery calendar cameraApp notes browser calculator filesApp clockApp weather system contacts drive maps music photos store recorder telegram outlook health video'.split(
    ' ',
  );
const defaults = ['wechat', 'bilibili', 'netease', 'red', 'map', 'gallery', 'notes', 'calculator'];
const nameOf = (id) => apps[id]?.[0] || modes[id] || id;
const makeDevice = (id, name, route, online = true, samsung = true) => ({
  id,
  name,
  original: name,
  route,
  online,
  samsung,
  battery: id === 1 ? 86 : 63,
  auto: true,
  enhanced: true,
  access: {
    clip: true,
    bell: true,
    files: true,
    continuity: true,
    control: true,
    stats: true,
    media: false,
    guard: false,
    beacon: true,
  },
  fav: id === 1 ? [...defaults] : ['chrome', 'mail', 'maps', 'photos', 'youtube', 'calculator'],
  recent: ['calculator', 'wechat', 'gallery', 'netease', 'chrome', 'calendar'],
  last: '刚刚',
  notes: ['周末出行清单', '读书摘录', '产品评审记录'],
  messages: [],
  clips: [
    ['手机', '周五下午 3 点，在一楼大厅集合。', '10:28'],
    ['电脑', 'AndroFuse 设计评审', '09:46'],
    ['手机', 'https://example.org/trips/lake', '昨天'],
  ],
  routePref: '自动',
  folder: 'root',
  notices: [
    ['wechat', '林小满', '周六一起去湖边吗？我找到一条很不错的路线。', '10:32'],
    ['calendar', '日程提醒', '设计评审将在 15 分钟后开始。', '10:15'],
    ['mail', '工作室', '本周拍摄计划已更新，附件是新的时间表。', '09:48'],
    ['netease', '每日推荐', '今天的歌单已准备好。', '昨天', true],
  ],
  screenOff: false,
});
const defaultPrefs = {
  theme: 'light',
  lang: '简体中文',
  tray: true,
  close: '最小化到托盘',
  streamOpen: '主窗口',
  appOpen: '独立窗口',
  sound: true,
  handoff: true,
  offer: true,
  discover: true,
  quality: '自动',
  size: '跟随手机',
  fps: '60 fps',
  codec: '自动',
  cam: '后置',
  p2p: true,
  daily: true,
  install: '从不',
  newnet: '不加入',
  networks: [{ name: '家庭网络', label: '家庭网络', server: '', on: true }],
  fit: true,
  recent: true,
  layout: 'grid',
  sort: '默认排序',
};
const readPrefs = () => {
  try {
    return JSON.parse(localStorage.getItem('af-design-v4')) || {};
  } catch {
    return {};
  }
};
const writePrefs = () => {
  try {
    localStorage.setItem(
      'af-design-v4',
      JSON.stringify({
        prefs: { ...S.prefs, mic: false },
        devices: S.devices.map(
          ({ id, fav, name, recent, auto, original, route, samsung, enhanced, routePref }) => ({
            id,
            fav,
            name,
            recent,
            auto,
            original,
            route,
            samsung,
            enhanced,
            routePref,
          }),
        ),
        device: S.active,
        bounds: S.bounds,
      }),
    );
  } catch {
    /* Some local previews disable persistence. */
  }
};
function init(first = false, load = false) {
  const saved = load ? readPrefs() : {};
  const devices = first
    ? []
    : (saved.devices?.map((d) =>
        Object.assign(makeDevice(d.id, d.original || d.name, d.route || 'USB', d.id !== 3, d.samsung), d),
      ) ?? [
        makeDevice(1, 'Galaxy Z Fold8', 'USB'),
        makeDevice(2, 'Pixel 9 Pro', 'Wi-Fi', true, false),
        makeDevice(3, 'Galaxy Tab S10', '远程', false),
      ]);
  if (devices[2]) devices[2].last = '昨天 21:34';
  const session =
    devices.some((d) => d.id === 1) && devices.length > 1
      ? ['wechat', 'netease'].map((id, index) => ({
          id,
          key: index + 1,
          device: 1,
          min: true,
          z: 11 + index,
          place: 'float',
          x: 360,
          y: 64,
          width: 390,
          height: 630,
          sound: true,
          input: '鼠标',
          calc: '0',
          ...(saved.prefs?.fit ? saved.bounds?.[id] : {}),
        }))
      : [];
  return {
    devices,
    active: devices.find((d) => d.id === saved.device)?.id || devices[0]?.id,
    page: 'apps',
    section: 'general',
    prefs: { ...structuredClone(defaultPrefs), ...saved.prefs },
    bounds: saved.bounds || {},
    query: '',
    tab: 'fav',
    next: Math.max(3, ...devices.map((d) => d.id)) + 1,
    edit: false,
    session,
    front: 0,
    z: 12,
    sequence: session.length,
    tray: false,
    compact: false,
    rail: false,
    onlineOnly: false,
    transfers: [],
    files: [],
    assistant: false,
    audit: [],
    tools: 'ready',
    vm: '未下载',
  };
}
let S = init(new URLSearchParams(location.search).get('start') === 'first', true);
const device = (id = S.active) => S.devices.find((d) => d.id === +id);
const visibleApps = (d) => appOrder.filter((id) => d.samsung || !['notes', 'browser', 'health'].includes(id));
const session = (id) => S.session.find((w) => w.key === +id);
const running = (id, d = device()) => S.session.find((w) => w.id === id && w.device === d?.id);
const winLabel = (w) => nameOf(w.id);
const count = (d) => (d?.access.bell ? d.notices.filter((x) => !x[4]).length : 0);
const status = (d) =>
  d.busy
    ? '正在连接…'
    : d.online
      ? `${d.route === '远程' ? '远程 · 中继' : d.route} 已连接`
      : d.error
        ? '连接中断'
        : '未连接';
const dot = (d) => `<b class="status-dot ${d.busy ? 'wait' : d.online ? 'on' : ''}"></b>`;
const btn = (action, text, glyph = '', cls = '', params = '') =>
  `<button type="button" class="btn ${cls}" data-act="${action}" ${params}>${glyph ? i(glyph, 17) : ''}${text ? `<span>${text}</span>` : ''}</button>`;
const ib = (action, glyph, title, extra = '', size = 18, cls = '') =>
  `<button type="button" class="icon-btn ${cls}" data-act="${action}" title="${esc(title)}" aria-label="${esc(title)}" ${extra}>${i(glyph, size)}</button>`;
const item = (action, title, glyph = '', extra = '', trail = '', cls = '') =>
  `<button class="menu-item ${cls}" data-act="${action}" ${extra}>${glyph ? i(glyph, 17) : '<span class="spacer-icon"></span>'}<span>${title}</span>${trail ? `<small>${trail}</small>` : ''}</button>`;
const tab = (action, id, label, checked, disabled = false) =>
  `<button class="tab ${checked ? 'selected' : ''}" data-act="${action}" data-id="${id}" aria-pressed="${checked}" ${disabled ? 'disabled' : ''}>${label}</button>`;
const routeIcon = (d) => (d.route === '远程' ? 'globe' : d.route === 'USB' ? 'usb' : 'wifi');
const thumb = (d) =>
  `<span class="phone-thumb ${d.id % 2 === 0 ? 'violet' : ''} ${d.name.includes('Tab') ? 'tablet' : ''}"></span>`;
const devText = (d) =>
  `<span class="stack"><strong>${esc(d.name)}</strong><small>${dot(d)}${status(d)}</small></span>`;
const field = (id, label, placeholder = '', value = '', type = 'text') =>
  `<label class="field">${label}<input id="${id}" type="${type}" autocomplete="off" placeholder="${esc(placeholder)}" value="${esc(value)}" maxlength="100"></label>`;
const empty = (glyph, title, body, buttons = '') =>
  `<div class="empty"><div class="empty-icon">${i(glyph, 32)}</div><h2>${title}</h2><p>${body}</p><div class="actions">${buttons}</div></div>`;
const progress = (label, pct = null) =>
  `<div class="progress-label"><span>${label}</span>${pct !== null ? `<small>${pct}%</small>` : ''}</div><div class="progress ${pct === null ? 'indeterminate' : ''}"><b style="width:${pct ?? 34}%"></b></div>`;
const toggle = (id, label, value, action = 'pref', extra = '') =>
  `<button data-act="${action}" data-id="${id}" class="switch" role="switch" aria-label="${esc(label)}" aria-checked="${!!value}" ${extra}><b></b></button>`;
const options = (id, list, value, action = 'select', label = id) =>
  `<select data-change="${action}" aria-label="${esc(label)}" data-id="${id}">${list.map((x) => `<option ${x === value ? 'selected' : ''}>${esc(x)}</option>`).join('')}</select>`;
const row = (title, note, control = '', glyph = '') =>
  `<div class="row">${glyph ? i(glyph, 19) : ''}<div class="stack"><strong>${title}</strong>${note ? `<small>${note}</small>` : ''}</div>${control}</div>`;
const group = (title, content) => `<section class="group"><h3>${title}</h3><div>${content}</div></section>`;
const spin = () => '<span class="spinner" aria-hidden="true"></span>';
const sep = '<hr>';
let timer,
  modalTimer,
  popupAnchor,
  returnFocus,
  undo,
  modalKey = '',
  transferTimer,
  focusIndex = -1;
const deferred = new Set();
function later(fn, ms = 700) {
  const id = setTimeout(() => {
    deferred.delete(id);
    fn();
  }, ms);
  deferred.add(id);
  return id;
}
function toast(message, action = '', fn = null) {
  clearTimeout(timer);
  undo = fn;
  $('#notice').innerHTML = message
    ? `<div class="toast">${i('check', 17)}<span>${esc(message)}</span>${action ? btn('undo', action) : ''}${ib('dismiss', 'close', '关闭提示', '', 14)}</div>`
    : '';
  if (message) timer = setTimeout(() => toast(''), fn ? 5700 : 3000);
}
function closePopup() {
  $('#popup').replaceChildren();
  popupAnchor = null;
}
function popup(anchor, content, width = 220, point) {
  if (popupAnchor === anchor && !point) {
    closePopup();
    return;
  }
  closePopup();
  popupAnchor = anchor;
  const host = $('#shell').getBoundingClientRect(),
    r = anchor?.getBoundingClientRect() || host;
  $('#popup').innerHTML =
    `<div class="menu" style="width:${width}px" role="group" aria-label="快捷操作">${content}</div>`;
  const menu = $('.menu'),
    box = menu.getBoundingClientRect();
  const x = (point ? point.x : r.left + box.width > host.right - 12 ? r.right - box.width : r.left) - host.left;
  const y = (point ? point.y : r.bottom + 5) - host.top;
  menu.style.left = Math.max(6, Math.min(x, host.width - box.width - 7)) + 'px';
  menu.style.top =
    Math.max(
      6,
      y + box.height > host.height - 8
        ? Math.min(host.height - box.height - 8, point ? y : Math.max(6, r.top - host.top - box.height - 5))
        : y,
    ) + 'px';
}
function modal(title, body, footer = '', key = '', wide = '') {
  closePopup();
  clearTimeout(modalTimer);
  if (!$('#layer').childElementCount) returnFocus = document.activeElement;
  modalKey = key;
  $('#layer').innerHTML =
    `<div class="scrim"><section class="dialog ${wide}" role="dialog" aria-modal="true" aria-label="${esc(title)}"><header><h2>${title}</h2>${ib('cancel', 'close', '关闭对话框')}</header><div class="dialog-content">${body}</div>${footer ? `<footer>${footer}</footer>` : ''}</section></div>`;
  const target =
    $('.dialog [autofocus]') ||
    $('.dialog input:not([type=checkbox])') ||
    $('.dialog .primary:not(:disabled)') ||
    $('.dialog button');
  target?.focus({ preventScroll: true });
}
function dismiss() {
  clearTimeout(modalTimer);
  modalKey = '';
  $('#layer').replaceChildren();
  if (returnFocus?.isConnected) returnFocus.focus({ preventScroll: true });
  returnFocus = null;
}
const cancel = () => btn('cancel', '取消');
let confirmFn;
function confirmBox(title, body, label, fn, danger = false) {
  confirmFn = fn;
  modal(
    title,
    `<p>${body}</p>`,
    cancel() + btn('confirm', label, '', danger ? 'danger-fill' : 'primary'),
    'confirm',
    'compact-dialog',
  );
}
function busy(label, then, body = '请稍候，完成后会自动返回。', ms = 960) {
  modal(label, `<p>${body}</p>${progress(label)}`, cancel(), 'busy', 'compact-dialog');
  modalTimer = setTimeout(() => {
    dismiss();
    then();
  }, ms);
}
function navigate(page, section) {
  S.page = page;
  S.query = '';
  S.edit = false;
  S.front = 0;
  S.split = null;
  if (section) S.section = section;
  S.session.forEach((w) => (w.min = true));
  closePopup();
  dismiss();
  render(true);
}
function theme() {
  const dark =
    S.prefs.theme === 'dark' ||
    (S.prefs.theme === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
}
function render(reset = false) {
  theme();
  const old = $('#main').scrollTop;
  const shell = $('#shell');
  shell.className = [
    S.compact ? 'compact' : '',
    S.rail ? 'rail' : '',
    S.tray ? 'hidden-main' : '',
    S.session.length ? 'sessions' : '',
    S.page === 'work' ? 'work' : '',
  ].join(' ');
  $('#desktop').classList.toggle('framed', S.compact || S.tray);
  const d = device();
  document.title = `AndroFuse · ${titles[S.page]}`;
  $('#titlebar').innerHTML =
    `<span class="brand"><img src="assets/mark.svg" alt="">AndroFuse</span>${ib('rail', 'panel', '收起或展开侧栏', '', 17, 'rail-toggle')}<div class="stretch"></div>${btn('demo', '演示', 'sliders', 'demo-btn ghost')}${ib('theme', document.documentElement.dataset.theme === 'dark' ? 'sun' : 'moon', '切换浅色或深色模式')}${statusIcon()}<u></u>${ib('minimize', 'minus', '最小化到托盘', '', 15, 'caption')}${ib('compact', S.compact ? 'maximize' : 'restore', S.compact ? '最大化' : '模拟小窗口', '', 14, 'caption')}${ib('close-main', 'close', '关闭主窗口', '', 15, 'caption win-close')}`;
  $('#sidebar').innerHTML =
    `<button class="device-switch" data-act="device-menu" title="${d ? esc(d.name) + ' · ' + status(d) : '添加设备'}" aria-label="切换设备">${d ? thumb(d) + devText(d) : i('plus') + '<strong>添加设备</strong>'}${i('down', 16)}</button>
  <nav>${['apps', 'files', 'bell', 'clip'].map((p) => nav(p, count(d))).join('')}</nav>
  <div class="session-list">${S.session.length ? `<h4>正在运行 <span>${S.session.length}</span></h4>` : ''}${S.session.map((w) => `<div class="side-session ${S.front === w.key ? 'current' : ''}"><button data-act="focus" data-id="${w.key}" title="${winLabel(w)} · ${esc(device(w.device)?.name)}">${appIcon(w.id, 23)}<span>${winLabel(w)}${w.device !== d?.id ? `<small class="other-device">${esc(device(w.device).name)}</small>` : ''}</span>${!device(w.device)?.online ? i('disconnect', 14) : ''}</button>${ib('end', 'close', '关闭' + winLabel(w), `data-id="${w.key}"`, 14)}</div>`).join('')}</div>
  <nav class="side-bottom">${S.assistant ? btn('stop-assistant', '停止助手', 'power', 'danger') : ''}${nav('devices')}${nav('settings')}</nav>`;
  drawMini();
  if (S.tray) {
    $('#main').innerHTML = '';
    $('#windows').innerHTML = '';
    $('#dock').innerHTML =
      S.tray === 'quit'
        ? `<div class="tray-card"><img src="assets/mark.svg" alt=""><h2>已退出演示窗口</h2>${btn('restore', '打开 AndroFuse', '', 'primary')}</div>`
        : desktopTray();
    $('#dock .mini-toggle')?.setAttribute('aria-expanded', !!S.mini);
    return;
  }
  $('#dock').innerHTML = '';
  $('#main').innerHTML =
    !d && S.page !== 'settings'
      ? welcome()
      : {
          apps: launcher,
          files: fileView,
          bell: notifications,
          clip: clipboardView,
          devices: devicesView,
          settings: settingsView,
          work: () => '',
        }[S.page](d);
  $('#main').scrollTop = reset ? 0 : old;
  drawWindows();
}
function nav(p, n) {
  return `<button data-act="nav" data-id="${p}" class="nav ${S.page === p ? 'current' : ''}" ${S.page === p ? 'aria-current="page"' : ''} aria-label="${titles[p]}" title="${titles[p]}">${i(p === 'files' ? 'folder' : p, 20)}<span>${titles[p]}</span>${p === 'bell' && n ? `<b class="badge">${n}</b>` : ''}${p === 'files' && S.transfers.some((t) => t.status === '进行中') ? spin() : ''}</button>`;
}
function pageHead(title, controls = '') {
  return `<header class="page-head"><h1>${title}</h1><div class="actions">${controls}</div></header>`;
}
function welcome() {
  return `<div class="welcome"><div class="pair-art"><div class="monitor"><img src="assets/mark.svg" alt=""></div><span class="phone-thumb"></span><em>${i('link', 22)}</em></div><h1>连接你的手机</h1><p>在电脑上打开手机应用、查看通知和传输文件。</p><div class="ways">${[
    ['usb', 'USB 数据线', '首次连接推荐'],
    ['wifi', '同一 Wi-Fi', '使用配对码'],
    ['remote', '远程连接', '通过已加入的网络'],
  ]
    .map(
      ([k, t, n]) =>
        `<button data-act="pair" data-id="${k}">${i(k === 'remote' ? 'globe' : k, 23)}<span class="stack"><strong>${t}</strong><small>${n}</small></span>${i('right', 16)}</button>`,
    )
    .join('')}</div>${btn('pair', '通过地址连接', '', 'ghost accent', 'data-id="address"')}</div>`;
}
function connectionBanner(d) {
  if (d.online) return '';
  return `<div class="banner ${d.busy ? '' : 'warning'}">${d.busy ? spin() : i('disconnect', 21)}<span class="stack"><strong>${esc(d.name)}${d.busy ? ' 正在重新连接' : d.error ? ' 的连接已中断' : ' 未连接'}</strong><small>${d.busy ? '已保留打开的窗口和传输进度。' : d.error ? '请检查数据线或手机网络，然后重试。' : '上次连接于' + d.last + '。'}</small></span>${btn(d.busy ? 'abort-connect' : 'reconnect', d.busy ? '取消' : '重新连接', '', '', `data-id="${d.id}"`)}</div>`;
}
function searchField() {
  return `<div class="search-box">${i('search', 18)}<input type="search" id="query" autocomplete="off" placeholder="搜索应用、设备或操作" aria-label="搜索应用、设备或操作" value="${esc(S.query)}">${S.query ? ib('clear-search', 'close', '清除搜索', '', 14) : '<kbd>Ctrl K</kbd>'}</div>`;
}
function launcher(d) {
  return `${pageHead('应用', searchField())}${connectionBanner(d)}<div id="library">${library(d)}</div>`;
}
function library(d) {
  const q = S.query.trim().toLowerCase();
  const all = visibleApps(d).filter((k) =>
    q.split(/\s+/).every((v) => (nameOf(k) + ' ' + apps[k][1]).toLowerCase().includes(v)),
  );
  const tools = Object.keys(modes).filter((m) => m !== 'dex' || d.samsung);
  const faves = (S.tab === 'fav' ? d.fav : d.recent).filter((k) => visibleApps(d).includes(k));
  if (q) {
    const matched = Object.entries({
      ...Object.fromEntries(tools.map((k) => [k, modes[k]])),
      ...titles,
      ...sections,
      add: '添加设备',
      send: '发送文件',
      theme: document.documentElement.dataset.theme === 'dark' ? '切换浅色模式' : '切换深色模式',
      continuity: '继续手机应用',
      clipboard: '发送剪贴板',
    }).filter(
      ([id, t]) =>
        id !== 'work' && (t.toLowerCase().includes(q) || (id === 'mirror' && '投屏 screen'.includes(q))),
    );
    const others = S.devices.filter((x) => x.name.toLowerCase().includes(q));
    const wins = S.session.filter((w) => w.device !== d.id && winLabel(w).toLowerCase().includes(q));
    if (wins.length)
      return `<div class="section-head"><h2>正在运行</h2></div><div class="search-actions">${wins.map((w) => item('focus', winLabel(w), 'window', `data-id="${w.key}"`, esc(device(w.device).name))).join('')}</div>${all.length ? `<div class="section-head"><h2>这台手机上的应用</h2></div>${grid(all, d, true)}` : ''}`;
    return `${all.length ? `<div class="section-head"><h2>应用 <small>${all.length}</small></h2></div>${grid(all, d, true)}` : ''}${matched.length || others.length ? `<div class="section-head"><h2>设备与操作</h2></div><div class="search-actions">${others.map((x) => item('switch-device', esc(x.name), 'phone', `data-id="${x.id}"`, status(x))).join('')}${matched.map(([k, t]) => item('search-action', t, sectionIcons[k] || { mirror: 'phone', dex: 'screen', virtual: 'window', camera: 'camera', add: 'plus', send: 'send', theme: 'moon' }[k] || k, `data-id="${k}"`, i('right', 14))).join('')}</div>` : ''}${!all.length && !matched.length && !others.length ? empty('search', '没有找到匹配项', '换个关键词，或重新获取手机上的应用。', btn('refresh-apps', '重新获取应用', 'refresh')) : ''}`;
  }
  return `<div class="quick" style="--modes:${tools.length}">${tools.map((k) => `<button class="quick-btn ${k}" data-act="launch" data-id="${k}" ${!d.online ? 'disabled' : ''}>${shortcutArt(k)}<span>${modes[k]}</span>${i('right', 15)}</button>`).join('')}</div>
  <div class="section-head fav-head"><div class="tabs">${tab('tab', 'fav', '收藏', S.tab === 'fav')}${S.prefs.recent ? tab('tab', 'recent', '最近使用', S.tab === 'recent') : ''}</div>${S.tab === 'fav' ? btn('edit', S.edit ? '完成' : '编辑', S.edit ? 'check' : 'edit', 'ghost small') : faves.length ? btn('clear-recent', '清空记录', '', 'ghost small') : ''}</div>
  ${faves.length || S.edit ? `<div class="app-grid favorites ${S.edit ? 'editing' : ''}">${faves.map((id) => tile(id, d, true)).join('')}${S.edit ? `<button class="add-tile" data-act="add-fav">${i('plus', 24)}<span>添加收藏</span></button>` : ''}</div>` : `<div class="hint-line">${S.tab === 'fav' ? '收藏常用应用，方便下次快速打开。' : '最近打开的应用会出现在这里。'}${S.tab === 'fav' ? btn('add-fav', '添加收藏', 'plus', 'ghost accent') : ''}</div>`}
  <div class="section-head all-head"><h2>全部应用 <small>${all.length}</small></h2><div class="actions">${btn('sort', S.prefs.sort, 'sort', 'ghost small')}${ib('layout', S.prefs.layout === 'grid' ? 'list' : 'apps', S.prefs.layout === 'grid' ? '切换列表' : '切换网格')}${ib('refresh-apps', 'refresh', '重新获取应用', !d.online || d.loading ? 'disabled' : '', 17)}</div></div>
  ${d.loading ? `<div class="skeleton" role="status">${spin()}正在获取手机应用…</div>` : d.failed ? empty('warn', '未能获取应用', '手机可能已锁定。请在手机上确认连接后重试。', btn('refresh-apps', '重试', 'refresh')) : grid(all, d)}`;
}
function grid(ids, d, search = false) {
  if (S.prefs.sort === '名称顺序') ids.sort((a, b) => nameOf(a).localeCompare(nameOf(b), 'zh-Hans-CN'));
  if (S.prefs.sort === '最近使用')
    ids.sort(
      (a, b) =>
        (d.recent.includes(a) ? d.recent.indexOf(a) : 99) - (d.recent.includes(b) ? d.recent.indexOf(b) : 99),
    );
  return `<div class="app-grid ${S.prefs.layout === 'list' ? 'app-list' : ''} ${search ? 'results' : ''}">${ids.map((k) => tile(k, d, false, search)).join('')}</div>`;
}
function tile(id, d, fav, search) {
  const title = nameOf(id),
    starred = d.fav.includes(id),
    edit = S.edit && fav;
  return `<div class="tile ${running(id, d) ? 'running' : ''} ${starred ? 'starred' : ''}" data-app="${id}" ${fav && S.tab === 'fav' ? `draggable="true"` : ''}><button class="tile-open" data-act="${edit ? 'favorite' : 'launch'}" data-id="${id}" ${!d.online && !edit ? 'disabled' : ''} aria-label="${edit ? '取消收藏' : '打开'}${title}" title="${title}">${appIcon(id)}<span>${title}</span></button><button class="star-btn ${edit || search ? 'always' : ''}" data-act="favorite" data-id="${id}" title="${starred ? '取消收藏' : '收藏'}${title}" aria-label="${starred ? '取消收藏' : '收藏'}${title}">${i(edit ? 'minus' : 'star', 15, starred && !edit)}</button></div>`;
}
function switchDevice(id) {
  if (!device(id)) return;
  if (S.active !== +id) S.prefs.mic = false;
  S.active = +id;
  S.tab = 'fav';
  navigate('apps');
  writePrefs();
}
function deviceMenu(el) {
  popup(
    el,
    `<div class="menu-title">切换设备</div>${S.devices.map((d) => `<button class="menu-item dev" data-act="switch-device" data-id="${d.id}">${thumb(d)}${devText(d)}${S.active === d.id ? i('check', 17) : ''}</button>`).join('')}${sep}${item('add-device', '添加设备', 'plus')}${item('nav', '管理设备', 'devices', 'data-id="devices"')}`,
    258,
  );
}
function appMenu(el, id, point) {
  const d = device(),
    win = running(id);
  popup(
    el,
    `<div class="menu-title">${nameOf(id)}</div>${item('launch', win ? '切换到窗口' : '打开', 'window', `data-id="${id}" ${!d.online ? 'disabled' : ''}`)}${item('launch-at', '在主窗口打开', 'panel', `data-id="${id}" data-place="main"`)}${item('launch-at', '在独立窗口打开', 'pop', `data-id="${id}" data-place="float"`)}${item('launch-at', '并排打开', 'split', `data-id="${id}" data-place="split" ${S.session.some((w) => w.id !== id && device(w.device).online) ? '' : 'disabled'}`)}${apps[id] ? sep + item('favorite', d.fav.includes(id) ? '取消收藏' : '添加到收藏', 'star', `data-id="${id}"`) + item('shortcut', '创建桌面快捷方式', 'external', `data-id="${id}"`) : ''}${win ? sep + item('end', '关闭窗口', 'close', `data-id="${win.key}"`) : ''}`,
    212,
    point,
  );
}
function pickFavorites() {
  const d = device();
  modal(
    '编辑收藏',
    `<p>选择要在应用页优先显示的应用。</p><div class="pick-grid">${visibleApps(d)
      .map(
        (k) =>
          `<button class="pick" data-act="pick-fav" data-id="${k}" aria-pressed="${d.fav.includes(k)}">${appIcon(k, 36)}<span>${nameOf(k)}</span>${i('check', 14)}</button>`,
      )
      .join('')}</div>`,
    cancel() + btn('save-fav', '完成', '', 'primary'),
    'favorites',
    'large-dialog',
  );
}

function demoMenu(el) {
  const d = device();
  popup(
    el,
    `<div class="menu-title">原型演示 · 仅使用模拟数据</div>${item('reset', '首次使用', 'link', 'data-id="first"')}${item('compact', S.compact ? '恢复桌面尺寸' : '小窗口布局', 'restore')}${item('tray-preview', '状态栏快捷面板', 'tray')}${item('tray', '托盘右键菜单', 'list')}${sep}${item('interrupt', '模拟意外断开', 'disconnect', !d?.online ? 'disabled' : '')}${item('network-fail', '模拟应用加载失败', 'warn', !d?.online ? 'disabled' : '')}${item('deny', '模拟权限未开启', 'shield', !d ? 'disabled' : '')}${item('secure', '模拟受保护画面', 'lock', !S.session.length ? 'disabled' : '')}${sep}${item('reset', '恢复初始演示', 'refresh', 'data-id="default"')}`,
    242,
  );
}
function trayMenu(el) {
  const d = device();
  popup(
    el,
    `<div class="menu-title">AndroFuse · ${S.devices.filter((x) => x.online).length} 台已连接</div>` +
      (S.assistant ? item('stop-assistant', '立即停止助手', 'power', '', '', 'danger') + sep : '') +
      item('restore', '显示主窗口', 'window') +
      item('tray-devices', d ? esc(d.name) : '添加设备', 'phone', '', i('right', 14)) +
      (d?.online
        ? item('launch', '手机镜像', 'phone', 'data-id="mirror"') +
          (d.samsung ? item('launch', 'Samsung DeX', 'screen', 'data-id="dex"') : '') +
          item('launch', '虚拟桌面', 'window', 'data-id="virtual"') +
          item('tray-apps', '打开应用', 'apps', '', i('right', 14)) +
          item('launch', '摄像头', 'camera', 'data-id="camera"') +
          item('send-file', '发送文件', 'send') +
          item('new-clip', '发送文本', 'clip') +
          item('quick-shot', '手机截图', 'camera') +
          item('quick-off', d.screenOff ? '点亮手机屏幕' : '关闭手机屏幕', 'power') +
          item('drop', '断开连接', 'disconnect', `data-id="${d.id}"`)
        : d
          ? item('reconnect', '重新连接', 'refresh', `data-id="${d.id}"`)
          : '') +
      sep +
      (S.session.length
        ? item('tray-windows', '打开的窗口', 'window', '', S.session.length + ' ' + i('right', 14))
        : '') +
      item('tray-networks', '远程连接', 'globe', '', i('right', 14)) +
      item('tray-vm', '本机 Android', 'screen', '', i('right', 14)) +
      item('nav', '设置', 'settings', 'data-id="settings"') +
      sep +
      item('quit', '退出 AndroFuse', 'power'),
    245,
  );
}
function reset(first) {
  deferred.forEach(clearTimeout);
  deferred.clear();
  clearInterval(transferTimer);
  dismiss();
  closePopup();
  toast('');
  S = init(first);
  if (!first)
    try {
      localStorage.removeItem('af-design-v4');
    } catch {}
  render(true);
}
function activate(a, id, el) {
  const anchor = S.tray ? $('#dock .mini-toggle') : $('#titlebar .mini-toggle');
  if (miniActions(a, id)) return;
  if (
    S.tray &&
    ['add-device', 'add-fav', 'send-file', 'new-clip', 'send-selected', 'download-file'].includes(a)
  ) {
    S.tray = false;
    render();
  }
  const d = device();
  switch (a) {
    case 'nav':
      S.tray = false;
      if (sections[id]) navigate('settings', id);
      else {
        if (id === 'files') S.queue = false;
        navigate(id);
      }
      break;
    case 'device-menu':
      d ? deviceMenu(el) : pair();
      break;
    case 'switch-device':
      S.tray = false;
      switchDevice(id);
      break;
    case 'rail':
      S.rail = !S.rail;
      render();
      break;
    case 'theme':
      S.prefs.theme = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
      writePrefs();
      render();
      break;
    case 'compact':
      S.compact = !S.compact;
      render();
      break;
    case 'close-main':
      if (S.prefs.close === '退出程序') {
        activate('quit');
        break;
      }
    case 'minimize':
      S.tray = true;
      render();
      break;
    case 'restore':
      S.tray = false;
      navigate('apps');
      break;
    case 'quit': {
      const finish = () => {
        S.session = [];
        S.transfers = [];
        S.assistant = false;
        S.tray = 'quit';
        render();
      };
      if (S.session.length || S.transfers.some((t) => t.status === '进行中'))
        confirmBox('退出 AndroFuse？', '打开的窗口将关闭，进行中的传输将停止。', '退出', finish, true);
      else finish();
      break;
    }
    case 'demo':
      demoMenu(el);
      break;
    case 'reset':
      reset(id === 'first');
      break;
    case 'interrupt':
      dropDevice(d, true);
      break;
    case 'network-fail':
      d.failed = true;
      navigate('apps');
      break;
    case 'deny':
      d.access.files = false;
      S.queue = false;
      navigate('files');
      break;
    case 'secure': {
      const w = session(S.front) || S.session.at(-1);
      w.record = false;
      w.secure = true;
      focusWin(w);
      break;
    }
    case 'tray-preview':
      S.tray = true;
      S.mini = true;
      render();
      break;
    case 'tray':
      trayMenu(anchor);
      break;
    case 'tray-devices':
      deviceMenu(anchor);
      break;
    case 'tray-networks':
      popup(
        anchor,
        S.prefs.networks
          .map((n, j) =>
            item('join', esc(n.label), n.on ? 'check' : '', `data-id="${j}"`, n.on ? '已加入' : '未加入'),
          )
          .join('') +
          sep +
          item('nav', '网络设置', 'settings', 'data-id="network"'),
      );
      break;
    case 'tray-vm':
      popup(
        anchor,
        item(
          'vm',
          S.vm === '未下载' ? '下载 Android' : S.vm === '运行中' ? '停止 Android' : '启动 Android',
          'power',
        ) + item('nav', '管理本机 Android', 'settings', 'data-id="advanced"'),
      );
      break;
    case 'tray-apps':
      popup(
        anchor,
        `<div class="menu-title">常用应用</div>${[...new Set([...d.fav, ...d.recent])]
          .slice(0, 8)
          .map(
            (id) =>
              `<button class="menu-item" data-act="launch" data-id="${id}">${appIcon(id, 20)}${nameOf(id)}</button>`,
          )
          .join('')}${sep}${item('nav', '全部应用', 'apps', 'data-id="apps"')}`,
      );
      break;
    case 'tray-windows':
      popup(
        anchor,
        S.session
          .map((w) => item('focus', winLabel(w), 'window', `data-id="${w.key}"`, esc(device(w.device).name)))
          .join('') +
          sep +
          item('close-all', '关闭全部窗口', 'close'),
      );
      break;
    case 'close-all':
      confirmBox('关闭全部窗口？', '手机上的应用状态由系统保留。', '关闭全部', () => {
        S.session = [];
        navigate('apps');
      });
      break;
    case 'quick-shot':
      toast('已模拟保存手机截图');
      break;
    case 'quick-off':
      d.screenOff = !d.screenOff;
      toast(d.screenOff ? '已模拟关闭手机屏幕' : '已模拟点亮手机屏幕');
      break;
    case 'cancel':
      dismiss();
      break;
    case 'confirm': {
      const fn = confirmFn;
      dismiss();
      fn?.();
      break;
    }
    case 'dismiss':
      toast('');
      break;
    case 'undo': {
      const fn = undo;
      toast('');
      fn?.();
      break;
    }
    case 'tab':
      S.tab = id;
      S.edit = false;
      render();
      break;
    case 'edit':
      S.edit = !S.edit;
      render();
      break;
    case 'clear-recent': {
      const old = d.recent;
      d.recent = [];
      render();
      writePrefs();
      toast('最近使用记录已清空', '撤销', () => {
        d.recent = old;
        render();
        writePrefs();
      });
      break;
    }
    case 'clear-search':
      S.query = '';
      render();
      $('#query')?.focus();
      break;
    case 'search-action':
      if (modes[id]) launch(id);
      else if (id === 'send') sendFiles();
      else if (id === 'clipboard') activate('new-clip');
      else if (id === 'continuity') activate('continuity');
      else if (id === 'add') pair();
      else if (id === 'theme') activate('theme');
      else activate('nav', id);
      break;
    case 'favorite': {
      const was = d.fav.includes(id);
      d.fav = was ? d.fav.filter((k) => k !== id) : [...d.fav, id];
      if (!S.query) S.tab = 'fav';
      render();
      writePrefs();
      toast(
        nameOf(id) + (was ? '已取消收藏' : '已添加到收藏'),
        was ? '撤销' : '',
        was
          ? () => {
              if (!d.fav.includes(id)) d.fav.push(id);
              render();
              writePrefs();
            }
          : null,
      );
      break;
    }
    case 'add-fav':
      pickFavorites();
      break;
    case 'pick-fav':
      el.setAttribute('aria-pressed', el.getAttribute('aria-pressed') !== 'true');
      break;
    case 'save-fav': {
      const picked = $$('.pick[aria-pressed=true]').map((x) => x.dataset.id);
      d.fav = [...d.fav.filter((x) => picked.includes(x)), ...picked.filter((x) => !d.fav.includes(x))];
      dismiss();
      S.edit = false;
      render();
      writePrefs();
      break;
    }
    case 'shortcut':
      toast(`已模拟创建${nameOf(id)}的桌面快捷方式`);
      break;
    case 'sort':
      popup(
        el,
        ['默认排序', '名称顺序', '最近使用']
          .map((v) => item('sort-by', v, S.prefs.sort === v ? 'check' : '', `data-id="${v}"`))
          .join(''),
        166,
      );
      break;
    case 'sort-by':
      S.prefs.sort = id;
      render();
      writePrefs();
      break;
    case 'layout':
      S.prefs.layout = S.prefs.layout === 'list' ? 'grid' : 'list';
      writePrefs();
      render();
      break;
    case 'refresh-apps':
      d.loading = true;
      d.failed = false;
      S.query = '';
      render();
      later(() => {
        d.loading = false;
        render();
        toast('应用已更新');
      }, 1100);
      break;
    case 'launch':
      launch(id);
      break;
    case 'launch-at':
      launch(id, el.dataset.place);
      break;
    default:
      if (!windowActions(a, id, el) && !deviceActions(a, id, el)) sharingActions(a, id, el);
  }
}
document.addEventListener('click', (e) => {
  if (e.target.classList.contains('scrim')) {
    if (!$('.dialog input,.dialog textarea') && modalKey !== 'busy') dismiss();
    return;
  }
  const el = e.target.closest('[data-act]');
  if (!el || el.disabled) return;
  const a = el.dataset.act;
  if (el.closest('.menu') || (popupAnchor && popupAnchor !== el)) closePopup();
  activate(a, el.dataset.id, el);
});
document.addEventListener('contextmenu', (e) => {
  const tile = e.target.closest('[data-app],.quick-btn'),
    win = e.target.closest('[data-window]'),
    side = e.target.closest('.side-session'),
    dev = e.target.closest('.device-link,.device-switch'),
    file = e.target.closest('[data-file]');
  const pos = { x: e.clientX, y: e.clientY };
  if (e.target.closest('.mini-toggle')) {
    hideMini();
    trayMenu(e.target.closest('.mini-toggle'));
  } else if (tile) appMenu(tile, tile.dataset.app || tile.dataset.id, pos);
  else if (file) activate('file-more', file.dataset.file, file);
  else if (win || side) {
    const w = session(win?.dataset.window || $('button', side).dataset.id);
    if (win && apps[w.id] && !e.target.closest('.win-head')) activate('back', w.key, win);
    else winMenu(win || side, w, pos);
  } else if (dev && device()) manage(dev, device(dev.dataset.id));
  else if (e.target.closest('.brand')) trayMenu($('.brand'));
  else return;
  e.preventDefault();
});
document.addEventListener('input', (e) => {
  const el = e.target;
  if (el.id === 'query') {
    S.query = el.value;
    focusIndex = -1;
    $('#library').innerHTML = library(device());
    $('#main').scrollTop = 0;
    const holder = el.parentElement;
    holder.querySelector('kbd,button')?.remove();
    holder.insertAdjacentHTML(
      'beforeend',
      S.query ? ib('clear-search', 'close', '清除搜索', '', 14) : '<kbd>Ctrl K</kbd>',
    );
  } else if (el.id === 'settings-query') {
    const q = el.value.trim().toLowerCase();
    let matches = 0;
    for (const b of $$('#subnav button')) {
      const template = document.createElement('template');
      template.innerHTML = settingsBody(b.dataset.id);
      const text = (b.textContent + template.content.textContent).toLowerCase();
      b.hidden = q && !text.includes(q);
      if (!b.hidden) matches++;
    }
    $('#settings-body').innerHTML = matches
      ? q
        ? $$('#subnav button:not([hidden])')
            .map((b) => `<h2>${b.textContent}</h2>` + settingsBody(b.dataset.id))
            .join('')
        : settingsBody(S.section)
      : empty('search', '没有匹配的设置', '请换个关键词。');
  } else if (el.dataset.draft) session(el.dataset.draft).draft = el.value;
});
document.addEventListener('change', (e) => {
  const el = e.target,
    id = el.dataset.id;
  if (el.dataset.change === 'select') {
    S.prefs[id] = el.value;
    if (['size', 'fps', 'codec'].includes(id)) S.prefs.quality = '自定义';
    if (id === 'lang') toast('语言偏好已保存，演示界面为简体中文');
    writePrefs();
    render();
  } else if (el.dataset.change === 'route') {
    device(id).routePref = el.value;
    writePrefs();
    toast('已更新桌面模式偏好');
  } else if (el.id === 'upload' && el.files.length) sendFiles(el.files);
  else if (el.closest('.check-file')) $('[data-act=send-selected]').disabled = !$('.check-file input:checked');
});
document.addEventListener('submit', (e) => {
  e.preventDefault();
  if (e.target.dataset.chat) activate('chat-send', e.target.dataset.chat, e.target);
});
function search() {
  if (!device()) return;
  hideMini();
  closePopup();
  if (S.page !== 'apps' || S.front || S.tray) {
    S.tray = false;
    navigate('apps');
  }
  $('#query')?.select();
  $('#query')?.focus();
}
document.addEventListener('keydown', (e) => {
  if (e.isComposing || e.keyCode === 229) return;
  const key = e.key,
    win = session(S.front);
  const typing = e.target.matches('input,textarea,select');
  if (key === 'Escape') {
    if ($('.menu')) {
      const anchor = popupAnchor;
      closePopup();
      anchor?.focus();
    } else if ($('.dialog')) dismiss();
    else if (S.mini || pendingClick) hideMini();
    else if (win?.max) {
      win.max = false;
      drawWindows();
    } else if (S.edit) {
      S.edit = false;
      render();
    } else if (S.query) activate('clear-search');
    else if (S.page === 'settings') navigate('apps');
    else if (win) leaveWin(win);
    e.preventDefault();
    return;
  }
  if ($('.dialog')) {
    if (key === 'Tab') {
      const nodes = $$(
        '.dialog button:not(:disabled),.dialog input:not([type=file]),.dialog textarea,.dialog select,.dialog summary',
      ).filter((x) => x.getClientRects().length);
      if (e.shiftKey && e.target === nodes[0]) {
        nodes.at(-1).focus();
        e.preventDefault();
      } else if (!e.shiftKey && e.target === nodes.at(-1)) {
        nodes[0]?.focus();
        e.preventDefault();
      }
    }
    if (key === 'Enter' && e.target.matches('input')) {
      e.preventDefault();
      $('.dialog footer .primary')?.click();
    }
    return;
  }
  if ($('.menu') && ['ArrowUp', 'ArrowDown'].includes(key)) {
    e.preventDefault();
    const buttons = $$('.menu button:enabled');
    const pos = buttons.indexOf(document.activeElement);
    buttons[(pos + (key === 'ArrowUp' ? -1 : 1) + buttons.length) % buttons.length]?.focus();
    return;
  }
  if (
    ((e.ctrlKey && key.toLowerCase() === 'k') || (key === '/' && !typing)) &&
    !e.target.closest('.surface input,.surface textarea')
  ) {
    e.preventDefault();
    search();
    return;
  }
  if (e.target.id === 'query' && S.query.trim() && ['ArrowDown', 'ArrowUp', 'Enter'].includes(key)) {
    e.preventDefault();
    const choices = $$('#library .tile-open:enabled,#library .menu-item:enabled');
    if (!choices.length) return;
    if (key === 'Enter') {
      choices[Math.max(0, focusIndex)]?.click();
      return;
    }
    focusIndex = (focusIndex + (key === 'ArrowUp' ? -1 : 1) + choices.length) % choices.length;
    choices.forEach((v, j) => v.classList.toggle('key-choice', j === focusIndex));
    choices[focusIndex].scrollIntoView({ block: 'nearest' });
    return;
  }
  if (typing) return;
  if (win && !win.min) {
    if (key === 'F11') {
      e.preventDefault();
      activate('max-win', win.key);
      return;
    }
    if ((win.id === 'calculator' || win.inner === 'calculator') && device(win.device).online && !win.secure) {
      const k = { '*': '×', '/': '÷', '-': '−', Backspace: '⌫', Enter: '=' }[key] || key;
      if (/^[\d+×÷−⌫=%.]$/.test(k)) {
        e.preventDefault();
        calculate(win, k);
      }
    }
  }
  if (key === 'F2' && device()) {
    e.preventDefault();
    activate('rename', S.active);
  }
});
let drag, dragApp;
document.addEventListener('pointerdown', (e) => {
  if (!e.target.closest('#mini,.mini-toggle') && (S.mini || pendingClick)) hideMini();
  if (!e.target.closest('.menu') && e.target.closest('[data-act]') !== popupAnchor) closePopup();
  const shell = e.target.closest('.session');
  if (!shell) return;
  const w = session(shell.dataset.window);
  S.front = w.key;
  w.z = ++S.z;
  shell.style.zIndex = w.z + (w.pinned ? 1000 : 0);
  $$('.session').forEach((x) => x.classList.toggle('focused', x === shell));
  $$('.side-session').forEach((x) => x.classList.toggle('current', +$('button', x).dataset.id === w.key));
  if (
    e.button ||
    w.place !== 'float' ||
    w.max ||
    e.target.closest('button') ||
    !e.target.closest('[data-move],[data-resize]')
  )
    return;
  drag = {
    w,
    shell,
    x: e.clientX,
    y: e.clientY,
    left: shell.offsetLeft,
    top: shell.offsetTop,
    width: shell.offsetWidth,
    height: shell.offsetHeight,
    resize: !!e.target.dataset.resize,
  };
  shell.setPointerCapture(e.pointerId);
  e.preventDefault();
});
document.addEventListener('pointermove', (e) => {
  if (!drag) return;
  const { shell, w, x, y, left, top, width, height, resize } = drag,
    host = $('#shell');
  if (resize) {
    w.width = Math.min(host.clientWidth - left - 4, Math.max(290, width + e.clientX - x));
    w.height = Math.min(host.clientHeight - top - 4, Math.max(288, height + e.clientY - y));
    shell.style.width = w.width + 'px';
    shell.style.height = w.height + 'px';
  } else {
    w.x = Math.min(host.clientWidth - width, Math.max(0, left + e.clientX - x));
    w.y = Math.min(host.clientHeight - height, Math.max(42, top + e.clientY - y));
    shell.style.left = w.x + 'px';
    shell.style.top = w.y + 'px';
  }
});
function endDrag() {
  if (!drag) return;
  const { w } = drag;
  S.bounds[w.id] = { x: w.x, y: w.y, width: w.width, height: w.height };
  drag = null;
  writePrefs();
}
document.addEventListener('pointerup', endDrag);
document.addEventListener('pointercancel', endDrag);
document.addEventListener('dblclick', (e) => {
  const h = e.target.closest('.win-head');
  if (h && !e.target.closest('button')) activate('max-win', h.dataset.move);
});
document.addEventListener('dragstart', (e) => {
  const k = e.target.closest('.tile[draggable]')?.dataset.app;
  if (k) {
    dragApp = k;
    e.dataTransfer.setData('text/plain', k);
  }
});
document.addEventListener('dragover', (e) => {
  if (dragApp) {
    e.preventDefault();
    const tile = e.target.closest('.favorites .tile');
    $$('.drop-target').forEach((n) => n.classList.remove('drop-target'));
    tile?.classList.add('drop-target');
  }
  if (e.dataTransfer.types.includes('Files')) {
    e.preventDefault();
    if (device() && !S.tray) {
      $('#dragmask').hidden = false;
      $('#dragmask').textContent = '松开发送到 ' + device().name + '（模拟）';
    }
  }
});
function clearDrag() {
  dragApp = null;
  $('#dragmask').hidden = true;
  $$('.drop-target').forEach((n) => n.classList.remove('drop-target'));
}
document.addEventListener('dragend', clearDrag);
document.addEventListener('dragleave', (e) => {
  if (!e.relatedTarget) $('#dragmask').hidden = true;
});
document.addEventListener('drop', (e) => {
  e.preventDefault();
  if (dragApp) {
    const dest = e.target.closest('.favorites .tile')?.dataset.app;
    if (dest && dest !== dragApp) {
      const fav = device().fav,
        j = fav.indexOf(dest);
      fav.splice(fav.indexOf(dragApp), 1);
      fav.splice(j, 0, dragApp);
      render();
      writePrefs();
    }
  } else if (e.dataTransfer.files.length && device() && !S.tray) sendFiles(e.dataTransfer.files);
  clearDrag();
});
window.addEventListener('resize', () => {
  closePopup();
  drawWindows();
});
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
  if (S.prefs.theme === 'system') render();
});
if (new URLSearchParams(location.search).get('start') === 'tray') {
  S.tray = true;
  S.mini = true;
}
render();
