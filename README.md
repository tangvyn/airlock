# Airlock — Process-Level Static ISP Isolation Gateway for Windows AI Tools

**English** | [简体中文](README.zh-CN.md)

**Airlock** is a minimal desktop network isolation gateway for Windows 10/11 (x64), built with `Wails v2`, `Go`, `React`, `WinDivert 2.2`, and `mihomo`.

Airlock configures dedicated egress routes per application for **Antigravity, Codex, Claude, VS Code, Cursor, and custom programs**, allowing multiple AI tools to run concurrently in isolation. Each environment can bind to a Static ISP profile, use an upstream subscription, or route traffic by domain. Its header-launched Isolated Login Browser automatically follows the active environment's routing configuration. Airlock binds directly to your physical network adapter without modifying Windows system proxy settings or creating a global TUN interface.

---

## Key Features

- **Universal Isolation Gateway for AI Tools (3 Launch Modes: `AppKind`)**:
  - `electron` (Antigravity / VS Code / Codex Desktop / Claude Desktop / Cursor): `WinDivert` process-tree interception + proxy environment variable injection + Chromium anti-DNS-leak / QUIC-disable flags + `.lnk` shortcut argument import + single-instance anti-bypass detection + optional isolated `--user-data-dir`.
  - **Per-Environment Domain Sub-Routing**: For example, run VS Code over a Hong Kong Static ISP while routing OpenAI / Codex domains through a US Static ISP. `mihomo` matches domain sub-rules against each environment's dedicated listener, falling back to the environment's default exit for unmatched traffic. Choosing **Direct by default (proxy matched domains only)** requires at least 1 enabled rule and sends unmatched public traffic directly through the physical NIC. Domain routing changes can be saved and smoothly hot-reloaded while connected without restarting open apps.
  - `cli_terminal` (Codex CLI / Claude Code CLI / Isolated PowerShell): Launches `pwsh.exe` or `powershell.exe` in a dedicated console window (strictly avoiding `wt.exe` tab reuse so PID tree tracking never detaches), supporting multiple concurrent consoles, custom working directories, and startup commands without injecting browser flags.
  - `generic_exe` (native clients / custom `.exe` tools): Pure process-tree interception + proxy environment variable injection + pass-through extra arguments.
- **Clean Coexistence with Existing Proxy Clients**:
  - Never modifies the Windows system proxy registry keys and never creates a system-wide TUN adapter;
  - Automatically detects your real physical default NIC by hardware bus and `IfType` (with live route-change watching), enabling the built-in `mihomo` core to bypass third-party TUN adapters;
  - Chromium flags restrict local DNS resolution and environment variables include `ALL_PROXY=socks5h://127.0.0.1:<port>`. When transparent interception encounters third-party FakeIP addresses (`198.18.0.0/15`), Airlock recovers the target hostname from TLS SNI or HTTP Host headers.
- **Built-In Chained Proxy & Multi-Source Subscriptions (Subscription-Only & Multi-Exit Ready)**:
  - Supports 4 upstream modes: **Upstream Subscription → Static ISP**, **Subscription Only (no Static ISP required)**, **Manual Single Node → Static ISP**, and **Direct to Static ISP**;
  - Supports **running multiple apps concurrently on separate egress profiles** (for example, Antigravity on a dedicated Static ISP while Codex CLI or Cursor uses Subscription Only or another Static ISP) via per-environment listeners inside a single `mihomo` instance;
  - Compatible with Clash YAML, Base64 subscriptions, and common proxy URIs (`ss` / `vmess` / `vless` / `trojan` / `hy2` / `socks5` / `http(s)`);
  - Default DNS queries (`nameserver`) resolve through the primary exit. For exact domain and domain-suffix rules pointing to other exits, the generator emits aligned entries into `nameserver-policy` (first matching rule wins; keyword rules apply to traffic routing only), while proxy server hostnames resolve via a separate `proxy-server-nameserver`.
- **Two-Column Multi-Environment Workbench (Bilingual `中 | EN`)**:
  - Fixed **`900×640`** window (`DisableResize: true`) with an instant **`中 | EN`** toggle in the header synchronized with the Windows system tray menu, status tooltips, and native file/folder dialogs. The left sidebar displays live environment status, bound exit, and tracked process counts, plus bottom navigation for **Profiles & Subscriptions**, **System & Leak Protection**, and **Diagnostics & Logs**. The right canvas shows health checks and actions for the selected environment.
  - Clicking **Isolated browser** in the top header launches an isolated OAuth sign-in window routed through the currently selected environment's exit and domain sub-rules.
- **Per-Environment Independent Freeze & Resume**:
  - Freezing an environment blocks its `WinDivert` outbound forwarding first and closes connections on its isolated loopback gate second. Resuming reverses the order (opens the gate first, then unfreezes `WinDivert`) so apps reconnect cleanly without restarting the shared `mihomo` instance. You can also close all managed processes of a single environment independently.
- **High-Risk "Exit and Keep Apps Open" Double Confirmation**:
  - When managed processes are still running, quitting from the tray lists active environments and their process counts, recommending **Close managed processes and exit safely**. Expanding **Exit Airlock and keep apps open** requires typing `I confirm` (or `我已确认` in Chinese UI, trimmed before comparison). Confirming detaches `WinDivert` handles and stops `mihomo`, leaving the remaining windows unprotected.
- **Process-Level Transparent Interception + Global Kill-Switch**:
  - Pure `CGO_ENABLED=0` dynamic bindings to `WinDivert 2.2` and `gVisor netstack` (`MTU=1400`, preserving original `IfIdx`/`SubIfIdx` on return packets);
  - Launches apps with a standard non-elevated desktop user token using `CREATE_SUSPENDED`, registers the root PID before resuming execution, and aborts launch if desktop token privileges cannot be verified. Short-lived child processes are resolved in `0ms` via live parent-chain backtracking, while shared runtimes such as PowerShell and Node.js are tracked strictly within managed process trees;
  - If managed processes are active, clicking **Disconnect all** or failing a live health check switches the gateway into `FROZEN`, blocking outbound public traffic while keeping application windows open. Disconnecting with zero tracked processes returns directly to `IDLE`.
- **Security & Privacy**:
  - Persistent settings are stored in `%APPDATA%\Airlock\config.json`, with Static ISP passwords, UUIDs, subscription URLs, and manual node URIs encrypted via Windows DPAPI. `mihomo` runs using a separate runtime `runtime-config.yaml` that is cleaned up when `mihomo` stops.
  - **Isolated Browser Infobar Note**: Chromium may show an infobar mentioning `--host-resolver-rules=...` inside the Isolated Login Browser. Airlock applies this flag intentionally to block local DNS leaks; it is completely harmless and can be dismissed with `×`.

---

## Architecture Overview

The diagram below illustrates the **Upstream Subscription → Static ISP** routing chain:

```mermaid
flowchart LR
    AG["Managed App"] -->|Explicit Proxy| GATE["Environment Loopback Gate"]
    GATE --> MH["Local mihomo Instance"]
    BR["Isolated Login Browser"] -->|Selected Environment Proxy Port| MH
    AG -->|Transparent Interception| WD["WinDivert 2.2<br/>(SOCKET + NETWORK outbound)"]
    WD -- "Loopback & LAN (non-DNS)" --> LAN["Local RPC / Dev Server"]
    WD -- "FROZEN State" --> DROP["Block Managed Outbound Traffic"]
    WD -- "TCP (gVisor MTU=1400) / DNS 53" --> MH
    MH -- "Bound to Physical NIC (interface-name)" --> UP["Upstream Subscription (url-test/fallback/select)"]
    UP -- "dialer-proxy" --> ISP["Static ISP Exit Node"]
    ISP --> NET["Public Internet"]
```

---

## Quick Build & Run

### Prerequisites
- Windows 10 / 11 (x64)
- Go 1.27.4 or later (minimum version declared in `go.mod`; built with `CGO_ENABLED=0`)
- Node.js 18.x, 20.x, or 22+ (see `frontend/package-lock.json` for Vite requirements) and [Wails v2 CLI](https://wails.io/)
- Microsoft Edge WebView2 Runtime (pre-installed on Windows 11)

### 1. Fetch SHA256-Verified Runtime Dependencies

Downloads pinned versions of `mihomo v1.19.34` and `WinDivert v2.2.2-A` and verifies their SHA256 checksums. Skips downloading when all three runtime dependencies already exist; pass `-Force` to re-download and re-verify.

```powershell
powershell -ExecutionPolicy Bypass -File scripts\fetch-deps.ps1
```

> **Windows Defender Note**: Because `WinDivert` includes a kernel-level packet filter driver, some antivirus tools may flag the archive as PUA/HackTool during download or extraction. If blocked, add the project directory (and release output folder) under **Windows Security → Virus & threat protection → Manage settings → Exclusions**, then re-run the script.

### 2. Build Portable Binary

Before building, run `Get-Process -Name Airlock -ErrorAction SilentlyContinue` in PowerShell. If Airlock is running, save your work in managed apps and exit cleanly from the tray via **Safe exit Airlock** before building.

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build.ps1
```

Build artifacts are output to `build\bin\`:
- `Airlock.exe` (embeds a `requireAdministrator` manifest)
- `mihomo.exe`
- `WinDivert.dll`
- `WinDivert64.sys`

### 3. Launch

Run `build\bin\Airlock.exe` and approve the UAC elevation prompt. Configure your egress profiles under **Profiles & Subscriptions**, click **Connect all** in the top header, and launch any isolated environment from the left sidebar once checks pass.

### 4. Build Windows x64 Installer

With runtime dependencies fetched and **NSIS 3** installed ([Download NSIS](https://nsis.sourceforge.io/Download)), run from the repository root:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build-installer.ps1
```

The installer is generated at `build\bin\Airlock-<version>-windows-x64-setup.exe`. The wizard lets you choose the install directory, creates Desktop and Start Menu shortcuts, registers an entry under Windows **Installed Apps**, and preserves user configuration on uninstall.

If using portable NSIS, pass `-MakeNsisPath` pointing to `makensis.exe`. To package an already-built binary of matching version without rebuilding, pass `-AppExe build\bin\Airlock.exe`.

## License

Airlock source code is licensed under the [MIT License](LICENSE). Third-party components are subject to their respective licenses.
