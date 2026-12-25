<div align="center">

# PandaSpool 🐼

**拓竹 Bambu Lab 3D 打印机的自托管中控：机台监控 · 环境联动 · 车间空气**

一个 Go 单二进制，把打印机、摄像头、智能插座和空气探头装进同一个网页——机台 / 空气 / 设置三块。

[![Release](https://img.shields.io/github/v/release/aiy365/PandaSpool?style=flat-square)](https://github.com/aiy365/PandaSpool/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-green?style=flat-square)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev)
[![SQLite](https://img.shields.io/badge/SQLite-WAL-003B57?style=flat-square&logo=sqlite&logoColor=white)](https://sqlite.org)
[![Bambu Lab](https://img.shields.io/badge/Bambu_Lab-MQTT-00AE42?style=flat-square)](https://bambulab.com)

*[English](#english) · [中文](#中文)*

</div>

---

<a id="中文"></a>

## 这是什么

PandaSpool 面向 3D 打印农场和硬核玩家，解决几件拓竹生态里没人管好的事（耗材目录 / 料盘台账等功能自 v1.4 起移除，仓库历史里仍可找到）：

| 痛点 | PandaSpool 的做法 |
|---|---|
| 打 ABS 忘开净化器，打完忘关 | 易微联插座联动：打印自动开排风/净化，结束后延时关闭；实时连接秒级同步真实状态，只在状态不一致时下发；你手动改过的地方自动化让路 |
| 舱内情况要切三四个 App | 拓竹 MQTT 实时数据 + 萤石云直播同一页面；打印结束 N 分钟（默认 15）自动推送企业微信 |
| 冬天开排气把屋里暖气抽走 | 室外气温联动：低于阈值时打印中关闭出风净化，打印结束后再开一段时间排气 |

## 功能一览

- **拓竹局域网直连**：填打印机内网 IP + 屏幕上的访问码，MQTT 直连打印机本机 8883——实时数据与控制不依赖拓竹云；与云端账号可并存，云端掉线本地照常
- **A1 内置摄像头**：局域网直连环境下，机台页实时快照（chamber-image 协议，1536×1080），无需萤石
- **补光灯状态**：机台页读取并显示仓内补光灯开/关（兼容 A1 系 `lights_report` 与 X/P 系 `lights` 两种上报格式）
- **机台监控**：喷嘴/热床温度、进度、层号、剩余时间、速度档、AMS 装载；自动识别外部料架的闲置占位报文，不误报耗材
- **环境联动**：易微联继电器（多通道自动拆分）按"执行器"表管理（名字 + 角色 + 通道），打印加强延时、补光灯、车间有人感应；云 WebSocket 实时推送状态，机台页轮询零云端调用；令牌 402 自动用 refresh token 链式续期（一次登录永久有效），401/406 自愈，失败退避并在界面红条提示
- **监控**：萤石云 iframe 直播，画面旋转/裁切，验证码加密设备支持；设置页一键开关，关闭后机台页自动改为单栏布局
- **天气温度联动**：设置页选地区（Open-Meteo 免密钥，15 分钟缓存）；室外低于阈值进入低温模式——仓内出风净化器打印中保持关闭、打印结束后再开一段时间排气；常温时打印中开启、结束后延时关闭
- **空气**：ESP32 探头上报 PM2.5/温湿度/人体存在，GB/T 18883 对照
- **通知**：企业微信自建应用，打印结束 N 分钟后自动推送（默认 15，可配；文本卡片，无配图）
- **打印异常监控**：打印中每 20 分钟抓拍对比，视觉模型判定异常推送企业微信
- **番茄钟**：状态机常驻中枢（持久化到 SQLite，重启不丢），机台页、手机与桌面副屏共享倒计时与轮次，阶段结束可推送企业微信提醒

## 快速开始

**方式一：直接下载**（推荐，从 [Releases](https://github.com/aiy365/PandaSpool/releases) 获取 `printpilot-linux-amd64`）：

```bash
wget https://github.com/aiy365/PandaSpool/releases/latest/download/printpilot-linux-amd64
chmod +x printpilot-linux-amd64

# 数据目录放哪都行，建议独立目录便于备份
mkdir -p /var/lib/printpilot
PRINTPILOT_DATA_DIR=/var/lib/printpilot PRINTPILOT_LISTEN=127.0.0.1:8088 ./printpilot-linux-amd64
```

浏览器打开 `http://你的主机:8088`，首次进入会要求创建管理员账号，然后到「设置」页填拓竹/易微联/萤石账号即可。

**方式二：源码构建**（Go ≥ 1.26，前端无需 Node，静态资源已内置）：

```bash
git clone https://github.com/aiy365/PandaSpool.git
cd PandaSpool
go build -o pandaspool ./cmd/pandaspool
```

**systemd 常驻**：参考 [`deploy/printpilot.service`](deploy/printpilot.service)。忘记管理员密码时，在服务器上执行 `./printpilot-linux-amd64 reset-admin 新密码` 重置。

> 🔐 放到公网请务必套一层 HTTPS 反向代理（Caddy / Nginx）。登录基于 Cookie 会话（14 天），空气探头与桌面端走独立 Bearer 令牌（设置页可查），所有密钥接口均需鉴权且返回时脱敏。

## 配置指引（全部在网页设置页完成）

| 模块 | 填什么 | 备注 |
|---|---|---|
| 拓竹云 | 地区 + 打印机 SN + 账号 | 国内通常需要验证码登录，登录一次后记住 Token；也可直接粘贴 accessToken |
| 拓竹局域网直连 | 打印机内网 IP + 屏幕上的访问码 | 中枢与打印机同网段（或经 WireGuard/frp 隧道）时填写；填了 MQTT 直连打印机 8883，不依赖拓竹云 |
| 易微联 | App 同一套账号 | 点「连接并拉取设备」后在设备列表里把每个通道绑到一个执行器（三联会拆成三路）；令牌到期自动续期，不用每月重登；密码登录报 407 时改用网页版 Token |
| 萤石 | AppKey/Secret + 设备序列号 | 验证码在设备底部标签；画面支持旋转与上下左右裁切；右上角开关关掉后机台页不再显示视频卡片（单栏布局），打印异常抓拍同时停用 |
| 天气 | 搜索并点选地区 | 室外气温每 15 分钟更新；设低温阈值（默认 5°C）与低温时打印结束后排气时长（默认 20 分钟）；通知延时在企业微信卡片里改（默认 15 分钟） |
| 企业微信 | 企业ID + 应用Secret + AgentID + AESKey | 按"接收消息"URL 校验流程配置；用于打印完成延时通知、打印异常告警及番茄钟阶段提醒 |
| 番茄钟 | 专注 / 短休息 / 长休息时长与长休间隔 | 中枢统一计时，网页与桌面屏幕同步走秒，可开关阶段结束企业微信提醒 |
| 空气探头 | 复制空气令牌到 ESP32 固件 | `POST /api/ingest/air`，格式见 [`firmware/air-post.example.json`](firmware/air-post.example.json) |
| 桌面端令牌 | 生成后填入 DeskBadges 等桌面客户端 | 与空气令牌相互独立，支持一键生成；`GET /api/desk` 同时接受 AI 令牌与桌面端令牌 |

## 仓库结构

```text
├── cmd/pandaspool/       # 入口（serve / reset-admin）
├── internal/
│   ├── bambu/            # 拓竹：云登录、云端耗材目录（识别当前装载）、局域网 MQTT 状态机
│   ├── ewelink/          # 易微联：登录（含社区 APPID 回退）、refresh token 链式续期、401/402/406 恢复链、云 WebSocket 实时连接、设备/通道缓存
│   ├── ezviz/            # 萤石：AccessToken、取流
│   ├── server/           # HTTP 路由、会话鉴权、通知、自动化巡检
│   ├── weather/          # Open-Meteo 当前气温（15 分钟缓存）
│   └── store/            # SQLite（WAL）：设置、空气样本、机台快照
├── web/                  # 原生 JS SPA + Tailwind/DaisyUI，go:embed 打包进二进制
├── desk/                 # PandaSpool Desk —— Windows 托盘常驻（WPF，任务栏看进度）
├── enclosure-sensor/     # 机箱环境探头：3D 打印外壳 + ESP32-C3 + PMS5003 + SHT31
├── material-lab/         # 耗材实验室（独立 Python 包，不在中控内）
├── firmware/             # 探头上报报文示例
└── deploy/               # systemd 服务文件
```

## API 摘要

| 端点 | 鉴权 | 用途 |
|---|---|---|
| `GET /api/health` | 无 | 健康检查 |
| `POST /api/ingest/air` | 空气令牌 (Bearer) | ESP32 探头上报空气数据 |
| `GET /api/air` | 会话 Cookie / 空气令牌 (Bearer) | 拉取最近空气采样序列 |
| `GET /api/desk` | 会话 Cookie / AI 令牌 / 桌面端令牌 (Bearer) | 桌面托盘与副屏轮询的机台、空气与番茄钟摘要（兼容扁平与嵌套字段） |
| `GET /api/pomodoro` | 会话 Cookie / AI 令牌 / 桌面端令牌 (Bearer) | 获取番茄钟当前阶段、剩余秒数与服务器时间 |
| `POST /api/pomodoro/action` | 会话 Cookie / AI 令牌 / 桌面端令牌 (Bearer) | 控制番茄钟（`start` / `pause` / `resume` / `toggle` / `skip` / `reset`） |
| `GET /api/camera/a1.jpeg` | 会话 Cookie / AI 令牌 / 桌面端令牌 (Bearer) | A1 内置摄像头快照（需局域网直连） |
| 其余 `/api/*` | 会话 Cookie | 页面功能与系统设置 |

---

<a id="english"></a>

## English

**PandaSpool** is a self-hosted control hub for Bambu Lab 3D printers: printer telemetry, environment automation (eWeLink smart plugs + outdoor temperature), workshop air quality, camera viewing (Ezviz) — all in a single Go binary with an embedded web UI, organised as three sections: Machine / Air / Settings.

**Highlights**

- **Printer monitoring**: local MQTT telemetry (temps, progress, layers, AMS loadout), with sane handling of the idle-state `tray_now=254` placeholder quirk.
- **LAN direct-connect**: point the hub at the printer's LAN IP + access code and MQTT streams straight from the printer — no Bambu cloud dependency.
- **A1 built-in camera**: on-network snapshots (1536x1080) of the chamber camera via the chamber-image protocol, plus chamber-light state reporting.
- **Environment automation**: exhaust/purifier auto-on while printing, delayed auto-off, fill light, presence sensing via eWeLink relays — driven by a cloud WebSocket feed (true device state, receipts for every command), with refresh-token chaining so one login lasts indefinitely. Below a configurable outdoor temperature the purifier stays off during the print and runs for N minutes after it ends (Open-Meteo, no API key).
- **Workshop air**: ESP32 probes report PM2.5 / temperature / humidity / presence; GB/T 18883 reference and ECharts trends.
- **Print anomaly monitoring**: periodic Ezviz snapshots compared by a vision model during printing, alerts pushed to WeCom.
- **Hub Pomodoro timer**: persistent server-side Pomodoro state machine shared across the web UI and desktop/ESP32 companion displays (`/api/pomodoro`, `/api/desk`), with optional WeCom notifications on phase completion.
- **Zero-ops stack**: Go stdlib + pure-Go SQLite (WAL) + vanilla JS SPA embedded via `go:embed`. One binary, one data directory.

**Run it**

```bash
# from Releases, or: go build -o pandaspool ./cmd/pandaspool
PRINTPILOT_DATA_DIR=/var/lib/printpilot PRINTPILOT_LISTEN=127.0.0.1:8088 ./pandaspool
# open http://127.0.0.1:8088 and create the admin account on first run
```

Configure Bambu / eWeLink / Ezviz / WeCom on the Settings page. Put it behind HTTPS if exposed. See the Chinese section above for the full guide.

## License

MIT — see [LICENSE](LICENSE). Independent community project, **not** affiliated with or endorsed by Bambu Lab, Ezviz, or eWeLink. All product names are trademarks of their respective owners.
