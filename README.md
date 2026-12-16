<p align="center">
  <img src="assets/icon.png" width="88" height="88" alt="LS SSH">
</p>

<h1 align="center">LS SSH</h1>

<p align="center">
  一个安静的 SSH 工作台。Go 单二进制，Docker 与飞牛 fnOS 原生安装包双形态。
</p>

<p align="center">
  <a href="https://github.com/Mr-losfer/nacre/actions/workflows/ci.yml"><img alt="build" src="https://github.com/Mr-losfer/nacre/actions/workflows/ci.yml/badge.svg"></a>
  <img alt="Release" src="https://img.shields.io/github/v/release/Mr-losfer/nacre?color=e2a15f&label=release">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.21+-00ADD8?logo=go&logoColor=white">
  <img alt="Docker" src="https://img.shields.io/badge/Docker-amd64%20%7C%20arm64-2496ED?logo=docker&logoColor=white">
  <img alt="fnOS" src="https://img.shields.io/badge/fnOS-FPK-e2a15f">
  <img alt="License" src="https://img.shields.io/badge/license-MIT-8a8f83">
</p>

---

## 它是什么

LS SSH 把「临时开个 SSH」变成一件安静的事：本地与远程两个入口、会话在后台活 24 小时、右侧直接看文件和 CPU、终端可以衬一张半透明背景。

没有多用户、没有云同步、没有账号体系。所有数据留在你自己的机器上。

```
┌──────────────┬────────────────────────────────────┬──────────────┐
│  LS SSH       │  测试机  root@10.0.0.8  已连接 12m │  文件  监控  │
│              ├────────────────────────────────────┤              │
│  ＋ 新建会话  │                                    │  /vol1       │
│              │  root@nas:~$ uptime                │  ├ apps      │
│  进行中   2   │   12:04:11 up 9 days               │  ├ docker    │
│  · 测试机     │  root@nas:~$ █                     │  └ photos    │
│  · 本机       │                                    │              │
│              │                                    │  CPU 12%     │
│  服务器   3   │                                    │  ▁▂▃▅▂▁▁▂   │
│  · 生产机     │                                    │              │
│  · NAS       │                                    │  磁盘 41%    │
└──────────────┴────────────────────────────────────┴──────────────┘
```

## 特性

| | |
|---|---|
| **两种入口** | 首页「本地会话 / 远程会话」。本地直连本机 SSH；远程保存服务器后一键进入 |
| **连接测试** | 保存前先测：握手耗时 + 服务端 banner，认证失败会给中文原因 |
| **会话保持** | 关掉页面也不断线，默认 24 小时，可设 1 小时 ~ 30 天；重开浏览器自动接回原终端 |
| **完整终端** | xterm.js + 真 PTY，复制/粘贴/全选/清屏，右键菜单，手机端方向键与 Ctrl 组合键 |
| **文件树** | 桌面右侧常驻：浏览、上传、下载、新建目录、重命名、删除 |
| **在线编辑** | CodeMirror 5：JSON / JS / PHP / CSS / SQL / Shell / YAML 等 20+ 语言高亮，行号、搜索、Ctrl+S |
| **快捷命令** | 内置 16 条常用诊断命令，按系统 / 网络 / Docker / 日志 / 维护分组；可自定义；点击只插入不执行 |
| **AI 助手** | 接任意 OpenAI 兼容接口。能读文件、列目录、执行命令；只读模式下改动类命令需你确认，危险片段标红 |
| **实时监控** | CPU 曲线、内存、负载、上下行速率、磁盘占用、系统与内核信息 |
| **可调外观** | 石墨 / 纸白双主题；终端背景支持预设、自定义图片、不透明度与模糊；WebGL 渲染自动降级 |
| **一键更新** | 每 6 小时查一次 GitHub，确认后下载对应架构二进制，校验 sha256 后原地重启 |
| **数据迁移** | 导出 zip（含凭据密钥），换机导入即恢复；导入后自动重启并要求重新登录 |
| **响应式** | 桌面三栏，平板抽屉，手机底部面板；全触控可用 |
| **装得上** | 一条 `docker run`；或构建 fnOS `.fpk`，安装向导里设置端口与访问密码 |

**内存**：实测空载约 8–10 MB RSS，带一个会话约 12 MB；每个会话额外约 1 MB，另加 512 KB 终端回滚缓冲。二进制约 6 MB，镜像基于 Alpine。

## 一键启动（Docker）

```bash
docker run -d --name ls-ssh --restart unless-stopped \
  -p 8420:8420 \
  -v ls-ssh-data:/data \
  --add-host host.docker.internal:host-gateway \
  -e LS_SSH_LOCAL_HOST=host.docker.internal \
  ghcr.io/mr-losfer/ls-ssh:latest
```

打开 `http://你的NAS地址:8420`，首次访问会要求设置访问密码。

> 镜像在 [GHCR](https://github.com/Mr-losfer/nacre/pkgs/container/ls-ssh) 上，amd64 / arm64 都有。想自己构建也行：`docker build -t ls-ssh:latest .`，再把命令里的镜像名换掉。

### docker compose

```bash
git clone https://github.com/Mr-losfer/nacre.git
cd nacre
docker compose up -d --build
```

`docker-compose.yml` 已包含 `host.docker.internal` 映射与命名卷，开箱即用。

### 想用 bind mount 保存数据

```bash
mkdir -p ./ls-ssh-data && sudo chown -R 10001:10001 ./ls-ssh-data
docker run -d --name ls-ssh -p 8420:8420 \
  -v "$PWD/ls-ssh-data:/data" \
  --add-host host.docker.internal:host-gateway \
  -e LS_SSH_LOCAL_HOST=host.docker.internal \
  ghcr.io/mr-losfer/ls-ssh:latest
```

容器以 UID `10001` 运行，目录属主不对会写不进去。

## 飞牛 fnOS 原生安装

LS SSH 是单二进制应用，不需要在 fnOS 里再套一层 Docker。

```bash
# 需要 Go 1.21+
make fpk        # x86_64 → dist/cn.losfer.ssh_<version>_x86.fpk
make fpk-arm    # ARM64  → dist/cn.losfer.ssh_<version>_arm.fpk
```

安装包内已经包含：`manifest`、图标、`config/privilege`、桌面入口 `app/ui/config`、九个生命周期脚本，以及三份向导：

- **安装向导**：设置访问端口（默认 8420）与访问密码（至少 6 位）
- **配置向导**：应用中心里改端口、重置密码（密码留空则不修改）
- **卸载向导**：选择「保留数据」或「清除全部数据」

安装：应用中心 → 手动安装 → 选择 `.fpk` → 按向导填写即可。应用中心里显示的名字是「SSH终端助手」，包名是 `cn.losfer.ssh`。

打 tag 时 CI 会自动出包并挂到 Release（证书从 Actions Secrets 注入），也可以按上面的命令本地出包。Release 里的 `cn.losfer.ssh_<version>_x86.fpk` 已签名，可直接在应用中心安装。

把 `developer.key` / `developer.crt` 放进 `certs/`（已在 `.gitignore` 里），`make fpk` 会自动用 `fnpack build --key … --cert …` 签名；没有证书时退回 `--nosign`。细节见 [docs/fnos.md](docs/fnos.md)。

fnOS 下「本地会话」连接 `127.0.0.1:22`，即飞牛本机；需要在系统设置里开启 SSH 服务。

## 使用

- `N`：新建远程会话（不在输入框内时）
- `Ctrl / ⌘ + C`：有选区时复制选中内容；没有选区时照常发送 `^C`
- `Ctrl / ⌘ + V`：粘贴到终端（`Ctrl / ⌘ + Shift + V` 同样可用）
- `Ctrl / ⌘ + Shift + C`：复制选中内容；无选中时复制整个回滚缓冲
- 右键终端：复制（有选区时可用）/ 粘贴 / AI 解释 / 全选复制 / 清屏
- 粘贴说明：用 HTTPS 或 `localhost` 访问时右键粘贴直接生效；用 HTTP + 局域网 IP 访问时浏览器不允许网页读取剪贴板，会弹出粘贴框，按 `Ctrl+V` 后回车发送
- 左侧栏和右侧面板都可以用各自顶部的 `×` 收起，状态保存在浏览器本地，下次打开保持不变；终端顶栏的菜单/面板按钮可重新展开
- 设置 →「选中即复制」：拖选文本后自动写入剪贴板
- 文件面板里每个文本文件行都有 `</>` 编辑按钮（桌面端双击也行），二进制文件不显示编辑
- 手机：底部功能键条可滚动，`ctrl` 为一次性组合键，长按输入框可正常粘贴
- 桌面点「面板」收起右栏，终端会自动重新计算列宽
- 设置里调整的项会即时生效，并保存到服务端（换设备也一样）
- 右侧「命令」页签点一下即把命令填进输入行，回车才执行
- 终端里选中一段文字后右键，可以让 AI 解释报错
- 被折叠的会话会在后台活着，重新打开页面会自动接回

## 配置

| 环境变量 | 默认值 | 说明 |
|---|---|---|
| `LS_SSH_ADDR` | `0.0.0.0:8420` | 监听地址 |
| `LS_SSH_DATA` | `/data` | 数据目录（配置、密钥、背景图） |
| `LS_SSH_MODE` | `bare` | 显示用：`docker` / `fnos` / `bare` |
| `LS_SSH_LOCAL_HOST` | `127.0.0.1` | 「本地会话」的目标主机 |
| `LS_SSH_LOCAL_PORT` | `22` | 「本地会话」的默认端口 |
| `LS_SSH_PASSWORD_FILE` | 空 | 一次性密码文件，读取后自动删除（安装向导用） |

数据目录结构：

```
data/
├── ls-ssh.json      # 访问密码哈希、服务器列表、设置
├── secret.key      # 凭据加密密钥（32 字节，0600）
├── cookie.key      # 会话 Cookie 签名密钥
├── bg/             # 自定义终端背景
└── ...             # SSH 会话只在内存中，不落盘
```

## 从 Nacre 升级到 LS SSH

改名只影响应用名、镜像名和包名，数据格式没变：

- **Docker**：镜像改成 `ghcr.io/mr-losfer/ls-ssh`，旧的 `ghcr.io/mr-losfer/nacre` 仍会继续构建，不想改配置可以继续用。`docker-compose.yml` 里的卷固定为 `nacre-data`，数据不会丢。换新容器前先清掉旧名字：

  ```bash
  docker rm -f nacre
  docker compose pull && docker compose up -d
  ```

- **fnOS**：`appname` 从 `Nacre` 变成 `LS-SSH`，系统会当成另一个应用。请先卸载旧包并选「保留数据」，重新安装后在旧目录 `/var/apps/Nacre/var/data` 里把 `ls-ssh.json`、`secret.key`、`cookie.key`、`bg/` 复制到 `/var/apps/LS-SSH/var/data`，再重启应用。或者更简单：旧版里「设置 → 数据 → 导出」，新版里导入。
- 同一目录下若有旧的 `nacre.json`，启动时会自动改名为 `ls-ssh.json`。

## 更新

Docker 版启动 45 秒后检查一次，之后每 6 小时查一次 GitHub Releases。发现新版本时首页底部会出现一条提示：

- **立即更新**：下载与当前架构匹配的二进制，比对 `checksums.txt` 里的 sha256 后写入 `/data/bin/`，自检通过便原地 `exec` 重启。镜像层不变，但在容器重建前会一直跑新版本。
- **稍后**：本次打开页面不再提示。
- **跳过此版本**：记住这个版本，除非手动检查，否则不再打扰。

fnOS 版只提示、不自动更新，请走应用中心，避免和包管理冲突。手动检查在「设置 → 更新」。

热更新依赖 Release 里的 `ls-ssh-linux-{amd64,arm64,arm}` 与 `checksums.txt`，CI 在打 tag 时自动生成。

## 安全说明

- 单用户单密码。密码用 **bcrypt (cost 12)** 存储；登录失败 8 次后锁定 5 分钟。
- Cookie 为 HMAC 签名，修改密码会使所有已签发 Cookie 立即失效。
- 服务器密码 / 私钥用 **AES-256-GCM** 加密后写入 `ls-ssh.json`；密钥在 `secret.key`。
  —— 能同时读到这两个文件的人也能解密，请限制数据目录权限。
- **主机指纹未做固定校验**（首次连接即信任）。这是为了容器升级、NAS 重装后不中断使用而做的取舍；在不可信网络里请自行评估风险。
- 不要把端口直接暴露到公网。需要外网访问时，请放在 HTTPS 反向代理之后，并加一层访问控制。
- 终端与 SFTP 的权限等同于你登录的那台服务器上的账号权限。
- **AI 的 API Key 用同一把 AES-256-GCM 密钥加密**，只存在服务端，浏览器永远拿不到；对话内容直接发往你填的接口，不经过任何中转。
- AI 的「只读」模式会拦下改动类命令等你点确认；「完全」模式下仍会把 `rm -rf`、`mkfs`、`dd` 这类片段标红，但不会阻止执行。
- **导出的备份 zip 里带 `secret.key`**，拿着它就能解开备份中的所有密码与私钥。请像对待私钥一样保管，不要放进网盘公开目录或聊天记录。

## 开发

```bash
# 本机跑，数据写到 ./data
make dev

# 只构建二进制
make build

# 构建 Docker 镜像（国内可加 --build-arg GOPROXY=https://goproxy.cn,direct）
docker build -t ls-ssh:latest .
```

前端没有构建步骤：`web/static/` 直接 `go:embed` 进二进制，改完 CSS/JS 重新 `go build` 即可。

### 版本号

唯一来源是仓库根目录的 `VERSION` 文件，Makefile 和打包脚本都从它读。

```bash
make bump-patch   # 1.1.0 → 1.1.1，修 bug
make bump-minor   # 1.1.0 → 1.2.0，加功能
make version      # 看当前版本
```

打 tag 时 CI 会用这个版本构建镜像、二进制和 fpk：

```bash
git tag v1.1.1 && git push origin v1.1.1
```

```
cmd/ls-ssh/          入口
internal/config/    环境变量
internal/store/     JSON 持久化 + AES-GCM
internal/auth/      Cookie 签名
internal/sshx/      SSH 会话管理、PTY、SFTP、指标采样
internal/api/       HTTP / WebSocket 接口
web/static/         原生前端（xterm.js 已内置）
fpk/                fnOS 打包模板
```

## 接口速览

| 方法 | 路径 | 作用 |
|---|---|---|
| `GET` | `/api/state` | 初始化状态 |
| `POST` | `/api/setup` | 首次设置密码 |
| `POST` | `/api/auth/login` | 登录 |
| `GET/POST` | `/api/connections` | 服务器列表 / 新建 |
| `PUT/DELETE` | `/api/connections/{id}` | 修改 / 删除 |
| `POST` | `/api/connections/test` | 测试草稿连接 |
| `POST` | `/api/sessions` | 创建（或复用）会话 |
| `GET` | `/api/ws?id=` | 终端 + 监控 WebSocket |
| `GET` | `/api/files/list` | SFTP 列目录 |
| `POST` | `/api/files/upload` | 上传 |
| `GET` | `/api/files/download` | 下载 |
| `GET/POST` | `/api/snippets` | 快捷命令列表 / 新增 |
| `PUT/DELETE` | `/api/snippets/{id}` | 修改 / 删除 |
| `POST` | `/api/exec` | 在会话里一次性执行命令 |
| `GET/PUT` | `/api/ai/config` | AI 配置读取 / 保存 |
| `POST` | `/api/ai/chat` | AI 对话（SSE 流式） |
| `GET/PUT` | `/api/update` | 更新状态 / 自动检查开关 |
| `POST` | `/api/update/check` | 立即检查 |
| `POST` | `/api/update/apply` | 下载并原地重启 |
| `POST` | `/api/update/skip` | 跳过某个版本 |
| `GET` | `/api/export` | 导出备份 zip |
| `POST` | `/api/import` | 导入备份 |

## Roadmap

- [ ] known_hosts 指纹固定与变更告警
- [ ] 端口转发（本地 / 远程）
- [ ] 会话分屏
- [ ] 服务器分组与搜索

## License

[MIT](LICENSE) © losfer

随附的 xterm.js、xterm-addon-fit 与 Go 依赖各自保留原许可，详见 [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)。
