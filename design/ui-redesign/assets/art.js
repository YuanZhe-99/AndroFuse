// Small, inline vector drawings. CurrentColor is reserved for desktop controls.
const glyphs = {
  apps: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
  folder: 'M3 6a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM3 10h18',
  clip: 'M9 5H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-3M9 3h6v4H9zM8 12h8m-8 4h5',
  bell: 'M18.5 9a6.5 6.5 0 0 0-13 0c0 5-2.5 5-2.5 8h18c0-3-2.5-3-2.5-8M10 20a2.4 2.4 0 0 0 4 0',
  settings:
    'M10 2.5h4l.7 2.4 1.9.9 2.4-1 2.3 3.6-1.8 2v3.1l1.8 2-2.3 3.7-2.5-.9-1.8.9-.7 2.3h-4l-.7-2.3-1.8-.9-2.5.9-2.3-3.7 1.8-2v-3.1l-1.8-2L5 4.8l2.4 1 1.9-.9ZM15.5 12a3.5 3.5 0 1 0-7 0 3.5 3.5 0 0 0 7 0',
  devices: 'M11 17H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h13a2 2 0 0 1 2 2v1M6 20h5m-2-3v3M14 9h8v12h-8zm4 9.5h.1',
  phone: 'M7 2h10a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2m4 17h2',
  screen: 'M4 4h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2M12 18v3m-4 0h8',
  camera:
    'M4 7h3l2-3h6l2 3h3a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V9a2 2 0 0 1 2-2M16 13a4 4 0 1 0-8 0 4 4 0 0 0 8 0',
  panel: 'M5 3.5h14a2 2 0 0 1 2 2v13a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2m4 0v17',
  search: 'M18 10.5a7.5 7.5 0 1 0-15 0 7.5 7.5 0 0 0 15 0M16 16l5.5 5.5',
  clock: 'M21.5 12a9.5 9.5 0 1 0-19 0 9.5 9.5 0 0 0 19 0M12 6v6l4 2',
  star: 'm12 2 3 6.5 7 .9-5.1 5 1.3 7-6.2-3.3-6.2 3.3 1.3-7-5.1-5 7-.9z',
  edit: 'm15 5 4 4m-15 7-1 5 5-1L21 7a1.5 1.5 0 0 0 0-2l-2-2a1.5 1.5 0 0 0-2 0z',
  sort: 'M3 6h13M3 11h9m-9 5h6m8-7v12m-4-4 4 4 4-4',
  list: 'M4 5h.5M4 12h.5M4 19h.5M9 5h12M9 12h12M9 19h12',
  more: 'M4.5 12h.1m7.4 0h.1m7.4 0h.1',
  down: 'm6.5 9 5.5 5.5L17.5 9',
  right: 'm9 6 6 6-6 6',
  left: 'm15 6-6 6 6 6',
  back: 'M20 12H4m7-7-7 7 7 7',
  forward: 'M4 12h16m-7-7 7 7-7 7',
  plus: 'M12 4v16M4 12h16',
  minus: 'M4 12h16',
  close: 'M5 5l14 14M19 5 5 19',
  maximize: 'M4 4h16v16H4z',
  restore: 'M4 8h12v12H4zM8 8V4h12v12h-4',
  external: 'M7 17 18 6M8 6h10v10',
  check: 'm4 12 5 5L20 6',
  refresh: 'M20 10a8 8 0 0 0-14-3L3 10m0-6v6h6m-5 4a8 8 0 0 0 14 3l3-3m0 6v-6h-6',
  wifi: 'M2 8a16 16 0 0 1 20 0M5 12a11 11 0 0 1 14 0M8.5 16a6 6 0 0 1 7 0M12 19h.01',
  battery: 'M3 6h15a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2m20 4v4M4 9h12v6H4Z',
  usb: 'M12 18V3l-2.5 3m2.5-3 2.5 3M12 14l5-3V8h2v2h-2M12 17l-6-4v-3m1.5-1.5a1.5 1.5 0 1 0-3 0 1.5 1.5 0 1 0 3 0M14 20a2 2 0 1 0-4 0 2 2 0 1 0 4 0',
  globe: 'M22 12A10 10 0 1 0 2 12a10 10 0 1 0 20 0M2 12h20M12 2c-6 6-6 14 0 20 6-6 6-14 0-20',
  moon: 'M21 14.2A9.5 9.5 0 0 1 9.8 3a9.4 9.4 0 1 0 11.2 11.2Z',
  sun: 'M17 12a5 5 0 1 0-10 0 5 5 0 1 0 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19m0-14-1.5 1.5m-11 11L5 19',
  window: 'M3 5h18v14H3zM3 9h18M6 7h.1',
  pop: 'M13 4h7v7m0-7-9 9m9 1v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1h5',
  split: 'M3 4h18v16H3zM12 4v16',
  full: 'M3 9V3h6M15 3h6v6m0 6v6h-6M9 21H3v-6',
  copy: 'M9 8h11v13H9zM15 8V3H4v13h5',
  send: 'M21 3 3 10l7.5 3.5L14 21zM10.5 13.5 21 3',
  upload: 'M12 16V3m-5 5 5-5 5 5M4 15v5h16v-5',
  download: 'M12 3v13m-5-5 5 5 5-5M4 16v5h16v-5',
  transfer: 'M3 8h17l-5-5M21 16H4l5 5',
  file: 'M5 2h9l5 5v15H5zM14 2v6h5M8 13h8m-8 4h5',
  shield: 'M12 2 3.5 5v6q0 6 8.5 11 8.5-5 8.5-11V5zM8 12l3 3 5-6',
  trash: 'M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7',
  cloud: 'M6 18a4.5 4.5 0 1 1 .4-9A6.5 6.5 0 0 1 19 10a4 4 0 0 1-.5 8z',
  info: 'M22 12a10 10 0 1 0-20 0 10 10 0 0 0 20 0M12 11v6m0-10h.01',
  warn: 'M12 3 1.5 21h21zM12 9v5m0 3h.01',
  volume: 'M3 9h4l5-4v14l-5-4H3zM16 9q3 3 0 6m3-9q6 6 0 12',
  mute: 'M3 9h4l5-4v14l-5-4H3zM16 9l6 6m0-6-6 6',
  home: 'M3 11l9-8 9 8v10h-6v-7H9v7H3z',
  pin: 'm9 4 11 11m-9-9-4 5-4 1 9 9 1-4 5-4m-10 3-6 6',
  play: 'm7 4 13 8-13 8z',
  pause: 'M8 5v14m8-14v14',
  record: 'M21 12a9 9 0 1 0-18 0 9 9 0 0 0 18 0M15 12a3 3 0 1 0-6 0 3 3 0 1 0 6 0',
  lock: 'M5 10h14v11H5zM8 10V7a4 4 0 1 1 8 0v3m-4 4v3',
  power: 'M12 2v10M6.5 5a9 9 0 1 0 11 0',
  sliders: 'M3 7h5m4 0h9M3 17h9m4 0h5M12 7a2 2 0 1 0-4 0 2 2 0 1 0 4 0M16 17a2 2 0 1 0-4 0 2 2 0 1 0 4 0',
  tray: 'M2 13 6 5h12l4 8v6H2zM2 13h6l2 3h4l2-3h6',
  image: 'M3 4h18v16H3zM3 17l5-6 3 3 3-2 7 6M17 8a1.5 1.5 0 1 0-3 0 1.5 1.5 0 1 0 3 0',
  music: 'M9 18V5l11-2v13M9 18a3 3 0 1 0-6 0 3 3 0 1 0 6 0m11-2a3 3 0 1 0-6 0 3 3 0 1 0 6 0M9 9l11-2',
  keyboard: 'M2 5h20v14H2zM5 9h.5M9 9h.5M13 9h.5M17 9h.5M5 12h.5M9 12h.5M13 12h.5M17 12h.5M8 15h8',
  link: 'm10 14 4-4m-6 1-2 2a4 4 0 0 0 5 6l3-3m2-3 2-2a4 4 0 0 0-5-6l-3 3',
  disconnect: 'm4 4 16 16M9 6l2-2a5 5 0 0 1 7 7l-1 1M6 12l-1 1a5 5 0 0 0 7 7l2-2',
  mic: 'M15 6a3 3 0 0 0-6 0v6a3 3 0 0 0 6 0zM5 10v2a7 7 0 0 0 14 0v-2m-7 9v3',
  reply: 'M9 6 3 12l6 6v-4q9-1 12 5 0-10-12-10z',
  spark: 'M10 3q0 9 9 9-9 0-9 9 0-9-9-9 9 0 9-9M19 2v6m-3-3h6',
  hand: 'M6 13V6a1.5 1.5 0 0 1 3 0v5-7a1.5 1.5 0 0 1 3 0v7-6a1.5 1.5 0 0 1 3 0v6-4a1.5 1.5 0 0 1 3 0v8a6 6 0 0 1-11 4l-4-5q-1-4 3-1z',
  archive: 'M3 4h18v4H3zM5 8v12h14V8M10 12h4',
  dot: 'M20 12a8 8 0 1 0-16 0 8 8 0 1 0 16 0',
  scan: 'M8 3H3v5m0 8v5h5m8 0h5v-5m0-8V3h-5M3 12h18',
  drag: 'M8 5h.1M8 12h.1M8 19h.1M16 5h.1M16 12h.1M16 19h.1',
};
function icon(name, size = 19, filled = false) {
  return `<svg class="i i-${name}" width="${size}" height="${size}" viewBox="0 0 24 24" fill="${filled ? 'currentColor' : 'none'}" stroke="currentColor" stroke-width="${['more', 'drag'].includes(name) ? 3.4 : 1.75}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${glyphs[name] || glyphs.apps}"/></svg>`;
}

// Four original spot illustrations keep launch targets distinct without explanatory text.
function shortcutArt(id) {
  const screens = {
    mirror: `<rect x="23" y="12" width="39" height="30" rx="5" fill="#168579"/><rect x="26" y="15" width="33" height="24" rx="2.5" fill="#95e5cb"/><path fill="#4fbea1" d="M27 37 58 17v21H28z"/><path d="M43 42v5m-8 1h16" stroke="#22786e" stroke-width="3.6" stroke-linecap="round"/><rect x="6" y="5" width="27" height="47" rx="6" fill="#075751"/><rect x="9" y="8" width="21" height="41" rx="3.5" fill="#57d7ad"/><path d="M9 35q15-5 21-22V9q-1-1-3-1H12q-3 0-3 3z" fill="#bdf8dc"/><path d="M16 45h7" stroke="white" stroke-width="2" stroke-linecap="round"/>`,
    dex: `<path d="M27 41h14l2 8H25z" fill="#456ba7"/><rect x="20" y="48" width="28" height="3" rx="1.5" fill="#2b568f"/><rect x="3" y="7" width="62" height="36" rx="5" fill="#204782"/><rect x="6" y="10" width="56" height="30" rx="2.5" fill="#86c7ff"/><path d="M6 29q32 3 42-19h11q3 0 3 3v24q0 3-3 3H9q-3 0-3-3z" fill="#438bfa"/><path fill="#2863ce" d="M11 40q20-4 32-17t19-9v23q0 3-3 3z"/><text x="34" y="31" text-anchor="middle" fill="white" font-family="Segoe UI, sans-serif" font-size="17" font-weight="650" letter-spacing="-.9">DeX</text>`,
    virtual: `<rect x="20" y="5" width="44" height="34" rx="5.5" fill="#785bc4"/><rect x="23" y="8" width="38" height="28" rx="3" fill="#c4b7ff"/><rect x="5" y="16" width="46" height="35" rx="5" fill="#6348ad"/><rect x="8" y="19" width="40" height="29" rx="2.5" fill="#a58bee"/><path fill="#8968dc" d="M8 42q16-21 40-13v17q0 2-3 2H11q-3 0-3-3Z"/><path d="M8 25h40" stroke="#6348ad" stroke-width="2"/><path d="M12 22h1m3 0h1m3 0h1" stroke="white" stroke-width="2" stroke-linecap="round"/><path d="m35 34 17 9-7 1 5 7-4 3-5-7-4 5z" fill="white" stroke="#533d9b" stroke-width="2" stroke-linejoin="round"/>`,
    camera: `<rect x="24" y="41" width="20" height="8" rx="3" fill="#b37734"/><rect x="15" y="47" width="38" height="5" rx="2.5" fill="#805533"/><rect x="4" y="9" width="60" height="34" rx="12" fill="#d78a38"/><rect x="4" y="7" width="60" height="32" rx="12" fill="#ffba57"/><circle cx="34" cy="24" r="18" fill="#ffdc94"/><circle cx="34" cy="24" r="14" fill="#654630"/><circle cx="34" cy="24" r="10" fill="#32384c"/><circle cx="34" cy="24" r="6" fill="#586688"/><circle cx="30" cy="19" r="3.6" fill="white"/><circle cx="55" cy="16" r="2.1" fill="white"/>`,
  };
  return `<svg class="quick-art" viewBox="0 0 68 58" aria-hidden="true">${screens[id]}</svg>`;
}

// Independent redraws for the mock launcher. The native client uses the phone's installed icons.
const paint = (color, d) => `<path fill="${color}" d="${d}"/>`;
const line = (color, d, width = 3) =>
  `<path d="${d}" fill="none" stroke="${color}" stroke-linecap="round" stroke-linejoin="round" stroke-width="${width}"/>`;
const disc = (color, x, y, r) => `<circle cx="${x}" cy="${y}" r="${r}" fill="${color}"/>`;
const word = (s, color = 'white', size = 30, y = 43) =>
  `<text x="32" y="${y}" text-anchor="middle" font-family="Segoe UI,Microsoft YaHei UI,sans-serif" font-weight="700" font-size="${size}" fill="${color}">${s}</text>`;
const petals = (colors) =>
  colors
    .map(
      (c, i) =>
        `<rect transform="rotate(${(360 * i) / colors.length} 32 32)" x="26" y="7" width="12" height="23" rx="6" fill="${c}"/>`,
    )
    .join('');
const white = '#fff',
  ink = '#263440';
const apps = {
  wechat: [
    '微信',
    'wechat weixin wx 聊天 消息',
    '#10ca63',
    paint(
      white,
      'M20 40l-7 4 2-7C-2 23 19 7 34 15q7 3 9 10c-11-2-20 6-19 16zm16 6-5 2q-9-6-3-16c7-10 26-8 28 5q1 6-6 11l1 5-6-3q-11 2-16-5z',
    ) +
      disc(white, 41, 38, 12) +
      [
        [20, 24],
        [32, 24],
        [36, 36],
        [47, 36],
      ]
        .map(([x, y]) => disc('#159c52', x, y, y === 24 ? 2.2 : 1.7))
        .join(''),
  ],
  alipay: [
    '支付宝',
    'zhifubao alipay zfb 付款',
    '#157cfa',
    word('支', white, 43, 47) +
      line('#157cfa', 'M5 47Q17 21 65 46', 8) +
      line(white, 'M35 43C20 37 8 37 9 46s15 7 25-2M30 41l36 12', 4.8),
  ],
  netease: [
    '网易云音乐',
    'music wangyiyun wyy 网易 云音乐',
    '#ff383a',
    line(
      white,
      'M44 13C26 5 27 27 37 30c11 4 12-10 4-10C24 19 7 29 14 43s32 12 37-2c5-14-10-17-20-12-13 7-6 19 2 14 5-3 5-8 3-12',
      4.1,
    ),
  ],
  bilibili: [
    '哔哩哔哩',
    'bilibili bilibili b站 视频 动画',
    '#fa78a5',
    line(white, 'M23 11l8 8m11-8-8 8M18 20h28q7 0 7 7v17q0 6-7 6H18q-7 0-7-6V27q0-7 7-7M23 31v7m18-7v7', 4.6),
  ],
  gallery: [
    '相册',
    'gallery photos xiangce xc 照片',
    '#ff4967',
    petals(Array(8).fill(white)) + disc('#ff4967', 32, 32, 3),
  ],
  notes: [
    '三星笔记',
    'samsung notes biji 便签 记录',
    '#ff7138',
    paint(white, 'M16 11h31v30L36 52H16z') +
      paint('#ffd2b4', 'M36 52V41h11z') +
      line('#fc682e', 'M22 21h19m-19 7h19m-19 7h11', 2.7),
  ],
  map: [
    '高德地图',
    'map gaode ditu gddt 导航',
    white,
    paint('#4186ff', 'M8 45 48 8l9 47-22-13-6 12z') +
      paint('#74c6fd', 'M8 45 48 8 31 36z') +
      paint('#52c982', 'M35 42l22 13-13-22z') +
      paint('#ffe27a', 'm29 54 2-18 4 6z'),
  ],
  cameraApp: [
    '相机',
    'camera xiangji xj 拍照',
    '#e74964',
    `<rect x="10" y="17" width="44" height="32" rx="9" fill="white"/>` +
      paint(white, 'm20 19 4-6h16l4 6') +
      disc('#302544', 32, 33, 13) +
      disc('#614679', 32, 33, 9) +
      disc('#232b4a', 32, 33, 5) +
      disc(white, 28, 29, 2) +
      disc('#e74964', 48, 23, 2),
  ],
  browser: [
    '浏览器',
    'internet samsung browser liulanqi 网址 网页',
    '#7265f5',
    disc(white, 32, 31, 17) +
      line('#bfbaff', 'M15 30Q-5 55 34 39 66 25 49 23', 4) +
      paint(white, 'M23 21q10-8 20 2l-8-1-7 7z'),
  ],
  filesApp: [
    '我的文件',
    'file wodewenjian 管理 下载',
    '#ffa51d',
    paint(white, 'M10 20q0-4 4-4h13l5 5h18q4 0 4 4v19q0 4-4 4H14q-4 0-4-4z') +
      line('#ffc369', 'M10 26h44', 2.2),
  ],
  clockApp: [
    '时钟',
    'clock shizhong sz 闹钟',
    '#7163ef',
    disc(white, 32, 32, 23) +
      line('#48405e', 'M20 20l12 12 11-16', 3.6) +
      line('#fa4762', 'M32 32v18', 2) +
      disc('#fa4762', 32, 32, 2),
  ],
  calendar: [
    '日历',
    'calendar date rili rl 日程',
    '#26b780',
    `<rect x="10" y="13" width="44" height="40" rx="7" fill="white"/>` +
      line('#99ebc2', 'M21 10v8m22-8v8', 4) +
      word('23', '#179969', 27, 44),
  ],
  calculator: [
    '计算器',
    'calculator calculate jisuanqi jsq 计算 工具',
    '#f1f3f7',
    disc('#3a4252', 20, 20, 11) +
      disc('#3a4252', 20, 44, 11) +
      `<rect x="34" y="9" width="21" height="46" rx="10.5" fill="#72bc41"/>` +
      line(white, 'M15 20h10m-5-5v10m-5 19h10m15-15h9m-9 6h9', 2.6),
  ],
  weather: [
    '天气',
    'weather tianqi tq 气温',
    '#42aaff',
    disc('#ffcf3d', 40, 24, 12) + paint(white, 'M18 47a9 9 0 0 1-1-18 12 12 0 0 1 23 3 8 8 0 0 1 1 16z'),
  ],
  system: [
    '设置',
    'settings shezhi sz 系统',
    '#929bad',
    petals(Array(8).fill(white)) +
      disc(white, 32, 32, 18) +
      disc('#747f93', 32, 32, 11) +
      disc('#e4e8ee', 32, 32, 7),
  ],
  qq: [
    'QQ',
    'qq 消息 社交',
    white,
    paint('#ffbd2d', 'M12 51q0-4 15-5h12q16 0 14 6t-20 2q-18 4-21-3') +
      paint('#192431', 'M15 31C12-2 53-1 49 31c12 18 5 18 0 12-7 15-28 14-34 0-6 7-11 3 0-12') +
      disc(white, 32, 38, 13) +
      disc(white, 26, 20, 4) +
      disc(white, 38, 20, 4) +
      disc(ink, 27, 20, 1.7) +
      disc(ink, 37, 20, 1.7) +
      paint('#ffa61b', 'M21 27q11-7 22 0-12 4-22 0') +
      line('#ff3e42', 'M16 31q16 6 32 0m-27 2v7', 6),
  ],
  red: ['小红书', 'red xiaohongshu xhs 生活', '#ff2442', word('小红书', white, 18, 39)],
  douyin: [
    '抖音',
    'douyin dy 短视频',
    '#12131b',
    ['#00f4ea', '#ff215d', white]
      .map(
        (c, i) =>
          `<g transform="translate(${[-2.7, 2.5, 0][i]},${[-2, 2.6, 0][i]})">${line(c, 'M36 12v28a10 10 0 1 1-10-10m10-18q2 13 14 13', 7.5)}</g>`,
      )
      .join(''),
  ],
  taobao: ['淘宝', 'taobao tb 购物', '#ff620c', word('淘', white, 42, 47)],
  jd: ['京东', 'jingdong jd 购物', '#ef3136', word('JD', white, 31, 42)],
  meituan: ['美团', 'meituan waimai 外卖', '#ffcf22', word('美团', '#202320', 24, 41)],
  mail: [
    'Gmail',
    'gmail email 邮件 youjian',
    white,
    line('#4488ed', 'M12 47V20l20 15', 8) +
      line('#34a668', 'M52 47V20L32 35', 8) +
      line('#e8483d', 'M12 20l20 15 20-15', 8) +
      line('#fbbc04', 'M52 20v7', 8),
  ],
  chrome: [
    'Chrome',
    'google 谷歌 浏览器 chrome',
    white,
    paint('#ec4438', 'M9 20A26 26 0 0 1 55 20H32l-9 18z') +
      paint('#f9ba13', 'M55 20A26 26 0 0 1 32 58l11-22-9-16z') +
      paint('#35a463', 'M32 58A26 26 0 0 1 9 20l13 22h18z') +
      disc(white, 32, 32, 13) +
      disc('#2684fb', 32, 32, 10.5),
  ],
  drive: [
    '云端硬盘',
    'drive google 云盘 文件',
    white,
    paint('#33a568', 'm7 40 17-29h16L16 52z') +
      paint('#ffbf22', 'M24 11h16l17 29-8 12z') +
      paint('#4083ea', 'M7 40h50l-8 12H16z') +
      paint('#1868c0', 'M7 40h16l-7 12z') +
      paint('#eb493b', 'M41 40h16l-8 12z'),
  ],
  music: [
    '音乐',
    'samsung music yinyue 播放',
    '#5b88f7',
    line(white, 'M26 42V20l21-5v22M26 25l21-5', 4) + disc(white, 20, 43, 8) + disc(white, 41, 38, 8),
  ],
  phoneApp: [
    '电话',
    'phone dianhua dh 通话 拨号',
    '#2fc86b',
    paint(white, 'M16 12q3-3 6 1l6 9q1 2-4 7l11 11q7-6 9-4l8 6q4 4-4 10c-13 7-48-27-32-40'),
  ],
  message: [
    '信息',
    'messages sms duanxin 短信',
    '#3896ff',
    paint(white, 'M12 22q0-7 7-7h26q7 0 7 7v15q0 7-7 7H27l-11 8 1-8q-5-1-5-7z') +
      [23, 32, 41].map((x) => disc('#3996fa', x, 30, 2.4)).join(''),
  ],
  contacts: [
    '联系人',
    'contacts lianxiren 通讯录',
    '#ff8952',
    disc(white, 32, 23, 10) + paint(white, 'M14 48q1-13 18-13t18 13q0 3-18 3t-18-3'),
  ],
  maps: [
    'Google 地图',
    'maps 谷歌 ditu',
    white,
    paint('#34ab6e', 'M32 57Q12 34 13 25a19 19 0 1 1 38 0Q52 35 32 57') +
      paint('#f9b729', 'M15 34 38 7q-13-5-21 6-7 10-2 21') +
      paint('#ea493c', 'M17 14Q25 3 38 7L27 20z') +
      paint('#377cf9', 'M15 34 37 7q6 1 11 9L21 43z') +
      disc(white, 32, 25, 7),
  ],
  photos: [
    'Google 相册',
    'photos 照片 google',
    white,
    ['#fabb05', '#ea4335', '#4285f4', '#36a756']
      .map((c, i) => `<path transform="rotate(${90 * i} 32 32)" fill="${c}" d="M7 32a12.5 12.5 0 0 1 25 0z"/>`)
      .join(''),
  ],
  youtube: [
    'YouTube',
    'youtube 视频',
    white,
    `<rect x="7" y="15" width="50" height="34" rx="10" fill="#ff1523"/>` + paint(white, 'M27 24v16l14-8z'),
  ],
  telegram: [
    'Telegram',
    'telegram 电报 社交',
    '#2ba6e6',
    paint(white, 'M11 31 50 15q3-1 2 4l-6 29q-1 3-4 1L28 39l15-16-21 13-12-3z'),
  ],
  teams: [
    'Teams',
    'teams 微软 会议 office',
    white,
    disc('#786dec', 37, 18, 9) +
      disc('#5243c6', 50, 23, 6) +
      paint('#746bea', 'M28 29h27v10q-1 14-12 5-2 13-14 6z') +
      `<rect x="6" y="21" width="30" height="29" rx="4" fill="#5447b7"/><text x="14" y="44" fill="white" font-size="23" font-family="Segoe UI" font-weight="600">T</text>`,
  ],
  spotify: [
    'Spotify',
    'spotify 音乐 music',
    '#18d966',
    [22, 32, 42]
      .map((y, i) => line('#131b19', `M${12 + i * 3} ${y}q${20 - i * 3} -6 ${40 - i * 6} 3`, 5 - i))
      .join(''),
  ],
  outlook: [
    'Outlook',
    'outlook 邮件 日历',
    '#188afa',
    paint('#9edbff', 'M19 12h32v31H19z') +
      paint('#4178e4', 'M11 27h46v25H11z') +
      paint('#75caff', 'M11 27h46L35 44z') +
      paint('#114cb5', 'M5 20h28v27H5z') +
      disc(white, 19, 33, 9) +
      disc('#114cb5', 19, 33, 5),
  ],
  keep: ['Keep', 'keep 健身 运动', '#5a5572', word('Keep', white, 21, 39)],
  zhihu: ['知乎', 'zhihu 知识', '#147aff', word('知', white, 42, 47)],
  video: [
    '视频',
    'video movie shipin 播放器',
    '#8959dc',
    paint(white, 'M23 16q0-3 3-1l23 15q3 2 0 4L26 49q-3 2-3-1z'),
  ],
  store: [
    'Play 商店',
    'store google play 应用市场',
    white,
    paint('#30b2e6', 'M16 8v48l24-24z') +
      paint('#38b668', 'm16 8 31 17-8 8z') +
      paint('#ee454c', 'm16 56 31-17-8-8z') +
      paint('#ffbf1c', 'm39 32 8-7 9 5q3 2 0 4l-9 5z'),
  ],
  recorder: [
    '录音机',
    'recorder microphone luyin 语音',
    '#fa4f60',
    [12, 21, 30, 39, 48]
      .map((x, i) => line(white, `M${x} ${[27, 20, 10, 22, 25][i]}V${[37, 44, 54, 42, 39][i]}`, 5))
      .join(''),
  ],
  health: [
    '健康',
    'health samsung 运动 健康',
    '#27bc9f',
    line(white, 'M18 18q6-6 14 1l4-3q11-5 14 6 2 8-18 25L17 32q-6-8 1-14Z', 4) +
      line(white, 'M12 32h11l5-7 7 14 4-7h13', 3),
  ],
};
function appIcon(id, size = 50) {
  if (!apps[id]) return `<span class="mode-icon ${id}" style="--size:${size}px">${shortcutArt(id)}</span>`;
  const [, , color, drawing] = apps[id];
  return `<svg aria-hidden="true" class="app-icon" style="--size:${size}px" viewBox="0 0 64 64"><rect x="1" y="1" width="62" height="62" rx="16" fill="${color}" stroke="#132731" stroke-opacity=".075"/>${drawing}</svg>`;
}
