# 在飞牛 fnOS 上打包与安装 LS SSH

本文对应 [fnOS 开发者文档](https://developer.fnnas.com/llms-full.txt) 与 [fnpack CLI](https://developer.fnnas.com/docs/cli/fnpack/)。LS SSH 使用原生二进制方式分发，不依赖 fnOS 的 Docker 项目。

## 1. 构建

```bash
make fpk        # amd64 → dist/cn.losfer.ssh_<version>_x86.fpk
make fpk-arm    # arm64 → dist/cn.losfer.ssh_<version>_arm.fpk
```

构建脚本做了这些事：

1. 把 `fpk/` 模板复制到 `.build/fpk-<arch>/`
2. 从 `assets/icon-*.png.b64` 还原图标（仓库不存二进制）
3. 交叉编译静态二进制到 `app/bin/ls-ssh`
4. 替换 `manifest` 中的 `@@VERSION@@`、`@@PLATFORM@@`
5. 有 `fnpack` 时：`certs/developer.key` 与 `certs/developer.crt` 都在就带签名构建（`fnpack build --key … --cert …`），缺证书则退回 `fnpack build --nosign`；没有 `fnpack` 时打成 tar.gz 归档

签名路径可用环境变量覆盖：`make fpk KEY=/path/dev.key CERT=/path/dev.crt`。

> 架构与 `platform` 一一对应：amd64 → `x86`，arm64 → `arm`。文档明确说明 `platform=all` 不会自动兼容双架构，所以这里按架构分别出包。

## 2. 包结构

安装后的运行目录：

```
/var/apps/cn.losfer.ssh/
├── cmd/                 生命周期脚本
│   ├── main             start | stop | status
│   ├── install_init     建目录
│   ├── install_callback 写端口 + 一次性密码文件
│   ├── upgrade_init     停止旧进程
│   ├── upgrade_callback 启动新版本
│   ├── uninstall_init   停止 + 按需清数据
│   ├── uninstall_callback 清理残留
│   ├── config_init      停止
│   └── config_callback  写新端口/密码 + 启动
├── target/              程序文件（源包 app/ 的内容）
│   ├── bin/ls-ssh
│   └── ui/{config,images}
├── etc/ls-ssh.conf       PORT=8420
├── var/
│   ├── data/            ls-ssh.json / secret.key / bg/
│   ├── .provision       一次性密码，启动后删除
│   ├── ls-ssh.pid
│   └── ls-ssh.log
├── manifest
├── ICON.PNG / ICON_256.PNG
└── wizard/{install,config,uninstall}
```

## 3. manifest 关键字段

```ini
appname=cn.losfer.ssh
version=@@VERSION@@         ; 构建时取自仓库根目录 VERSION 文件
display_name=SSH终端助手
source=thirdparty
platform=x86                 ; 按架构生成
os_min_version=1.2.1200      ; service_port 支持 ${wizard_port} 的下限
desktop_uidir=ui
desktop_applaunchname=cn.losfer.ssh.Application
ctl_stop=true
checkport=true
service_port=${wizard_port}
```

`service_port` 使用向导变量，系统会在启动前检查端口占用；端口变化时无需改包。

桌面入口在 `app/ui/config`：

```json
{
  ".url": {
    "cn.losfer.ssh.Application": {
      "title": "SSH终端助手",
      "icon": "images/icon_{0}.png",
      "type": "iframe",
      "protocol": "http",
      "port": "${wizard_port}",
      "url": "/",
      "allUsers": false,
      "control": { "accessPerm": "readonly" }
    }
  }
}
```

`allUsers=false` + `control.accessPerm=readonly` 表示只对管理员显示。LS SSH 自己是单密码模型，不建议开放给普通用户。

## 4. 向导

### 安装（wizard/install）

| 字段 | 类型 | 说明 |
|---|---|---|
| `wizard_port` | text | 访问端口，默认 8420，只允许数字 |
| `wizard_password` | password | 访问密码，至少 6 位 |

向导值会变成**同名环境变量**，`install_callback` 里直接读取：

```bash
printf 'PORT=%s\n' "$wizard_port" > "$TRIM_PKGETC/ls-ssh.conf"
printf '%s' "$wizard_password" > "$TRIM_PKGVAR/.provision"   # 0600
```

程序启动时读取 `LS_SSH_PASSWORD_FILE`，bcrypt 哈希后立刻删除明文文件。

### 配置（wizard/config）

复用 `wizard_port` / `wizard_password`。密码字段留空表示不修改，这样只改端口不会把密码重置。

`config_callback` 会先停服务、写配置、再启动。

### 卸载（wizard/uninstall）

| 字段 | 类型 | 值 |
|---|---|---|
| `wizard_keep_data` | radio | `keep`（默认） / `purge` |

- `keep`：保留 `var/data`，重装后服务器列表与设置都在
- `purge`：`uninstall_init` 删除 `var/data`、日志与 `etc/ls-ssh.conf`，`uninstall_callback` 再删整个 `var`

## 5. 签名与发布

证书只需放在仓库根目录的 `certs/` 下（该目录已被 `.gitignore` 排除，不会进版本库）：

```bash
mkdir -p certs
cp developer.key developer.crt certs/
chmod 600 certs/developer.key

make fpk        # 输出 → signing with developer.crt / Packing successfully
```

`fpk/build.sh` 检测到证书后会自动调用 `fnpack build --key … --cert …`，无需 `fnpack cert import`。产物在 `dist/cn.losfer.ssh_<version>_<arch>.fpk`，包内 `META-INF/` 会多出 `signature.json`、`checksums.json`、`developer.crt`。

首次申请证书时（key 自行保管，只上传 csr）：

```bash
openssl req -new -newkey rsa:2048 -nodes \
  -keyout developer.key -out developer.csr \
  -subj "/CN=fnOS Development/O=fnOS/OU=P1"
```

没有证书或想跳过签名时：`make fpk NOSIGN=1`。`--nosign` 的包只适合本地安装测试，应用中心不接受。

### CI 自动出包

打 tag 时 `.github/workflows/ci.yml` 的 `release` job 会安装 fnpack 1.3.4，把仓库 Secrets 里的证书还原到 `certs/`，执行 `make fpk`，再将 `.fpk`、三个架构的二进制和 `checksums.txt` 一起挂到 Release。

证书只存在 Secrets 里（base64），不落仓库：

```bash
gh secret set FPK_KEY_B64  < <(base64 -w0 certs/developer.key)
gh secret set FPK_CERT_B64 < <(base64 -w0 certs/developer.crt)
```

没配置这两个 secret 时，CI 会打一条 warning 并跳过打包，二进制照常发布。换证书后重新执行上面两行即可，无需改 CI。

## 6. 排错

| 现象 | 排查 |
|---|---|
| 应用中心装完打不开 | `cat /var/apps/cn.losfer.ssh/var/ls-ssh.log` |
| 改端口后无法访问 | 确认 `etc/ls-ssh.conf` 与 `manifest service_port` 一致；`config_callback` 是否执行 |
| 启动失败：端口占用 | `ss -ltnp \| grep <端口>`，在应用中心改端口 |
| 本地会话连不上 | 系统设置里开启 SSH；确认 22 端口可达 |
| 卸载后数据还在 | 卸载时选了「保留数据」；重新卸载选「清除」或手动删 `var/` |
| 权限错误 | 包以 `run-as=package` 运行，`var/` 属主应为应用用户 |

## 7. 与 Docker 版的差异

| | Docker | FPK |
|---|---|---|
| 数据目录 | 卷 `/data` | `$TRIM_PKGVAR/data` |
| 本地会话目标 | `host.docker.internal` | `127.0.0.1` |
| 端口 | `-p 8420:8420` | 安装向导设置，系统托管 |
| 停启 | `docker restart` | 应用中心 / `cmd/main` |
| 密码初始化 | 首次访问页面设置 | 安装向导写入 |
