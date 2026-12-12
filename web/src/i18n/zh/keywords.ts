/**
 * Chinese search keywords. Search matches them in every UI language, so the code imports these named exports;
 * they are not translations, and the default export is empty so they stay out of the zh dict.
 */

/** lib/words.ts: Chinese for each group of words that mean the same, keyed by the group's English word */
export const SYNONYMS = {
  drive: '硬盘 磁盘 固态',
  storage: '存储 储存 空间 容量',
  pool: '存储池 阵列',
  user: '用户 账号 帐号 账户 帐户 成员',
  password: '密码 口令',
  share: '共享 分享',
  folder: '文件夹 目录 文件',
  container: '容器',
  app: '应用 软件 程序',
  vm: '虚拟机 虚拟电脑',
  network: '网络 网卡 上网 联网',
  wifi: '无线',
  ip: '地址',
  remote: '远程 外网 公网 异地 在外面',
  backup: '备份',
  restore: '恢复 还原 找回',
  snapshot: '快照',
  update: '更新 升级',
  notification: '通知 提醒 消息 推送 告警 报警',
  reboot: '重启 重新启动',
  shutdown: '关机 关闭电源',
  power: '电源 供电 省电 节能',
  sleep: '休眠 睡眠 待机',
  security: '安全 防护 保护',
  log: '日志 记录',
  task: '任务 进度',
  photo: '图片 照片 相片 图像',
  video: '视频 电影 影片 影音',
  cloud: '网盘 云盘 云存储 云端',
  recognition: '识别 智能 人工智能',
  temperature: '温度 发热 过热',
  health: '健康 状态 坏道 寿命',
  time: '时间 日期 时钟',
  name: '名称 名字 改名 重命名',
  settings: '设置 配置 选项',
  terminal: '终端 命令行 控制台',
  store: '市场 商店 安装应用',
  delete: '删除 清理 清除',
}

/** lib/words.ts: words that don't change what is looked for, in a query typed without spaces */
export const FILLER = '怎么 如何 在哪里 在哪 哪里 我的 一下 设置 设定 修改 更改 更换 查看 管理 打开 开启 添加 新建 创建 改 看 开 关 的 我 吗'

/** lib/menus.ts: more words for each page or setting, keyed by its English title */
export const MENU_WORDS = {
  'Storage pools': '阵列 扩容 空间 容量 存储 创建 修复 校验',
  'Space analysis': '空间增长 为什么 变多 满了 占用 清理 重复文件 重复照片 日志 不够 快照',
  'Network storage': '挂载 网盘 云盘 阿里云盘 百度网盘 夸克 坚果云',
  Drives: '健康 温度 寿命 测速 检测 格式化 更换 坏道 通电时间',
  Snapshots: '还原 历史版本 定时快照 找回',
  'Shared folders': '权限 局域网',
  Users: '用户组 密码 账号 权限 成员 管理员',
  Docker: '镜像服务器 镜像加速 镜像源 存储目录 数据目录 日志 清理镜像 默认网段',
  'Device name': '主机名',
  'Time zone': '时间 日期',
  'Time server': '自动同步时间 对时',
  Network: '地址 网关 有线 静态 网卡',
  'Wi-Fi': '无线',
  'DNS servers': '域名解析',
  'Remote access': '外网 公网 异地',
  Tailscale: '隧道 出口',
  DDNS: '动态域名 证书',
  'UPnP port mapping': '路由器 端口转发',
  'Require HTTPS': '证书 加密',
  SSH: '命令行 远程登录 密钥',
  'Sign-in protection': '封禁 密码错误 安全',
  'Two-factor authentication': '验证码 二次验证 登录 安全 恢复码',
  'File services': '时间机器',
  Notifications: '推送 邮件 微信 免打扰 告警',
  'System update': '升级 安全补丁 版本',
  'Power management': '停电 硬盘休眠 来电自动开机',
  'Smart recognition': '文字识别 图片搜索 模型 暂停 夜间 空闲',
  'AI analysis': '智谱 免费 通义千问 大模型 密钥',
  'System report': '每周 周报 总结 健康',
  Images: '清理',
  Volumes: '目录挂载',
  'Container networks': '网桥',
  Trash: '已删除 恢复',
  'Scheduled tasks': '定时',
  'Failed tasks': '错误',
}

/** lib/menus.ts: more words for apps, keyed by app id */
export const APP_WORDS = {
  backup: '恢复 计划 定时 版本',
  settings: '系统 重启 关机 序列号',
}

/** components/CommandPalette.tsx: more words for a drive */
export const DRIVE_WORDS = '硬盘'

export default {}
