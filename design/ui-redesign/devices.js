// Device permissions and routes are local scenarios. No PIN, password or address is transmitted.
const permissionNames = {
  control: '画面与控制',
  stats: '设备状态',
  clip: '剪贴板',
  bell: '通知',
  files: '文件传输',
  continuity: '应用接力',
  guard: '异常退出后清理显示',
  media: '麦克风与摄像头',
  beacon: '无线连接辅助',
};
function devicesView() {
  const list = S.devices.filter((d) => !S.onlineOnly || d.online);
  return (
    pageHead('我的设备', btn('add-device', '添加设备', 'plus', 'primary')) +
    `<div class="section-head"><div class="tabs">${tab('online', 'all', '全部', !S.onlineOnly)}${tab('online', 'online', '在线', S.onlineOnly)}</div>${ib('scan', 'refresh', '刷新设备列表')}</div>` +
    `<div class="device-list">${
      list
        .map(
          (
            d,
          ) => `<section class="device-row"><button data-act="switch-device" data-id="${d.id}" class="device-link">${thumb(d)}${devText(d)}</button>
      <span class="device-meta">${d.online ? (d.access.stats ? `${i('battery', 18)} ${d.battery}%` : '') : `上次连接 · ${d.last}`}</span>
      <div class="actions">${btn(d.online ? 'details' : d.busy ? 'abort-connect' : 'reconnect', d.online ? '管理' : d.busy ? '取消' : '连接', '', '', `data-id="${d.id}"`)}${ib('manage', 'more', '更多操作 · ' + d.name, `data-id="${d.id}"`)}</div></section>`,
        )
        .join('') ||
      empty(
        'phone',
        '没有在线设备',
        '切换到全部设备可查看已保存的手机。',
        btn('online', '查看全部', '', '', 'data-id="all"'),
      )
    }</div>` +
    (S.nearby && S.prefs.discover
      ? group(
          '附近的设备',
          row('Pixel 10', '同一 Wi-Fi', btn('pair', '配对', '', '', 'data-id="wifi"'), 'phone'),
        )
      : '') +
    group(
      '连接方式',
      row(
        '远程连接',
        '通过已加入的网络使用手机',
        ib('nav', 'right', '打开远程连接设置', 'data-id="network"'),
        'globe',
      ) +
        row(
          '在本机运行 Android',
          S.vm,
          ib('nav', 'right', '打开本机 Android 设置', 'data-id="advanced"'),
          'screen',
        ),
    )
  );
}
function manage(el, d) {
  popup(
    el,
    [
      ['details', '设备详情', 'info'],
      ['rename', '重命名', 'edit'],
      ['auto', '自动重连', 'refresh'],
      ['repair', d.enhanced ? '修复增强协同' : '启用增强协同', 'link'],
      ['pair-wifi', '配对无线连接', 'wifi'],
      ['drop', d.online ? '断开连接' : '重新连接', d.online ? 'disconnect' : 'link'],
    ]
      .map(([k, t, g]) => item(k, t, g, `data-id="${d.id}"`, k === 'auto' && d.auto ? i('check', 15) : ''))
      .join('') +
      sep +
      item('forget', '忘记此设备', 'trash', `data-id="${d.id}"`, '', 'danger'),
    216,
  );
}
function details(d) {
  const id = `data-id="${d.id}"`;
  modal(
    '设备详情',
    `<div class="device-link">${thumb(d)}${devText(d)}${ib('rename', 'edit', '重命名', id)}</div>` +
      group(
        '连接',
        row(
          '连接方式',
          d.online
            ? d.route === '远程'
              ? '远程 · 中继 · 54 ms'
              : d.route === 'USB'
                ? S.prefs.handoff
                  ? 'USB · 拔线后自动尝试无线连接'
                  : 'USB · 拔线后断开'
                : '同一 Wi-Fi'
            : `上次连接 · ${d.last}`,
          btn(d.online ? 'drop' : 'reconnect', d.online ? '断开连接' : '重新连接', '', '', id),
        ) +
          row('自动重连', '设备上线时自动连接', toggle(d.id, '自动重连', d.auto, 'detail-auto')) +
          row(
            '增强协同',
            d.enhanced ? '已启用 · 远程使用应用与文件' : '安装手机端后可启用',
            btn('repair', d.enhanced ? '修复' : '启用', '', '', id),
          ) +
          (d.samsung
            ? row(
                '桌面模式偏好',
                '始终标明实际桌面类型',
                options(d.id, ['自动', 'Samsung DeX', '虚拟桌面'], d.routePref, 'route', '桌面模式偏好'),
              )
            : ''),
      ) +
      group(
        '此设备',
        row('系统', `${esc(d.original)} · Android ${d.id === 1 ? '17' : '16'}`) +
          row(
            '电量与温度',
            d.online && d.access.stats
              ? `${d.battery}% · 31°C · ${d.route === 'USB' ? '充电中' : '使用电池'}`
              : '暂不可用',
          ) +
          row('手机端权限', '需在手机上确认', ib('permissions', 'right', '查看手机端权限', id)) +
          row('手机端更新', 'AndroFuse 0.2.6', btn('check-phone', '检查更新', '', '', id)),
      ),
    btn('forget', '忘记此设备', '', 'ghost danger', id) + btn('cancel', '完成', '', 'primary'),
    'details',
  );
}
function permissions(d) {
  modal(
    '手机端授权',
    `<p>${esc(d.name)} · 以下操作模拟在手机端确认。关闭权限会立即限制相应功能。</p>${group(
      '允许这台电脑使用',
      Object.entries(permissionNames)
        .map(([k, v]) => row(v, '', toggle(k, v, d.access[k], 'permission', `data-device="${d.id}"`)))
        .join(''),
    )}${group('手机端', row('后台待机', '减少断线，可能增加耗电', toggle('standby', '后台待机', d.standby !== false, 'permission', `data-device="${d.id}"`)) + row('已配对的电脑', '工作电脑 · 当前设备', btn('forget', '移除', '', 'ghost danger', `data-id="${d.id}"`)))}`,
    btn('details', '设备详情', 'back', 'ghost', `data-id="${d.id}"`) + btn('cancel', '完成', '', 'primary'),
    'permissions',
  );
}
function pair(path = 'usb', err = '') {
  const tabs = [
    ['usb', '数据线'],
    ['wifi', 'Wi-Fi'],
    ['remote', '远程'],
    ['address', '地址'],
  ];
  const forms = {
    usb: `<div class="pair-step">${i('usb', 32)}<h3>用 USB 数据线连接手机</h3><p>解锁手机，在「允许 USB 调试」提示中选择允许。</p></div><details><summary>没有看到提示？</summary><p>确认数据线可以传输文件。在手机开发者选项中打开 USB 调试，再重新插入数据线。</p></details>`,
    wifi: `<p>电脑和手机连接同一 Wi-Fi。在手机的开发者选项中，打开「无线调试」并选择使用配对码配对。</p>${row('Pixel 10', '发现附近的手机', i('wifi'))}${field('pair-code', '六位配对码', '演示码 246810')}<small>演示时输入 246810，其他号码可预览错误状态。</small>`,
    remote: `<p>在手机上打开 AndroFuse，加入与电脑相同的网络。核对设备名称，再在手机上确认。</p>${S.prefs.networks.some((n) => n.on) ? row('Galaxy S26', esc(S.prefs.networks.find((n) => n.on).label) + ' · 可配对', i('globe')) : btn('nav', '前往远程连接', 'globe', '', 'data-id="network"')}`,
    address: `${field('address', '手机地址或设备名', '例如 phone.local')}<p>将自动查找可用的加密连接。</p><details><summary>指定端口及打开方式</summary>${field('port', '连接端口', '自动查找')}${row('连接后打开', '', options('after', ['应用', '手机镜像', 'Samsung DeX', '摄像头'], '应用', 'after', '连接后打开'))}</details>`,
  };
  modal(
    '添加设备',
    `<div class="seg">${tabs.map(([k, v]) => tab('pair', k, v, k === path)).join('')}</div>${forms[path]}<p class="error-msg" role="alert">${err}</p>`,
    cancel() +
      btn(
        'start-pair',
        { usb: '模拟手机已允许', wifi: '配对', remote: '请求配对', address: '连接' }[path],
        '',
        'primary',
        `data-id="${path}" ${path === 'remote' && !S.prefs.networks.some((n) => n.on) ? 'disabled' : ''}`,
      ),
    'pair',
  );
  if (path === 'wifi') {
    $('#pair-code').maxLength = 6;
    $('#pair-code').inputMode = 'numeric';
  }
}
function startPair(path) {
  if (path === 'wifi' && $('#pair-code').value !== '246810') {
    $('.error-msg').textContent = '配对码不正确，请核对手机上显示的六位数字。';
    $('#pair-code').select();
    return;
  }
  if (path === 'address') {
    const addr = $('#address').value.trim(),
      port = $('#port').value;
    if (!addr || /\s/.test(addr) || (port && (!/^\d+$/.test(port) || +port < 1024 || +port > 65535))) {
      $('.error-msg').textContent = '请填写有效地址。手动端口应介于 1024 和 65535 之间。';
      return;
    }
    if (addr === 'offline.local') {
      busy('正在查找设备', () => pair('address', '没有收到手机响应，请确认网络或手动指定端口。'));
      return;
    }
  }
  const d = makeDevice(
    S.devices.length ? S.next++ : 1,
    { usb: 'Galaxy Z Fold8', wifi: 'Pixel 10', remote: 'Galaxy S26', address: 'Galaxy A56' }[path],
    { usb: 'USB', wifi: 'Wi-Fi', remote: '远程', address: 'Wi-Fi' }[path],
    true,
    path !== 'wifi',
  );
  if (S.devices.some((x) => x.name === d.name)) d.name += ' · ' + d.id;
  const after = $('[data-change=after]')?.value;
  const finish = () => {
    dismiss();
    S.devices.push(d);
    S.active = d.id;
    S.prefs.mic = false;
    S.tab = 'fav';
    S.nearby = false;
    navigate('apps');
    writePrefs();
    toast(`已连接 ${d.name}`);
    if (after && after !== '应用') launch(Object.keys(modes).find((k) => modes[k] === after));
  };
  busy(
    '正在连接手机',
    () => {
      if (path === 'remote')
        confirmBox(
          '核对手机上的配对码',
          '在 ' + esc(d.name) + ' 上选择与此处一致的号码。<b class="code">428 615</b>仅在两端一致时允许。',
          '模拟手机已确认',
          finish,
        );
      else if (path === 'usb' && S.prefs.offer)
        modal(
          '手机已连接',
          `<p>现在可以打开应用和镜像。需要文件传输与跨网连接时，再安装手机端并授权。</p>${row('增强协同', '可稍后在设备详情中启用', toggle('enhance', '增强协同', false, 'pair-offer'))}`,
          btn('finish-usb', '进入应用', '', 'primary'),
          'connected',
        );
      else finish();
      if (modalKey === 'connected')
        confirmFn = () => {
          d.enhanced = $('[data-act=pair-offer]').getAttribute('aria-checked') === 'true';
          finish();
        };
    },
    '正在核对设备身份。',
  );
}
function dropDevice(d, unexpected = false) {
  dismiss();
  clearTimeout(d.timer);
  d.online = false;
  if (d === device()) S.prefs.mic = false;
  d.busy = false;
  d.error = unexpected;
  d.last = '刚刚';
  S.transfers.filter((t) => t.device === d.id && t.status === '进行中').forEach((t) => (t.status = '等待连接'));
  if (unexpected && d.auto) {
    reconnect(d, true);
    return;
  }
  render();
  toast(`${d.name} 已断开`, '重新连接', () => reconnect(d));
}
function reconnect(d, fail = false) {
  dismiss();
  if (d.route === '远程' && !S.prefs.networks.some((n) => n.on)) {
    toast('尚未加入可用网络。', '网络设置', () => {
      S.tray = false;
      hideMini();
      navigate('settings', 'network');
    });
    return;
  }
  clearTimeout(d.timer);
  d.busy = true;
  d.online = false;
  render();
  d.timer = later(
    () => {
      d.busy = false;
      d.online = !fail;
      d.error = fail;
      if (!fail)
        S.transfers
          .filter((t) => t.device === d.id && t.status === '等待连接')
          .forEach((t) => (t.status = '进行中'));
      render();
      toast(
        fail ? '自动重连失败，请检查手机网络。' : `${d.name} 已连接`,
        fail ? '重试' : '',
        fail ? () => reconnect(d) : null,
      );
      tickTransfers();
    },
    fail ? 2200 : 1100,
  );
}
function forget(d) {
  confirmBox(
    '忘记此设备？',
    `将关闭 ${esc(d.name)} 的窗口，移除这台电脑上的连接记录。手机文件不受影响。`,
    '忘记',
    () => {
      clearTimeout(d.timer);
      S.devices = S.devices.filter((x) => x !== d);
      S.session = S.session.filter((w) => w.device !== d.id);
      S.transfers = S.transfers.filter((t) => t.device !== d.id);
      if (d.id === S.active) S.active = S.devices[0]?.id;
      navigate('devices');
      writePrefs();
      toast('已移除设备', '撤销', () => {
        S.devices.push(d);
        S.active ??= d.id;
        writePrefs();
        render();
      });
    },
    true,
  );
}
function settingsView() {
  const section = S.section;
  return (
    pageHead('设置') +
    `<div class="settings-layout"><div class="settings-nav"><label class="search-box">${i('search', 16)}<input id="settings-query" type="search" placeholder="查找设置" aria-label="查找设置"></label><div id="subnav">${Object.entries(
      sections,
    )
      .map(
        ([k, v]) =>
          `<button class="nav ${section === k ? 'current' : ''}" data-act="nav" data-id="${k}">${i(sectionIcons[k], 17)}<span>${v}</span></button>`,
      )
      .join('')}</div></div><div id="settings-body">${settingsBody(section)}</div></div>`
  );
}
function settingsBody(section) {
  const p = S.prefs,
    d = device();
  const sw = (k, t, n = '', extra = '') => row(t, n, toggle(k, t, p[k], 'pref', extra));
  const choice = (k, t, values, n = '') => row(t, n, options(k, values, p[k], 'select', t));
  const pages = {
    general: () =>
      group(
        '外观',
        row(
          '主题',
          '',
          `<div class="seg">${[
            ['light', '浅色'],
            ['dark', '深色'],
            ['system', '跟随系统'],
          ]
            .map(([k, t]) => tab('set-theme', k, t, p.theme === k))
            .join('')}</div>`,
        ) + choice('lang', '语言', ['跟随系统', '简体中文', 'English']),
      ) +
      group(
        '启动与关闭',
        sw('login', '登录 Windows 时启动') +
          sw('tray', '登录时只显示托盘图标', '', p.login ? '' : 'disabled') +
          choice('close', '关闭主窗口时', ['最小化到托盘', '退出程序']),
      ) +
      group(
        '窗口',
        choice('appOpen', '手机应用打开位置', ['独立窗口', '主窗口']) +
          choice('streamOpen', '镜像和桌面打开位置', ['主窗口', '独立窗口']) +
          sw('fit', '记住独立窗口的位置和大小') +
          sw('recent', '显示最近使用的应用'),
      ),
    picture: () =>
      group(
        '画面',
        choice('quality', '画面质量', ['自动', '优先流畅', '优先清晰', '自定义'], '自动根据连接情况调整') +
          (p.quality === '自定义' ? qualityRows() : ''),
      ) +
      group(
        '音频与摄像头',
        sw('sound', '播放手机声音', '新窗口使用此偏好') +
          choice('cam', '默认摄像头', ['后置', '前置']) +
          sw(
            'mic',
            '将电脑麦克风传到手机',
            d?.access.media ? '仅本次连接' : '需要手机端授权',
            d?.access.media && d.online ? '' : 'disabled',
          ) +
          row('供其他电脑应用使用', '需要 Windows 11 虚拟摄像头组件', '<small>未安装</small>'),
      ),
    sharing: () =>
      group(
        '手机',
        row(
          '管理已连接和已保存的设备',
          '重命名、自动重连、忘记设备',
          ib('nav', 'right', '管理设备', 'data-id="devices"'),
        ) +
          sw('discover', '显示附近待配对的设备', '刷新设备时查找同一网络内的手机') +
          sw('handoff', '拔线后尝试无线接续') +
          sw('offer', '首次连接时介绍增强协同'),
      ) +
      group(
        '授权',
        d
          ? row(
              esc(d.name),
              `${Object.values(d.access).filter(Boolean).length} 项手机端权限已开启`,
              btn('permissions', '查看权限', '', '', `data-id="${d.id}"`),
            ) +
              row(
                '在电脑上继续手机应用',
                '需要前台应用接力权限',
                btn('continuity', '接力', 'forward', '', !d.online ? 'disabled' : ''),
              )
          : row('还没有连接手机', '', btn('add-device', '添加设备', 'plus')),
      ),
    network: () =>
      group(
        '我的网络',
        p.networks
          .map((n, j) =>
            row(
              esc(n.label),
              n.on ? '已连接 · ' + esc(n.name) : '未加入',
              `<div class="actions">${toggle(j, '加入' + n.label, n.on, 'join')}${ib('network-menu', 'more', '网络操作', `data-id="${j}"`)}</div>`,
              'globe',
            ),
          )
          .join('') +
          row(
            '添加网络',
            '最多保存 8 个网络',
            ib('network-edit', 'plus', '添加网络', p.networks.length >= 8 ? 'disabled' : ''),
          ) +
          choice('newnet', '新配对的手机加入', ['不加入', ...p.networks.map((n) => n.label)]),
      ) +
      group(
        '连接偏好',
        sw('p2p', '尽量直接连接', '无法直连时使用加密中继') +
          sw('latency', '优先低延迟路线') +
          sw('listen', '允许其他设备直接连接', p.listen ? '本机端口 38620' : '仅在受信任的网络中开启'),
      ) +
      row('网络引擎', '内置 EasyTier 2.7.1', ib('nav', 'right', '连接诊断', 'data-id="about"')),
    advanced: () =>
      group('高级画面设置', qualityRows()) +
      group(
        '本机 Android',
        row(
          'Android 16',
          S.vm,
          btn('vm', S.vm === '运行中' ? '停止' : S.vm === '未下载' ? '下载' : '启动', '', 'primary'),
          'screen',
        ) +
          (S.vm !== '未下载'
            ? row(
                '虚拟设备数据',
                '占用约 6.8 GB',
                btn('delete-vm', '删除', '', 'danger', S.vm === '运行中' ? 'disabled' : ''),
              )
            : ''),
      ) +
      group(
        '手动连接',
        row(
          '通过地址或端口连接',
          '仅用于自动发现失败时',
          ib('pair', 'right', '指定地址', 'data-id="address"'),
        ) +
          row(
            '重新配对无线连接',
            '已配对的手机优先使用增强协同',
            ib('pair', 'right', '无线配对', 'data-id="wifi"'),
          ),
      ),
    privacy: () =>
      group(
        '本地助手',
        row(
          '允许助手控制手机',
          S.assistant ? '仅限本机 · 最长 30 分钟' : '默认关闭，操作需要你的许可',
          toggle('assistant', '允许助手控制手机', S.assistant, 'assistant'),
        ) +
          (S.assistant
            ? row('无需每次询问', '仅对本次授权生效', btn('stop-assistant', '立即停止', 'power', 'danger')) +
              ['查看状态', '运行诊断', '打开应用']
                .map((t, j) => row(t, '', toggle(j, t, S.allowed?.includes(j), 'allow-tool')))
                .join('') +
              row('模拟一次请求', '其他操作需要单次批准', btn('request', '查看请求'))
            : '') +
          row('最近活动', S.audit.at(-1) || '暂无操作'),
      ) +
      group(
        '数据保护',
        row('日志隐藏设备标识与密钥', '始终开启', i('shield')) +
          row('加密连接', '无线配对与远程连接仅使用安全通道', i('lock')),
      ),
    about: () =>
      `<div class="about-mark"><img src="assets/mark.svg" alt=""><span class="stack"><b>AndroFuse</b><small>0.2.6 · GPL-3.0-only</small></span>${btn('source', '源代码', 'external')}</div>` +
      group(
        '更新',
        row(
          '检查更新',
          S.update || '仅安装经过签名验证的更新',
          S.upgradeAvailable ? btn('install-update', '安装更新', '', 'primary') : btn('update', '立即检查'),
        ) +
          sw('daily', '每天检查更新') +
          choice('install', '自动安装', ['从不', '空闲时', '每天凌晨 3 点']),
      ) +
      group(
        '诊断',
        row(
          '本机环境',
          S.diagnosis || 'Windows 11 · ARM64 · 硬件解码可用',
          btn('diagnose', '重新检查', 'refresh'),
        ) +
          row(
            '手机连接工具',
            S.tools === 'ready' ? '已就绪' : '下载中断',
            btn('install-tools', S.tools === 'ready' ? '重新下载' : '重试'),
          ) +
          row(
            '数据与日志',
            '导出前自动隐藏敏感信息',
            `<div class="actions">${ib('directory', 'folder', '数据目录')}${btn('logs', '保存日志')}</div>`,
          ),
      ) +
      `<details class="technical"><summary>技术详情</summary><p>核心 ABI v6 · Media Foundation · H.264 / HEVC 硬解<br>ADB 37 · EasyTier 2.7.1 · Miracast 已停用<br>设备显示组、连接路径和解码详情在运行窗口中查看。</p></details>`,
  };
  function qualityRows() {
    return (
      choice('size', '分辨率上限', ['跟随手机', '1080p', '720p']) +
      choice('fps', '帧率上限', ['60 fps', '30 fps'], '目标值，实际帧率随画面和网络变化') +
      choice('codec', '视频格式', ['自动', 'H.264', 'H.265'])
    );
  }
  return pages[section]();
}
function networkEdit(id) {
  const n = S.prefs.networks[id];
  modal(
    n ? '编辑网络' : '添加网络',
    field('net-label', '显示名称', '例如 家庭', n?.label) +
      field('net-name', '网络名称', '例如 studio', n?.name) +
      `<label class="field">服务器（每行一个）<textarea id="net-host" placeholder="演示地址，可留空">${esc(n?.server)}</textarea></label>` +
      field('net-pass', '网络密钥', n ? '留空保留原密钥' : '仅使用演示数据', '', 'password') +
      '<p>仅在受信任的设备间共享。演示不保存密钥。</p><small class="error-msg"></small>',
    cancel() + btn('save-net', '保存', '', 'primary', `data-id="${id ?? ''}"`),
    'network',
  );
}
function deviceActions(a, id, el) {
  const d = device(id) || device(),
    p = S.prefs;
  switch (a) {
    case 'add-device':
      pair();
      break;
    case 'online':
      S.onlineOnly = id === 'online';
      render();
      break;
    case 'scan':
      busy('正在查找附近的手机', () => {
        S.nearby = true;
        render();
      });
      break;
    case 'pair-wifi':
      pair('wifi');
      break;
    case 'pair':
      pair(id);
      break;
    case 'start-pair':
      startPair(id);
      break;
    case 'pair-offer':
      el.setAttribute('aria-checked', el.getAttribute('aria-checked') !== 'true');
      break;
    case 'finish-usb':
      confirmFn();
      break;
    case 'details':
      details(d);
      break;
    case 'manage':
      manage(el, d);
      break;
    case 'rename':
      modal(
        '重命名设备',
        field('alias', '仅在这台电脑上显示', d.original, d.name),
        cancel() + btn('save-name', '保存', '', 'primary', `data-id="${d.id}"`),
        'rename',
        'compact-dialog',
      );
      $('#alias').select();
      break;
    case 'save-name':
      d.name = $('#alias').value.trim().slice(0, 32) || d.original;
      dismiss();
      render();
      writePrefs();
      toast('已更新设备名称');
      break;
    case 'auto':
    case 'detail-auto':
      d.auto = !d.auto;
      writePrefs();
      if (a === 'detail-auto') details(d);
      else toast(d.auto ? '自动重连已开启' : '自动重连已关闭');
      break;
    case 'drop':
      d.online ? dropDevice(d) : reconnect(d);
      break;
    case 'reconnect':
      reconnect(d);
      break;
    case 'abort-connect':
      clearTimeout(d.timer);
      d.busy = false;
      render();
      toast('已停止连接');
      break;
    case 'forget':
      forget(d);
      break;
    case 'check-phone':
    case 'repair':
      busy(
        a === 'repair' ? '正在检查增强协同' : '正在检查手机端版本',
        () => {
          d.enhanced = true;
          render();
          toast(a === 'repair' ? '增强协同已就绪' : '手机端已是最新版本');
        },
        '请在手机上确认来自这台电脑的请求。',
      );
      break;
    case 'permissions':
      permissions(d);
      break;
    case 'permission': {
      const phone = device(el.dataset.device);
      if (id === 'standby') phone.standby = phone.standby === false;
      else phone.access[id] = !phone.access[id];
      if (!phone.access.media) p.mic = false;
      if (!phone.access.control)
        S.session.filter((w) => w.device === phone.id).forEach((w) => (w.record = false));
      render();
      permissions(phone);
      break;
    }
    case 'pref':
      p[id] = !p[id];
      if (!p.recent) S.tab = 'fav';
      render();
      writePrefs();
      break;
    case 'set-theme':
      p.theme = id;
      render();
      writePrefs();
      break;
    case 'assistant':
      if (S.assistant) deviceActions('stop-assistant');
      else
        confirmBox(
          '允许本地助手控制手机？',
          '仅在此电脑上生效，30 分钟后自动关闭。你可以随时从托盘停止。',
          '允许 30 分钟',
          () => {
            S.assistant = true;
            S.allowed = [];
            S.expire = later(() => deviceActions('stop-assistant'), 1800000);
            render();
          },
        );
      break;
    case 'allow-tool':
      S.allowed = S.allowed.includes(+id) ? S.allowed.filter((x) => x !== +id) : [...S.allowed, +id];
      render();
      break;
    case 'request':
      if (!device()?.online) {
        toast('请先连接手机');
        break;
      }
      if (S.allowed.includes(2)) {
        S.audit.push('已按授权打开计算器');
        launch('calculator');
        break;
      }
      modal(
        '允许打开计算器？',
        '<p>本机助手请求在当前手机上打开计算器。只允许这一次。</p>',
        btn('decision', '拒绝', '', '', 'data-id="deny"') +
          btn('decision', '允许一次', '', 'primary', 'data-id="yes"'),
        'decision',
      );
      break;
    case 'decision':
      dismiss();
      S.audit.push(id === 'yes' ? '允许一次 · 打开计算器' : '已拒绝 · 打开计算器');
      render();
      if (id === 'yes' && device()) launch('calculator');
      break;
    case 'stop-assistant':
      S.assistant = false;
      S.allowed = [];
      clearTimeout(S.expire);
      S.audit.push('已停止助手');
      render();
      toast('已停止助手');
      break;
    case 'network-edit':
      networkEdit(id);
      break;
    case 'network-menu':
      popup(
        el,
        item('net-details', '网络详情', 'info', `data-id="${id}"`) +
          item('network-edit', '编辑网络', 'edit', `data-id="${id}"`) +
          item('net-remove', '移除网络', 'trash', `data-id="${id}"`, '', 'danger'),
      );
      break;
    case 'net-details': {
      const net = p.networks[id];
      const peers = S.devices.filter((x) => x.route === '远程');
      modal(
        '网络详情',
        group(
          esc(net.label),
          row('网络名称', esc(net.name)) +
            row('状态', net.on ? '已连接 · 当前手机使用中继' : '未加入') +
            row('直连条件', net.on ? '受限 · 允许自动中继' : '等待连接'),
        ) +
          (net.on
            ? group(
                '网络中的设备',
                peers
                  .map((x) =>
                    row(
                      esc(x.name),
                      x.online ? '中继 · 54 ms' : '离线',
                      btn(
                        x.online ? 'switch-device' : 'reconnect',
                        x.online ? '打开' : '连接',
                        '',
                        '',
                        `data-id="${x.id}"`,
                      ),
                      'phone',
                    ),
                  )
                  .join('') || row('暂无设备', '新手机加入后显示在这里。'),
              )
            : '') +
          `<details class="technical"><summary>技术详情</summary><p>本机虚拟地址 192.0.2.17 · NAT 受限<br>${p.listen ? '监听端口 38620' : '未启用传入连接'} · 示例数据</p></details>`,
        btn('cancel', '完成', '', 'primary'),
      );
      break;
    }
    case 'net-remove':
      confirmBox(
        '移除网络？',
        '通过此网络连接的手机将断开。',
        '移除',
        () => {
          const [removed] = p.networks.splice(+id, 1);
          if (p.newnet === removed.label) p.newnet = '不加入';
          disconnectUnreachable();
          writePrefs();
          render();
        },
        true,
      );
      break;
    case 'join':
      p.networks[id].on = !p.networks[id].on;
      disconnectUnreachable();
      writePrefs();
      render();
      toast(p.networks[id].on ? '已加入网络' : '已离开网络');
      break;
    case 'save-net': {
      const name = $('#net-name').value.trim(),
        label = $('#net-label').value.trim() || name,
        secret = $('#net-pass').value;
      const servers = $('#net-host')
        .value.trim()
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean);
      if (servers.some((server) => !server.includes('://'))) {
        $('.error-msg').textContent = '每行填写一个带协议的服务器地址，例如 tcp://relay.example.org:11010。';
        break;
      }
      if (!name || (id === '' && !secret)) {
        $('.error-msg').textContent = '请填写网络名称和演示密钥。';
        break;
      }
      if (p.networks[id]?.label === p.newnet) p.newnet = label;
      p.networks[id === '' ? p.networks.length : id] = {
        name,
        label,
        server: servers.join('\n'),
        on: p.networks[id]?.on ?? false,
      };
      dismiss();
      render();
      writePrefs();
      toast(secret && Array.from(secret).length < 12 ? '已保存。建议使用至少 12 个字符的密钥。' : '已保存网络');
      break;
    }
    case 'vm': {
      const next = S.vm === '运行中' ? '已停止' : S.vm === '未下载' ? '已下载' : '运行中';
      busy(
        next === '已下载' ? '正在下载 Android' : next === '运行中' ? '正在启动 Android' : '正在停止 Android',
        () => {
          S.vm = next;
          render();
          toast(`Android ${next}`);
        },
        '这可能需要一点时间。',
        1800,
      );
      break;
    }
    case 'delete-vm':
      confirmBox(
        '删除本机 Android？',
        '本机虚拟设备上的应用和文件也会删除。',
        '删除',
        () => {
          S.vm = '未下载';
          render();
        },
        true,
      );
      break;
    case 'source':
      modal(
        '项目源代码',
        '<p>github.com/YuanZhe-99/AndroFuse</p><p>GPL-3.0-only · 原型不会访问外部网站。</p>',
        btn('cancel', '完成', '', 'primary'),
      );
      break;
    case 'install-update':
      confirmBox('预览安装更新？', '正式安装前需结束运行中的窗口。演示不会安装软件。', '模拟安装', () =>
        busy('正在验证更新', () => {
          S.upgradeAvailable = false;
          S.update = '已完成安装演示';
          render();
        }),
      );
      break;
    case 'update':
    case 'diagnose':
    case 'install-tools':
      busy(a === 'update' ? '正在检查更新' : a === 'diagnose' ? '正在检查本机环境' : '正在下载连接工具', () => {
        if (a === 'update') {
          S.update = '发现可用更新（演示）';
          S.upgradeAvailable = true;
        }
        if (a === 'diagnose') S.diagnosis = '检查完成 · 硬件解码与连接工具正常';
        if (a === 'install-tools') S.tools = 'ready';
        render();
        toast('已完成');
      });
      break;
    case 'directory':
    case 'logs':
      toast(a === 'logs' ? '已模拟导出脱敏日志' : '已模拟打开数据目录');
      break;
    case 'continuity':
      if (!requireAccess(d, 'continuity')) launch(d.samsung ? 'notes' : 'chrome');
      break;
    default:
      return false;
  }
  return true;
}

// A remote-only mock phone loses its route when the last joined network leaves.
function disconnectUnreachable() {
  if (S.prefs.networks.some((n) => n.on)) return;
  for (const d of S.devices.filter((x) => x.route === '远程' && (x.online || x.busy))) dropDevice(d);
}
