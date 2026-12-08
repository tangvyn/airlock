# Airlock — 多 AI 工具通用静态 ISP 隔离入口

[English](README.md) | **简体中文**

**Airlock** 是一款面向 Windows 10/11 (x64) 的极简桌面隔离网关客户端（`Wails v2` + `Go` + `React` + `WinDivert 2.2` + `mihomo`）。

Airlock 为 **Antigravity、Codex、Claude、VS Code、Cursor 及自定义程序**分别配置出口，支持多工具并发运行。每个环境可绑定静态 ISP、使用前置订阅，或按域名分流。顶栏的隔离登录浏览器跟随当前环境的路由配置。Airlock 绑定物理网卡，不修改 Windows 系统代理，也不创建全局 TUN 网卡。

---

## 核心特性

- **多 AI 工具通用隔离气闸（3 种启动类型 `AppKind`）**：
  - `electron`（Antigravity / VS Code / Codex 桌面端 / Claude Desktop / Cursor）：`WinDivert` 进程树拦截 + 代理环境变量注入 + Chromium 防 DNS 泄漏/禁 QUIC 参数 + `.lnk` 快捷方式插件参数导入 + 单实例防绕行检测 + 可选独立 `--user-data-dir`。
  - **环境内域名分流**：例如，VS Code 使用香港静态 ISP，OpenAI / Codex 域名使用美国静态 ISP。mihomo 根据环境入口和域名匹配子规则，未命中的流量走该环境的默认出口。选择「默认直连（仅分流域名走代理）」须至少启用一条有效规则，此时未命中的公网请求经物理网卡直连。已连接时可保存分流规则并重载通道，保留应用窗口。
  - `cli_terminal`（Codex CLI / Claude Code CLI / 通用隔离终端）：通过独立控制台拉起 `pwsh.exe` / `powershell.exe`（绝不复用 `wt.exe` 以防脱离 PID 追踪），支持多开终端、自定义工作目录与启动命令，严禁注入浏览器参数。
  - `generic_exe`（原生客户端 / 自定义 `.exe`）：纯进程树拦截 + 代理环境变量注入 + 原样透传附加参数。
- **与现有代理软件共存**：
  - 绝不修改 Windows 系统代理注册表，绝不创建系统级 TUN 网卡；
  - 依据硬件总线与 `IfType` 自动识别真实物理默认网卡（支持热切换监听），使内置 `mihomo` 直连绕过第三方 TUN；
  - Electron 启动参数限制 Chromium 本地解析，应用代理环境变量包含 `ALL_PROXY=socks5h://127.0.0.1:端口`。透明转发遇到第三方 TUN 的 FakeIP（`198.18.0.0/15`）时，尝试从 TLS SNI 或 HTTP Host 识别目标域名。
- **内置链式代理与多源通用订阅（支持免静态 ISP 与并发分流）**：
  - 支持「前置代理订阅链式 → 静态 ISP 落地」「仅前置订阅代理直出（免静态 ISP）」「手动单节点 → 静态 ISP」「直连静态 ISP」四种接入方式；
  - 支持**不同应用绑定各自专属出口档案并发运行**（例如 Antigravity 走固定静态 ISP，而 Codex CLI / Cursor 走仅前置订阅代理或另一条专线），单一 `mihomo` 实例多端口隔离分流，互不干扰；
  - 兼容 Clash YAML、Base64 与常见 URI 分享链接（`ss` / `vmess` / `vless` / `trojan` / `hy2` / `socks5` / `http(s)`）；
  - 默认 `nameserver` 通过主出口查询。对指向其他出口的精确域名和域名后缀，生成器写入共享的 `nameserver-policy`；同一个 DNS 匹配项采用首条写入的策略。关键词规则仅参与流量分流。代理服务器自身域名使用单独的 `proxy-server-nameserver` 解析。
- **多隔离环境双栏轻工作台（中英双语界面）**：
  - 主窗口固定为 **900×640**（`DisableResize: true`），顶栏内置 `中 | EN` 语言切换器并同步联动 Windows 系统托盘菜单、状态提示与原生文件弹窗。左侧显示各环境的运行状态、绑定出口和进程数，底部可切换「专线与订阅管理」「系统与防泄漏设置」「诊断与实时日志」。右侧显示所选环境的体检结果与操作。
  - 顶栏「隔离浏览器」自动跟随当前选中隔离环境的绑定出口启动 OAuth 登录窗口。
- **单环境独立冻结与恢复**：
  - 点击「冻结/断开此环境」会先冻结该环境的 WinDivert 转发，再关闭其回环闸门上的连接。恢复时先打开闸门，再解除 WinDivert 冻结，应用可重新建立连接。整个过程无需重启共用的 mihomo；也可单独关闭该环境的受控进程。
- **高危「仅退出 Airlock」强二次文字确认**：
  - 仍有受控进程时，托盘退出弹窗列出各环境的进程数，推荐「关闭全部受控进程并安全退出」。展开「仅退出 Airlock（保留应用窗口不关闭）」后，需要输入 `我已确认` 才能执行（界面比对前会去除首尾空白）。此操作关闭 WinDivert 拦截句柄，停止 Airlock 启动的 mihomo，保留的窗口随之失去保护。
- **进程级透明劫持 + 全局断网冻结保护（Kill-Switch）**：
  - 全程 `CGO_ENABLED=0` 动态调用 `WinDivert 2.2` 与纯 Go `gVisor netstack`（`MTU=1400`，回包精确复用原接口 `IfIdx`/`SubIfIdx`）；
  - 使用普通桌面用户令牌以 `CREATE_SUSPENDED` 启动应用，登记根 PID 后再恢复执行。无法确认桌面令牌权限时会中止启动。遇到尚未登记的 PID 时即时回溯父进程链，PowerShell、Node.js 等通用运行时按受控进程树识别。
  - 有受控进程时，全局断开或运行监测触发冻结会进入 `FROZEN`，切断受控公网连接并保留窗口。连接状态下点击「全局断开」时若无受控进程，通道回到 `IDLE`。
- **安全与隐私**：
  - 持久化配置位于 `%APPDATA%\Airlock\config.json`，其中的 ISP 密码、UUID、订阅链接和手动节点 URI 由 Windows DPAPI 加密。mihomo 运行时使用独立的 `runtime-config.yaml`，其中包含连接所需的明文参数，停止 mihomo 时会清理该文件。
  - **隔离登录浏览器提示条说明**：打开隔离登录浏览器时若顶部出现 Chromium 原生提示条 `您使用的是不受支持的命令行标记: --host-resolver-rules=...`，属于 Airlock 强制阻断本地 DNS 泄漏的正常安全标志，无害且可随时点 `×` 关闭。

---

## 技术架构总览

以下示例使用「前置订阅 → 静态 ISP」链路。

```mermaid
flowchart LR
    AG["受控应用"] -->|显式代理| GATE["环境回环闸门"]
    GATE --> MH["本地 mihomo 实例"]
    BR["隔离登录浏览器"] -->|所选环境的代理入口| MH
    AG -->|透明拦截| WD["WinDivert 2.2<br/>(SOCKET + NETWORK outbound)"]
    WD -- "回环 & 私网非DNS" --> LAN["本地 RPC / Dev Server"]
    WD -- "FROZEN 断网冻结态" --> DROP["阻断受控公网流量"]
    WD -- "TCP(gVisor MTU=1400) / DNS 53" --> MH
    MH -- "绑定真实物理网卡 interface-name" --> UP["前置代理订阅 (url-test/fallback/select)"]
    UP -- "dialer-proxy" --> ISP["静态 ISP 落地节点"]
    ISP --> NET["目标公网"]
```

---

## 快速构建与运行

### 环境要求
- Windows 10 / 11 (x64)
- Go 1.27.4 或更高版本（最低版本由 `go.mod` 声明，构建时 `CGO_ENABLED=0`）
- Node.js 18.x、20.x 或 22 及以上（Vite 的版本要求见 `frontend/package-lock.json`），以及 [Wails v2 CLI](https://wails.io/)
- Microsoft Edge WebView2 Runtime（Windows 11 已自带）

### 1. 拉取固定版本并校验 SHA256 的运行依赖

脚本按固定版本下载并校验压缩包的 SHA256（`mihomo v1.19.34` 与 `WinDivert v2.2.2-A`）。若三项运行依赖均已存在，默认跳过下载；需要重新下载并校验时加 `-Force`。

```powershell
powershell -ExecutionPolicy Bypass -File scripts\fetch-deps.ps1
```

> **Windows Defender 提示**：由于 `WinDivert` 属于内核级网络拦截驱动，部分安全软件可能将其压缩包误报为 PUA/HackTool 导致拉取或解压失败。如遇拦截，请在「Windows 安全中心 → 病毒和威胁防护 → 管理设置 → 排除项」中添加项目目录（及发布后的程序运行目录），再重新运行上述脚本即可。

### 2. 构建打包

构建前在 PowerShell 运行 `Get-Process -Name Airlock -ErrorAction SilentlyContinue`。若列出进程，先保存受控应用中的工作，通过托盘「安全退出 Airlock」结束会话，再运行构建脚本。

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build.ps1
```

构建产物位于 `build\bin\`，开箱即用包含：
- `Airlock.exe`（默认嵌入 `requireAdministrator` 清单）
- `mihomo.exe`
- `WinDivert.dll`
- `WinDivert64.sys`

### 3. 启动

运行 `build\bin\Airlock.exe` 并通过 UAC 提权。在「专线与订阅管理」配置出口，然后点击顶栏「连接全部通道」。体检通过后，在左侧选择要启动的隔离环境。

### 4. 生成 Windows x64 安装包

准备好运行依赖和 NSIS 3，然后在项目根目录执行以下命令。[NSIS 下载](https://nsis.sourceforge.io/Download)

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build-installer.ps1
```

安装包生成在 `build\bin\Airlock-<版本>-windows-x64-setup.exe`。安装向导可选择目录，解包后会创建桌面与开始菜单快捷方式，并在 Windows「已安装的应用」中登记卸载项。卸载时保留用户配置。

使用便携版 NSIS 时可通过 `-MakeNsisPath` 指定 `makensis.exe`。如果已构建同版本的 Airlock，可通过 `-AppExe` 指定该可执行文件来跳过重新编译。

## 许可证

Airlock 源代码采用 [MIT 许可证](LICENSE)。第三方依赖适用各自的许可证。
