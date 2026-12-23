const folderNames = {
  root: '手机存储',
  inbox: '接收的文件',
  camera: '相机',
  downloads: '下载',
  docs: '文档',
  music: '音乐',
  images: '图片',
};
const sampleFiles = [
  ['camera', 'IMG_20261223_1018.jpg', '3.6 MB', '今天 10:18'],
  ['camera', 'IMG_20261222_1714.jpg', '4.2 MB', '昨天 17:14'],
  ['images', '湖畔日落.jpg', '5.3 MB', '今天 09:23'],
  ['docs', '旅行清单.pdf', '1.2 MB', '昨天 20:03'],
  ['docs', '评审资料.zip', '32.8 MB', '12 月 19 日'],
  ['downloads', '展览手册.pdf', '8.1 MB', '今天 09:53'],
  ['downloads', '路线图.png', '1.3 MB', '昨天 21:40'],
  ['music', '午后散步.flac', '24.2 MB', '12 月 18 日'],
  ['inbox', '周末计划.txt', '2 KB', '昨天 18:26'],
];
function requireAccess(d, key) {
  if (!d) return true;
  if (!d.online) {
    toast('手机已断开，重新连接后继续。', '重新连接', () => reconnect(d));
    return true;
  }
  if (!d.access[key]) {
    confirmBox(
      '需要手机授权',
      `在 ${esc(d.name)} 上允许「${permissionNames[key]}」后才能继续。`,
      '查看权限',
      () => permissions(d),
    );
    return true;
  }
  return false;
}
function barrier(d, key) {
  return !d.online
    ? connectionBanner(d)
    : !d.access[key]
      ? empty(
          'lock',
          '需要手机授权',
          `在手机端允许「${permissionNames[key]}」，随时可以撤销。`,
          btn('permissions', '查看手机端权限', 'shield', 'primary', `data-id="${d.id}"`),
        )
      : '';
}
function fileView(d) {
  const records = S.transfers.filter((t) => t.device === d.id);
  const tabs = `<div class="section-head"><div class="tabs">${tab('file-tab', 'browse', '浏览', !S.queue)}${tab('file-tab', 'queue', `传输记录${records.length ? ' · ' + records.length : ''}`, S.queue)}</div></div>`;
  const header =
    pageHead(
      '文件',
      btn('send-file', '发送文件', 'upload', 'primary', d.online && d.access.files ? '' : 'disabled'),
    ) + tabs;
  if (S.queue)
    return (
      header +
      connectionBanner(d) +
      `<div class="file-table">${records.map((t) => transferRow(t)).join('') || empty('transfer', '暂无传输记录', '发送和保存的文件将出现在这里。')}</div>`
    );
  const lock = barrier(d, 'files');
  if (lock) return header + lock;
  const folder = d.folder,
    rows = [...S.files.filter((f) => f[4] === d.id), ...sampleFiles];
  const folders =
    folder === 'root'
      ? Object.entries(folderNames)
          .slice(1)
          .map(
            ([k, v]) =>
              `<button data-act="folder" data-id="${k}" class="folder">${i('folder', 29, true)}<span class="stack"><strong>${v}</strong><small>${rows.filter((x) => x[0] === k).length} 项</small></span></button>`,
          )
          .join('')
      : '';
  return (
    header +
    `<div class="crumbs">${ib('folder', 'back', '返回上级文件夹', `data-id="root" ${folder === 'root' ? 'disabled' : ''}`)}${btn('folder', '手机存储', '', 'ghost', 'data-id="root"')}${folder === 'root' ? '' : i('right', 14) + `<b>${folderNames[folder]}</b>`}<span class="stretch"></span><small>可用 128.4 GB</small></div><div class="folders">${folders}</div>
  <div class="section-head"><h2>${folder === 'root' ? '最近文件' : folderNames[folder]}</h2>${ib('reload-files', 'refresh', '刷新文件')}</div>
  <div class="file-table">${
    rows
      .filter((x) => folder === 'root' || x[0] === folder)
      .slice(0, folder === 'root' ? 6 : 100)
      .map(
        (f) =>
          `<div class="file-row" data-file="${esc(f[1])}"><button class="file-name" data-act="preview-file" data-id="${esc(f[1])}">${i(fileGlyph(f[1]), 21)}<span>${esc(f[1])}</span></button><small>${esc(f[2])}</small><small>${esc(f[3])}</small>${ib('download-file', 'download', '保存到电脑', `data-id="${esc(f[1])}"`)}${ib('file-more', 'more', '文件操作', `data-id="${esc(f[1])}"`)}</div>`,
      )
      .join('') || empty('folder', '文件夹为空', '拖入文件即可发送到手机。')
  }</div><p class="drop-tip">${i('upload', 16)}也可以从电脑拖入文件，发送到手机</p>`
  );
}
function fileGlyph(name) {
  return /\.(png|jpe?g)$/i.test(name)
    ? 'image'
    : name.endsWith('.flac')
      ? 'music'
      : name.endsWith('.zip')
        ? 'archive'
        : 'file';
}
function filePreview(name) {
  const preview =
    fileGlyph(name) === 'image'
      ? '<div class="file-art"></div>'
      : `<div class="empty-icon">${i(fileGlyph(name), 30)}</div>`;
  modal(
    '文件预览',
    `${preview}<h3>${esc(name)}</h3><p>来自 ${esc(device().name)} · 示例预览</p>`,
    cancel() + btn('download-file', '保存到电脑', 'download', 'primary', `data-id="${esc(name)}"`),
    'preview',
  );
}
function sendFiles(files) {
  const d = device();
  if (requireAccess(d, 'files')) return;
  const projected = files?.length
    ? Array.from(files).map((f) => [f.name, `${Math.max(0.01, f.size / 1048576).toFixed(2)} MB`])
    : [
        ['设计稿.pdf', '4.2 MB'],
        ['山间小径.jpg', '3.1 MB'],
        ['会议纪要.docx', '186 KB'],
      ];
  S.staged = projected;
  modal(
    '发送文件',
    `<p>发送到 ${esc(d.name)} 的「接收的文件」。仅模拟传输，请勿选择敏感文件。</p>${projected.map(([n, s], j) => `<label class="check-file"><input type="checkbox" data-n="${j}" ${j === 0 || files ? 'checked' : ''}>${i(fileGlyph(n))}<span>${esc(n)}</span><small>${s}</small></label>`).join('')}<label class="drop-zone">${i('upload')}选择电脑上的文件或拖放到这里<input type="file" id="upload" multiple></label>`,
    cancel() + btn('send-selected', '开始发送', 'send', 'primary'),
    'send',
  );
}
function queueTransfer(name, size, send) {
  const d = device();
  S.transfers.unshift({ key: ++S.sequence, name, size, device: d.id, pct: 0, status: '进行中', send });
  tickTransfers();
}
function transferRow(t) {
  const pending = t.status === '进行中',
    done = t.status === '已完成',
    attrs = `data-id="${t.key}"`;
  return `<div class="transfer-row" data-task="${t.key}">${i(t.send ? 'upload' : 'download', 20)}<div class="stack"><strong>${esc(t.name)}</strong><small>${t.send ? '电脑 → 手机' : '手机 → 电脑'} · ${t.size} · ${t.status}</small>${pending ? progress('传输进度', t.pct) : ''}</div>${done ? i('check', 18) : pending ? ib('transfer-pause', 'pause', '暂停传输', attrs) + ib('transfer-cancel', 'close', '取消传输', attrs) : btn('transfer-retry', t.status === '已暂停' ? '继续' : '重试', 'play', '', attrs)}</div>`;
}
function tickTransfers() {
  clearInterval(transferTimer);
  if (!S.transfers.some((t) => t.status === '进行中')) return;
  transferTimer = setInterval(() => {
    for (const t of S.transfers.filter((t) => t.status === '进行中')) {
      if (!device(t.device)?.access.files) t.status = '已暂停';
      else if (!device(t.device)?.online) t.status = '等待连接';
      else if ((t.pct = Math.min(100, t.pct + 4)) === 100) {
        t.status = '已完成';
        if (t.send) S.files.unshift(['inbox', t.name, t.size, '刚刚', t.device]);
        toast(`${t.name} 已${t.send ? '发送到手机' : '保存到电脑'}（模拟）`);
      }
      const r = $(`[data-task="${t.key}"]`);
      if (r && t.status === '进行中') {
        $('.progress-label small', r).textContent = `${t.pct}%`;
        $('.progress b', r).style.width = `${t.pct}%`;
      } else if (r) r.outerHTML = transferRow(t);
    }
    if (S.mini && $('.mini-transfer')) {
      const record = S.transfers.find((t) => t.key === +$('.mini-transfer').dataset.taskId);
      if (record?.status === '进行中') {
        $('.mini-transfer .progress-label small').textContent = `${record.pct}%`;
        $('.mini-transfer .progress b').style.width = `${record.pct}%`;
      } else drawMini();
    }
    if (!S.transfers.some((t) => t.status === '进行中')) {
      clearInterval(transferTimer);
      if (!modalKey && S.page === 'files') render();
      else $('.nav[data-id=files] .spinner')?.remove();
    }
  }, 215);
}
function clipboardView(d) {
  return (
    pageHead(
      '剪贴板',
      btn('new-clip', '发送文本', 'send', 'primary', d.online && d.access.clip ? '' : 'disabled'),
    ) +
    (barrier(d, 'clip') ||
      `<div class="section-head"><h2>最近复制</h2>${btn('clear-clips', '清空记录', '', 'ghost small')}</div><div class="feed">${d.clips.map(([from, text, time], j) => `<div class="feed-line"><div class="feed-icon">${i(from === '手机' ? 'phone' : 'screen', 21)}</div><div class="stack"><small>${from} · ${time}</small><p>${esc(text)}</p></div>${ib('copy-clip', 'copy', '复制文本', `data-id="${j}"`)}${ib('push-clip', 'send', '发送到手机', `data-id="${j}"`)}</div>`).join('') || empty('clip', '剪贴板为空', '已授权设备间复制的文本会出现在这里。')}</div>`)
  );
}
function notifications(d) {
  return (
    pageHead('通知', btn('read-all', '全部标为已读', 'check', '', count(d) && d.online ? '' : 'disabled')) +
    (barrier(d, 'bell') ||
      `<div class="section-head"><div class="tabs">${tab('unread', 'all', '全部', !S.unread)}${tab('unread', 'unread', '未读', S.unread)}</div>${btn('clear-notices', '清空', '', 'ghost small')}</div><div class="feed">${d.notices.map(([app, title, content, time, read], j) => (S.unread && read ? '' : `<article class="feed-line ${read ? 'read' : ''}">${appIcon(app, 38)}<div class="stack"><small>${nameOf(app)} · ${time}</small><strong>${esc(title)}</strong><p>${esc(content)}</p><div class="actions">${app === 'wechat' ? btn('reply', '回复', 'reply', 'ghost accent', `data-id="${j}"`) : ''}${btn('open-notice', '打开应用', 'external', 'ghost', `data-id="${j}"`)}</div></div>${ib('remove-notice', 'close', '移除此通知', `data-id="${j}"`, 15)}</article>`)).join('') || empty('bell', '没有新通知', '有新消息时会显示在这里。')}</div>`)
  );
}
function sharingActions(a, id, el) {
  const d = device();
  switch (a) {
    case 'file-tab':
      S.queue = id === 'queue';
      render();
      break;
    case 'folder':
      d.folder = id;
      S.queue = false;
      navigate('files');
      break;
    case 'preview-file':
      filePreview(id);
      break;
    case 'file-more':
      popup(
        el,
        item('preview-file', '预览', 'file', `data-id="${esc(id)}"`) +
          item('download-file', '保存到电脑', 'download', `data-id="${esc(id)}"`),
      );
      break;
    case 'reload-files':
      busy('正在刷新文件', () => {
        render();
        toast('文件列表已更新');
      });
      break;
    case 'send-file':
      sendFiles();
      break;
    case 'send-selected': {
      const ids = $$('.check-file input:checked');
      if (!ids.length) {
        toast('请先选择文件');
        return true;
      }
      if (requireAccess(d, 'files')) return true;
      for (const box of ids) queueTransfer(...S.staged[box.dataset.n], true);
      S.queue = true;
      navigate('files');
      break;
    }
    case 'download-file':
      if (requireAccess(d, 'files')) break;
      queueTransfer(id, [...S.files, ...sampleFiles].find((x) => x[1] === id)?.[2] || '2 MB', false);
      S.queue = true;
      navigate('files');
      break;
    case 'transfer-pause':
    case 'transfer-cancel':
    case 'transfer-retry': {
      const t = S.transfers.find((t) => t.key === +id);
      if (a === 'transfer-retry' && requireAccess(d, 'files')) break;
      t.status = a === 'transfer-pause' ? '已暂停' : a === 'transfer-cancel' ? '已取消' : '进行中';
      if (a === 'transfer-cancel') t.pct = 0;
      render();
      tickTransfers();
      break;
    }
    case 'unread':
      S.unread = id === 'unread';
      render();
      break;
    case 'read-all':
      d.notices.forEach((n) => (n[4] = true));
      render();
      toast('已全部标为已读');
      break;
    case 'remove-notice': {
      const [notice] = d.notices.splice(+id, 1);
      render();
      toast('已移除通知', '撤销', () => {
        d.notices.splice(+id, 0, notice);
        render();
      });
      break;
    }
    case 'clear-clips':
    case 'clear-notices': {
      const k = a === 'clear-clips' ? 'clips' : 'notices';
      const old = d[k];
      d[k] = [];
      render();
      toast('已清空记录', '撤销', () => {
        d[k] = old;
        render();
      });
      break;
    }
    case 'open-notice':
      d.notices[id][4] = true;
      launch(d.notices[id][0]);
      break;
    case 'reply':
    case 'new-clip': {
      if (requireAccess(d, a === 'reply' ? 'bell' : 'clip')) break;
      modal(
        a === 'reply' ? '回复 ' + esc(d.notices[id][1]) : '发送到手机',
        `<p>${a === 'reply' ? '仅演示回复，不会发送真实消息。' : '请使用示例文本，原型不会读取系统剪贴板。'}</p><textarea id="compose" autofocus maxlength="500" placeholder="输入文本">${a === 'reply' ? '' : '周末 10 点，湖畔公园见'}</textarea>`,
        cancel() +
          btn(
            'submit-text',
            a === 'reply' ? '模拟回复' : '发送文本',
            'send',
            'primary',
            `data-id="${id ?? ''}"`,
          ),
        a,
      );
      break;
    }
    case 'submit-text': {
      const value = $('#compose').value.trim();
      if (!value) {
        $('#compose').focus();
        break;
      }
      if (modalKey === 'reply') {
        d.notices[id][4] = true;
        d.notices[id][2] = '你回复了 ' + value;
        d.messages.push(value);
      } else d.clips.unshift(['电脑', value, '刚刚']);
      dismiss();
      render();
      toast('已模拟发送到手机');
      break;
    }
    case 'copy-clip':
      toast('已复制到演示剪贴板');
      S.clipboard = d.clips[id][1];
      break;
    case 'push-clip':
      d.clips.unshift(['电脑', d.clips[id][1], '刚刚']);
      render();
      toast('已发送到手机剪贴板（模拟）');
      break;
    default:
      return false;
  }
  return true;
}
