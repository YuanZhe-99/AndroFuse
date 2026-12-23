// A session can move between its own simulated window and the dock without losing state.
function launch(id, where) {
  const d = device();
  if (requireAccess(d, 'control')) return;
  if (!id || (id === 'dex' && !d.samsung)) {
    toast('此设备不支持 Samsung DeX', '打开虚拟桌面', () => launch('virtual'));
    return;
  }
  if (!d.enhanced && d.route === '远程') {
    confirmBox('需要增强协同', '请在手机上确认启用远程画面与控制。', '启用', () => {
      d.enhanced = true;
      launch(id, where);
    });
    return;
  }
  dismiss();
  closePopup();
  S.tray = false;
  let w = running(id);
  const prev = [...S.session].filter((x) => x !== w && device(x.device)?.online).sort((a, b) => b.z - a.z)[0];
  if (!w) {
    const key = ++S.sequence,
      stored = S.prefs.fit && S.bounds[id];
    w = {
      key,
      id,
      device: d.id,
      place: (apps[id] ? S.prefs.appOpen : S.prefs.streamOpen) === '独立窗口' ? 'float' : 'main',
      min: false,
      loading: true,
      sound: S.prefs.sound,
      cam: S.prefs.cam,
      input: '鼠标',
      calc: '0',
      ...stored,
    };
    if (!stored) {
      const box = $('#shell');
      w.width = Math.min(box.clientWidth - 20, id === 'dex' || id === 'virtual' ? 920 : 410);
      w.height = Math.min(box.clientHeight - 65, 710);
      w.x = Math.max(8, Math.round((box.clientWidth - w.width) * 0.69 - 32 * (S.session.length % 4)));
      w.y = Math.max(50, Math.round((box.clientHeight - w.height) / 2) + 15);
    }
    S.session.push(w);
    later(() => {
      if (session(key)) {
        w.loading = false;
        drawWindows();
      }
    }, 480);
  }
  if (apps[id] && S.prefs.recent) {
    d.recent = [id, ...d.recent.filter((k) => k !== id)].slice(0, 8);
    writePrefs();
  }
  if (where === 'split' && prev && prev !== w) {
    split(w, prev);
    return;
  }
  if (where) w.place = where;
  S.query = '';
  S.edit = false;
  focusWin(w);
}
function focusWin(w) {
  if (!w) return;
  if (S.active !== w.device) {
    S.active = w.device;
    S.prefs.mic = false;
    S.query = '';
    S.edit = false;
    writePrefs();
  }
  S.tray = false;
  if (S.split?.includes(w.key) && S.page === 'work') {
    S.front = w.key;
    w.z = ++S.z;
    render();
    return;
  }
  S.split = null;
  S.front = w.key;
  w.min = false;
  w.z = ++S.z;
  if (w.place === 'main') {
    S.page = 'work';
    S.session.forEach((v) => (v.min = v !== w && !v.pinned));
  } else if (S.page === 'work' && !S.session.some((v) => !v.min && v.place === 'main')) S.page = 'apps';
  render();
}
function split(w, partner) {
  if (!partner || w === partner) return;
  S.front = w.key;
  S.page = 'work';
  S.split = [partner.key, w.key];
  S.session.forEach((v) => (v.min = !S.split.includes(v.key)));
  w.place = partner.place = 'main';
  w.max = partner.max = false;
  render();
}
function leaveWin(w, close = false) {
  if (!w) return;
  w.min = true;
  if (close) S.session = S.session.filter((v) => v !== w);
  if (S.split?.includes(w.key)) S.split = null;
  const active = S.session.filter((v) => !v.min).sort((a, b) => b.z - a.z)[0];
  S.front = active?.key || 0;
  if (S.page === 'work' && !S.session.some((v) => !v.min && v.place === 'main')) S.page = 'apps';
  render();
}
function drawWindows() {
  const root = $('#windows');
  if (S.tray) {
    root.replaceChildren();
    return;
  }
  const focused = document.activeElement,
    focusKey = focused?.matches('[data-draft]') ? focused.dataset.draft : null;
  const body = (w) => {
    const d = device(w.device);
    if (!d) return '';
    const isApp = !!apps[w.id],
      floating = w.place === 'float',
      attrs = `data-id="${w.key}"`,
      phone = w.id === 'mirror';
    const tool = (cmd, g, title, cls = '') => ib(cmd, g, title, attrs, 16, cls);
    let content;
    if (!d.online)
      content = `<div class="lost">${empty('disconnect', d.busy ? '正在重新连接…' : '手机连接已中断', d.busy ? '正在保留当前窗口。' : '检查手机网络后重试，窗口位置将保留。', btn(d.busy ? 'abort-connect' : 'reconnect', d.busy ? '取消' : '重新连接', '', 'primary', `data-id="${d.id}"`))}</div>`;
    else if (!d.access.control)
      content = empty(
        'shield',
        '画面权限已关闭',
        '在手机上重新授权后继续。',
        btn('permissions', '查看权限', '', '', `data-id="${d.id}"`),
      );
    else if (w.loading) content = `<div class="lost">${spin()}正在打开${nameOf(w.id)}…</div>`;
    else if (w.secure)
      content = empty(
        'lock',
        '此内容受到保护',
        '请在手机上查看。',
        btn('unprotect', '返回应用', '', '', attrs),
      );
    else content = isApp ? appSurface(w, d) : modeSurface(w, d);
    const sh = $('#shell'),
      width = Math.min(w.width, sh.clientWidth - 12),
      height = Math.min(w.height, sh.clientHeight - 52);
    const rect = `width:${width}px;height:${height}px;left:${Math.min(Math.max(6, w.x), sh.clientWidth - width - 6)}px;top:${Math.min(Math.max(44, w.y), sh.clientHeight - height - 6)}px;z-index:${w.z + (w.pinned ? 1000 : 0)}`;
    return `<section class="session ${floating ? 'float' : 'embedded'} ${S.front === w.key ? 'focused' : ''} ${w.max ? 'maximized' : ''}" data-window="${w.key}" aria-label="${winLabel(w)}窗口" style="${floating ? rect : ''}">
      <div class="win-head" data-move="${w.key}">${isApp || phone ? tool('back', 'back', '返回') : ''}${appIcon(w.id, 21)}<b>${winLabel(w)}</b><span class="on-device">${esc(d.name)}</span>${w.record ? '<b class="rec">录制中</b>' : ''}<div class="stretch"></div>
      ${phone ? tool('mirror-home', 'home', '主页', 'optional') + tool('mirror-recent', 'apps', '最近任务', 'optional') : ''}${w.id === 'camera' ? tool('flip', 'refresh', '切换摄像头') : ''}${!isApp ? tool('capture', 'camera', '截图', 'optional') : ''}${w.pinned ? tool('pin', 'pin', '取消置顶', 'accent') : ''}${tool('win-menu', 'more', '窗口菜单')}${!floating ? tool('detach', 'pop', '独立窗口', 'optional') : ''}${tool('min-win', 'minus', '最小化')}${tool('max-win', w.max ? 'restore' : 'maximize', w.max ? '还原窗口' : '最大化窗口')}${tool('end', 'close', '关闭' + winLabel(w), 'win-close')}</div>
      <div class="surface ${w.rotated ? 'rotated' : ''}">${content}</div>${floating && !w.max ? `<div class="grip" data-resize="${w.key}" title="拖动调整大小"></div>` : ''}</section>`;
  };
  const current = S.session.filter((w) => !w.min);
  root.innerHTML =
    `<div id="workspace" class="${S.split ? 'split-view' : ''}">${(S.split ? S.split.map(session) : current.filter((w) => w.place === 'main')).filter(Boolean).map(body).join('')}</div>` +
    current
      .filter((w) => w.place === 'float')
      .map(body)
      .join('');
  if (focusKey) {
    const draft = $(`[data-draft="${focusKey}"]`);
    draft?.focus();
    if (draft) draft.setSelectionRange(draft.value.length, draft.value.length);
  }
}
function appSurface(w, d) {
  const id = w.id,
    attrs = `data-id="${w.key}"`;
  if (id === 'calculator')
    return `<div class="calculator"><div class="calc-output"><small>${esc(w.expr || '')}</small><strong>${esc(w.calc)}</strong></div><div class="calc-keys">${['C', '⌫', '%', '÷', '7', '8', '9', '×', '4', '5', '6', '−', '1', '2', '3', '+', '±', '0', '.', '='].map((k) => `<button data-act="calc" ${attrs} data-value="${k}" class="${'÷×−+'.includes(k) ? 'operator' : k === '=' ? 'equals' : ''}">${k}</button>`).join('')}</div></div>`;
  if (id === 'wechat' || id === 'qq' || id === 'message')
    return `<div class="chat"><div class="chat-title">${id === 'wechat' ? '微信' : nameOf(id)} · 林小满</div><div class="chat-feed"><small>10:26</small><p>这周去哪里走走？</p><p class="mine">想去山里看日落。</p><div class="chat-image"></div><p>周六一起去湖边吗？我找到一条很不错的路线。</p>${d.messages.map((m) => `<p class="mine">${esc(m)}</p>`).join('')}</div><form data-chat="${w.key}"><input placeholder="输入演示消息" aria-label="输入演示消息" data-draft="${w.key}" value="${esc(w.draft)}">${btn('chat-send', '发送', '', 'primary', attrs)}</form></div>`;
  if (id === 'notes' || id === 'keep')
    return `<div class="notes"><div class="actions"><h2>笔记</h2><span class="stretch"></span>${ib('note-add', 'plus', '新建笔记', attrs)}</div><input data-draft="${w.key}" placeholder="输入笔记标题" value="${esc(w.draft)}">${d.notes.map((n, j) => `<article><strong>${esc(n)}</strong><small>${['今天', '昨天', '12 月 20 日'][j] || '12 月 19 日'}</small></article>`).join('')}</div>`;
  if (['netease', 'spotify', 'music', 'video'].includes(id))
    return `<div class="music-app"><strong>${nameOf(id)}</strong><div class="album"></div><h2>${w.track ? '夏夜来信' : '湖边的风'}</h2><small>旅行歌单 · 纯音乐</small><div class="time-track"><b class="${w.play ? 'playing' : ''}"></b></div><div class="actions">${ib('track', 'left', '上一首', attrs, 25)}${ib('play', w.play ? 'pause' : 'play', w.play ? '暂停' : '播放', attrs, 30)}${ib('track', 'right', '下一首', attrs, 25)}</div></div>`;
  if (['gallery', 'photos', 'cameraApp'].includes(id))
    return `<div class="gallery"><div class="actions"><h2>${nameOf(id)}</h2><span class="stretch"></span>${ib('gallery-save', 'download', '保存图片到电脑', attrs)}</div><div class="gallery-photo tone${w.photo || 0}"></div><div class="filmstrip">${[0, 1, 2, 3].map((k) => `<button class="tone${k}" data-act="photo" data-value="${k}" ${attrs} aria-label="照片 ${k + 1}"></button>`).join('')}</div></div>`;
  const headlines = {
    bilibili: ['沿着湖岸走到日落', '三分钟学会拍全景', '周末旅行纪录'],
    red: ['这条湖边小路太美了', '两天一夜轻装清单', '在山间过周末'],
    douyin: ['山间的日落', '城市慢游', '风景日记'],
    map: ['湖畔公园', '市图书馆', '中心广场'],
    alipay: ['账单', '出行', '生活缴费'],
    calendar: ['设计评审', '团队午餐', '周末骑行'],
    mail: ['本周拍摄计划', '周末行程', '会议提醒'],
    system: ['连接', '显示', '隐私与安全'],
    filesApp: ['最近文件', '下载', '图片'],
  }[id] || ['最近浏览', '我的收藏', '旅行日记'];
  return `<div class="sample-app">${appIcon(id, 49)}<h2>${nameOf(id)}</h2><small>应用内容演示</small>${w.detail ? `<div class="sample-art"></div><h3>${esc(w.detail)}</h3>${btn('back', '返回', 'back', '', attrs)}` : headlines.map((n, j) => `<button data-act="article" ${attrs} data-value="${n}"><span class="mini-art tone${j}"></span>${n}${i('right', 16)}</button>`).join('')}</div>`;
}
function modeSurface(w, d) {
  const attrs = `data-id="${w.key}"`,
    items = d.samsung
      ? ['wechat', 'gallery', 'cameraApp', 'notes', 'calendar', 'clockApp', 'calculator', 'browser']
      : ['chrome', 'mail', 'maps', 'photos', 'calendar', 'clockApp', 'calculator', 'system'];
  const shortcut = (id, label = true) =>
    `<button data-act="inside" ${attrs} data-value="${id}">${appIcon(id, 43)}${label ? `<span>${nameOf(id)}</span>` : ''}</button>`;
  if (w.id === 'camera')
    return `<div class="camera-view tone${w.cam === '前置' ? 1 : 0}"><span>${w.cam}摄像头 · 模拟预览</span><div class="shutter">${ib('capture', 'camera', '拍照', attrs, 25)}</div></div>`;
  if (w.id === 'mirror')
    return `<div class="mirror-view"><div class="phone-screen">${w.inner ? appSurface({ ...w, id: w.inner }, d) : `<div class="statusbar">10:32 <span>${i('wifi', 15)} ${i('battery', 17)}</span></div><div class="phone-time">10:32<small>12月23日　星期三</small></div><div class="mobile-apps">${(w.recents ? d.recent : items).map((x) => shortcut(x)).join('')}</div>`}<div class="phone-nav">${ib('mirror-recent', 'split', '任务切换', attrs)}${ib('mirror-home', 'dot', '回到桌面', attrs)}${ib('back', 'left', '手机返回', attrs)}</div></div>${d.screenOff ? '<span class="surface-tag">手机屏幕已关闭</span>' : ''}</div>`;
  return `<div class="desktop-view ${w.id === 'virtual' ? 'alt' : ''}"><div class="desktop-icons">${items
    .slice(0, 4)
    .map((k) => shortcut(k))
    .join(
      '',
    )}</div><span class="surface-tag">${w.id === 'dex' ? 'Samsung DeX' : 'Android 虚拟桌面'} · 模拟</span>${w.inner ? `<div class="inner-window"><header>${appIcon(w.inner, 22)}${nameOf(w.inner)}<span class="stretch"></span>${ib('mirror-home', 'close', '关闭桌面应用', attrs)}</header>${appSurface({ ...w, id: w.inner }, d)}</div>` : ''}<div class="desktop-taskbar">${ib('desktop-apps', 'apps', '应用菜单', attrs, 22)}${items
    .slice(0, 5)
    .map((k) => shortcut(k, false))
    .join(
      '',
    )}<span class="stretch"></span>${i('wifi', 15)} 10:32</div>${w.drawer ? `<div class="desktop-drawer">${items.map((k) => shortcut(k)).join('')}</div>` : ''}</div>`;
}
function winMenu(el, w, point) {
  const other = S.session.find((v) => v !== w && device(v.device)?.online);
  const target = device(w.device);
  const action = (cmd, t, g, extra = '', disabled = false) => {
    const local = ['detach', 'dock', 'pin', 'max-win', 'metrics'];
    const blocked = (!target.online || !target.access.control || w.secure) && !local.includes(cmd);
    return item(cmd, t, g, `data-id="${w.key}" ${disabled || blocked ? 'disabled' : ''}`, extra);
  };
  popup(
    el,
    action(
      w.place === 'main' ? 'detach' : 'dock',
      w.place === 'main' ? '移到独立窗口' : '移入主窗口',
      w.place === 'main' ? 'pop' : 'panel',
    ) +
      action('split', S.split ? '取消并排' : '与其他窗口并排', 'split', '', !other) +
      action('pin', w.pinned ? '取消置顶' : '窗口置顶', 'pin', '', w.place === 'main') +
      action('max-win', w.max ? '还原窗口' : '全屏', 'full', 'F11') +
      sep +
      action('capture', '截图', 'camera') +
      action('record', w.record ? '停止录制' : '录制视频', 'record') +
      action('sound', w.sound ? '静音' : '播放声音', w.sound ? 'mute' : 'volume') +
      (w.id !== 'camera'
        ? action('win-clip', '发送剪贴板', 'clip') +
          action('input-mode', w.input === '鼠标' ? '切换到触摸操作' : '切换到鼠标操作', 'hand')
        : '') +
      (w.id === 'mirror'
        ? action('mirror-home', '主页', 'home') +
          action('mirror-recent', '最近任务', 'apps') +
          action('rotate', '旋转画面', 'refresh') +
          action('panel-off', device(w.device).screenOff ? '点亮手机屏幕' : '关闭手机屏幕', 'power')
        : '') +
      sep +
      action('metrics', '画面与连接信息', 'info'),
    228,
    point,
  );
}
function metrics(w) {
  const d = device(w.device);
  const desktop = w.id === 'dex' || w.id === 'virtual';
  const limited = d.route === '远程' || S.prefs.fps === '30 fps';
  const size = desktop
    ? '1920 × 1080'
    : w.id === 'mirror'
      ? '1248 × 1972'
      : w.id === 'camera'
        ? '1280 × 720'
        : '608 × 1088';
  modal(
    '画面与连接信息',
    `<p>模拟读数 · ${nameOf(w.id)}</p>` +
      group(
        esc(d.name),
        row('连接', status(d)) +
          row(
            '当前画面',
            !d.online ? '连接中断' : w.secure ? '内容受保护' : `${size} · ${limited ? 26 : 47} fps`,
          ) +
          row('目标上限', (limited ? '30 fps' : '60 fps') + ' · 实际帧率随内容及链路变化') +
          row('视频码率', d.route === '远程' ? '1.0 Mbit/s · 中继' : '5.8 Mbit/s · 直连') +
          row('解码', (S.prefs.codec === 'H.265' ? 'H.265' : 'H.264') + ' · 硬件加速 · 1.7 ms') +
          row(
            '运行方式',
            w.id === 'dex'
              ? 'Samsung DeX · 原生桌面'
              : w.id === 'virtual'
                ? 'Android 虚拟桌面'
                : apps[w.id]
                  ? '独立应用窗口'
                  : nameOf(w.id),
          ),
      ),
    btn('cancel', '完成', '', 'primary'),
  );
}
function calculate(w, k) {
  const num = Number(w.calc);
  if (k === 'C') {
    w.calc = '0';
    w.op = '';
    w.expr = '';
    w.fresh = false;
  } else if (k === '⌫') {
    w.calc = w.calc.length < 2 ? '0' : w.calc.slice(0, -1);
    if (w.calc === '-') w.calc = '0';
  } else if (k === '±') w.calc = String(-num);
  else if (k === '%') w.calc = String(num / 100);
  else if ('÷×−+='.includes(k)) {
    if (w.op && !w.fresh) {
      const a = w.left;
      const x = { '+': a + num, '−': a - num, '×': a * num, '÷': a / num }[w.op];
      w.calc = Number.isFinite(x) ? String(+x.toPrecision(11)) : '错误';
    }
    w.expr = k === '=' ? '' : w.calc + ' ' + k;
    w.op = k === '=' ? '' : k;
    w.left = Number(w.calc);
    w.fresh = true;
  } else {
    if (w.fresh || w.calc === '错误') {
      w.calc = '0';
      w.fresh = false;
    }
    if (w.calc.length < 12 && !(k === '.' && w.calc.includes('.')))
      w.calc = w.calc === '0' && k !== '.' ? k : w.calc + k;
  }
  drawWindows();
}
function windowActions(a, id, el) {
  const w = session(id);
  if (!w) return false;
  const d = device(w.device);
  if (
    [
      'capture',
      'record',
      'panel-off',
      'flip',
      'win-clip',
      'gallery-save',
      'input-mode',
      'rotate',
      'mirror-home',
      'mirror-recent',
    ].includes(a) &&
    (!d.online || w.secure || !d.access.control)
  ) {
    toast(w.secure ? '此内容受到保护' : '此设备目前无法操作');
    return true;
  }
  switch (a) {
    case 'focus':
      focusWin(w);
      break;
    case 'end':
      leaveWin(w, true);
      break;
    case 'min-win':
      leaveWin(w);
      break;
    case 'max-win':
      w.max = !w.max;
      w.z = ++S.z;
      drawWindows();
      break;
    case 'detach':
    case 'dock':
      w.place = a === 'dock' ? 'main' : 'float';
      S.split = null;
      w.max = false;
      focusWin(w);
      break;
    case 'split':
      if (S.split) {
        S.split = null;
        focusWin(w);
        break;
      }
      modal(
        '选择并排窗口',
        S.session
          .filter((v) => v !== w)
          .map((v) =>
            item(
              'split-with',
              winLabel(v),
              'window',
              `data-id="${w.key}" data-other="${v.key}"`,
              esc(device(v.device).name),
            ),
          )
          .join(''),
        cancel(),
      );
      break;
    case 'split-with':
      dismiss();
      split(w, session(el.dataset.other));
      break;
    case 'pin':
      w.pinned = !w.pinned;
      drawWindows();
      break;
    case 'win-menu':
      winMenu(el, w);
      break;
    case 'metrics':
      metrics(w);
      break;
    case 'record':
      w.record = !w.record;
      drawWindows();
      toast(w.record ? '开始模拟录制' : '录制结束（模拟）');
      break;
    case 'sound':
      w.sound = !w.sound;
      toast(w.sound ? '已开启声音' : '已静音');
      break;
    case 'input-mode':
      w.input = w.input === '鼠标' ? '触摸' : '鼠标';
      toast('已切换到' + w.input + '操作');
      break;
    case 'capture':
    case 'gallery-save':
      toast('已模拟保存到电脑的图片文件夹');
      break;
    case 'win-clip':
      if (!requireAccess(d, 'clip')) {
        d.clips.unshift(['电脑', S.clipboard || '周末出行清单', '刚刚']);
        toast('已发送演示剪贴板内容');
      }
      break;
    case 'flip':
      w.cam = w.cam === '前置' ? '后置' : '前置';
      drawWindows();
      break;
    case 'back':
      if (w.detail) w.detail = '';
      else if (w.inner || w.recents || w.drawer) {
        w.inner = '';
        w.recents = w.drawer = false;
      } else toast('已在应用首页');
      drawWindows();
      break;
    case 'inside':
      w.inner = el.dataset.value;
      w.drawer = false;
      w.detail = '';
      drawWindows();
      break;
    case 'mirror-home':
    case 'mirror-recent':
      w.inner = '';
      w.detail = '';
      w.recents = a === 'mirror-recent';
      w.drawer = false;
      drawWindows();
      break;
    case 'desktop-apps':
      w.drawer = !w.drawer;
      drawWindows();
      break;
    case 'rotate':
      w.rotated = !w.rotated;
      drawWindows();
      break;
    case 'panel-off':
      d.screenOff = !d.screenOff;
      drawWindows();
      toast(d.screenOff ? '手机屏幕已关闭（模拟）' : '手机屏幕已点亮（模拟）');
      break;
    case 'unprotect':
      w.secure = false;
      drawWindows();
      break;
    case 'calc':
      calculate(w, el.dataset.value);
      break;
    case 'chat-send':
    case 'note-add': {
      const text = w.draft?.trim();
      if (!text) {
        $(`[data-draft="${w.key}"]`)?.focus();
        break;
      }
      if (a === 'chat-send') d.messages.push(text);
      else d.notes.unshift(text);
      w.draft = '';
      drawWindows();
      toast(a === 'chat-send' ? '模拟消息已添加' : '已添加演示笔记');
      break;
    }
    case 'track':
      w.track = !w.track;
      drawWindows();
      break;
    case 'play':
      w.play = !w.play;
      drawWindows();
      break;
    case 'article':
      w.detail = el.dataset.value;
      drawWindows();
      break;
    case 'photo':
      w.photo = el.dataset.value;
      drawWindows();
      break;
    default:
      return false;
  }
  return true;
}
