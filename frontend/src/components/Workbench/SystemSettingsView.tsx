import { useLanguage } from '../../i18n/Language';
import { useEffect, useState } from 'react';
import { ExternalLink, FolderSearch, GlobeLock, RefreshCw, ShieldCheck } from 'lucide-react';
import {
  BrowseBrowserExe,
  CreateDesktopShortcut,
  ListInstalledBrowsers,
  SaveSettings,
  SetElevatedShortcut,
} from '../../wailsjs/go/main/App';
import { browser, config, network } from '../../wailsjs/go/models';

interface SystemSettingsViewProps {
  cfg: config.ConfigView;
  elevatedEnabled: boolean;
  onConfigUpdated: (next: config.ConfigView) => void;
  onRefreshAdapters: () => Promise<network.PhysicalAdapter[]>;
  onNotify: (msg: string, isError?: boolean) => void;
}

export function SystemSettingsView({
  cfg,
  elevatedEnabled,
  onConfigUpdated,
  onRefreshAdapters,
  onNotify,
}: SystemSettingsViewProps) {
  const { t } = useLanguage();
  const s = cfg.settings;
  const targetApps = cfg.targetApps ?? [];

  const [customBrowserPath, setCustomBrowserPath] = useState(s.customBrowserPath || '');
  const [installedBrowsers, setInstalledBrowsers] = useState<browser.BrowserOption[]>([]);
  const [allowedProcsText, setAllowedProcsText] = useState((s.allowedChildProcesses ?? []).join(', '));
  const [physicalInterfaceMode, setPhysicalInterfaceMode] = useState(s.physicalInterfaceMode || 'auto');
  const [manualInterfaceName, setManualInterfaceName] = useState(s.manualInterfaceName || '');
  const [autoConnectOnLaunch, setAutoConnectOnLaunch] = useState(s.autoConnectOnLaunch);
  const [heartbeatIntervalSec, setHeartbeatIntervalSec] = useState(s.heartbeatIntervalSec || 30);

  const [adapters, setAdapters] = useState<network.PhysicalAdapter[]>([]);
  const [elevated, setElevated] = useState(elevatedEnabled);
  const [saving, setSaving] = useState(false);

  const isDirty =
    customBrowserPath.trim() !== (s.customBrowserPath || '').trim() ||
    allowedProcsText.trim() !== (s.allowedChildProcesses ?? []).join(', ').trim() ||
    physicalInterfaceMode !== (s.physicalInterfaceMode || 'auto') ||
    manualInterfaceName !== (s.manualInterfaceName || '') ||
    autoConnectOnLaunch !== s.autoConnectOnLaunch ||
    heartbeatIntervalSec !== (s.heartbeatIntervalSec || 30);

  const loadAdapters = async () => {
    try {
      const list = await onRefreshAdapters();
      setAdapters(list || []);
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  useEffect(() => {
    void loadAdapters();
    void ListInstalledBrowsers()
      .then((list) => setInstalledBrowsers(list || []))
      .catch(() => {});
  }, []);

  const handleBrowseBrowser = async () => {
    try {
      const p = await BrowseBrowserExe();
      if (p) setCustomBrowserPath(p);
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleSaveSettings = async () => {
    setSaving(true);
    try {
      const allowedList = allowedProcsText
        .split(/[\n,]+/)
        .map((x) => x.trim())
        .filter(Boolean);

      const agApp = targetApps.find(
        (a) => a.id === 'app_antigravity' || a.presetKey === 'antigravity',
      );
      const next = await SaveSettings(
        new config.AppSettings({
          antigravityPath: agApp?.exePath || s.antigravityPath || '',
          antigravityExtraArgs: agApp?.extraArgs || s.antigravityExtraArgs || '',
          customBrowserPath: customBrowserPath.trim(),
          useIsolatedDataDir: agApp?.useIsolatedDataDir ?? s.useIsolatedDataDir,
          isolatedDataDirPath: agApp?.isolatedDataDirPath || s.isolatedDataDirPath || '',
          allowedChildProcesses: allowedList,
          allowedDomains: s.allowedDomains ?? [],
          physicalInterfaceMode,
          manualInterfaceName,
          autoConnectOnLaunch,
          heartbeatIntervalSec,
          maskIpByDefault: s.maskIpByDefault,
        }),
      );
      onConfigUpdated(next);
      onNotify(t('系统与防泄漏设置已保存'));
    } catch (err) {
      onNotify(String(err), true);
    } finally {
      setSaving(false);
    }
  };

  const handleToggleElevated = async (enable: boolean) => {
    try {
      const res = await SetElevatedShortcut(enable);
      setElevated(res);
      onNotify(
        res ? t('已创建免 UAC 计划任务与桌面快捷方式（最小化静默启动）') : t('已关闭免 UAC 计划任务'),
      );
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleCreateStandardShortcut = async () => {
    try {
      const path = await CreateDesktopShortcut();
      onNotify(t('已创建桌面快捷方式：{0}', path));
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col bg-warm-bg">
      <div className="shrink-0 px-5 pt-4 pb-3 bg-warm-card border-b border-warm-border">
        <h2 className="text-base font-semibold text-warm-ink">{t('系统与防泄漏设置')}</h2>
        <p className="text-[11px] text-warm-muted mt-0.5">
          {t('物理网卡锁定、防绕行白名单、隔离登录浏览器与免 UAC 快捷启动（单应用路径请在左侧栏对应环境的齿轮按钮配置）')}
        </p>
      </div>

      <div className="flex-1 min-h-0 overflow-y-auto px-5 py-4 text-xs">
        <div className="max-w-[680px] w-full mx-auto space-y-3">
          {/* Physical NIC & Heartbeat */}
          <div className="rounded-2xl bg-white border border-warm-border p-4 flex flex-col gap-3">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-warm-ink">{t('物理默认网卡与巡检策略')}</span>
              <button
                type="button"
                onClick={loadAdapters}
                className="inline-flex items-center gap-1 text-[11px] text-warm-muted hover:text-warm-ink"
              >
                <RefreshCw className="w-3 h-3" />
                {t('刷新网卡')}
              </button>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('物理网卡绑定模式')}</span>
                <select
                  value={physicalInterfaceMode}
                  onChange={(e) => setPhysicalInterfaceMode(e.target.value)}
                  className="rounded-lg border border-warm-border px-2.5 py-1.5 bg-white"
                >
                  <option value="auto">{t('自动识别物理默认网卡（推荐）')}</option>
                  <option value="manual">{t('手动指定物理网卡')}</option>
                </select>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('运行心跳巡检周期（秒）')}</span>
                <input
                  type="number"
                  min={10}
                  value={heartbeatIntervalSec}
                  onChange={(e) => setHeartbeatIntervalSec(Number(e.target.value) || 30)}
                  className="rounded-lg border border-warm-border px-2.5 py-1.5 font-mono"
                />
              </label>
            </div>

            {physicalInterfaceMode === 'manual' && (
              <select
                value={manualInterfaceName}
                onChange={(e) => setManualInterfaceName(e.target.value)}
                className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 bg-white"
              >
                <option value="">{t('请选择物理网卡...')}</option>
                {adapters.map((a) => (
                  <option key={a.ifIndex} value={a.friendlyName}>
                    [{a.kind}] {a.friendlyName} ({a.ipv4})
                  </option>
                ))}
              </select>
            )}

            <label className="inline-flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={autoConnectOnLaunch}
                onChange={(e) => setAutoConnectOnLaunch(e.target.checked)}
              />
              <span>{t('打开 Airlock 时自动连接并执行体检门禁')}</span>
            </label>
          </div>

          {/* Whitelist */}
          <div className="rounded-2xl bg-white border border-warm-border p-4 flex flex-col gap-2">
            <span className="font-semibold text-warm-ink">{t('高级放行子进程白名单')}</span>
            <p className="text-[11px] text-warm-muted">
              {t('逗号分隔可执行文件名；默认留空以保持最严格全树隔离（支持 0ms 父链瞬时捕获所有子进程）。')}
            </p>
            <input
              value={allowedProcsText}
              onChange={(e) => setAllowedProcsText(e.target.value)}
              placeholder={t('例如：my-local-sync.exe')}
              className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 font-mono text-[11px]"
            />
          </div>

          {/* Isolated Login Browser */}
          <div className="rounded-2xl bg-white border border-warm-border p-4 flex flex-col gap-2.5">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-warm-ink flex items-center gap-1.5">
                <GlobeLock className="w-3.5 h-3.5 text-warm-primary" />
                <span>{t('隔离登录浏览器')}</span>
              </span>
              {customBrowserPath.trim() && (
                <button
                  type="button"
                  onClick={() => setCustomBrowserPath('')}
                  className="text-[11px] text-warm-muted hover:text-warm-ink"
                >
                  {t('恢复自动检测')}
                </button>
              )}
            </div>

            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-warm-muted">{t('选择已安装浏览器（或手动指定路径）')}</span>
              <select
                value={
                  customBrowserPath.trim() === ''
                    ? '__auto__'
                    : installedBrowsers.some(
                          (b) => b.path.toLowerCase() === customBrowserPath.trim().toLowerCase(),
                        )
                      ? customBrowserPath.trim()
                      : '__custom__'
                }
                onChange={(e) => {
                  const v = e.target.value;
                  if (v === '__auto__') {
                    setCustomBrowserPath('');
                  } else if (v === '__custom__') {
                    void handleBrowseBrowser();
                  } else {
                    setCustomBrowserPath(v);
                  }
                }}
                className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 bg-white"
              >
                <option value="__auto__">
                  {installedBrowsers[0]
                    ? t('自动检测（默认：{0}）', installedBrowsers[0].name)
                    : t('自动检测')}
                </option>
                {installedBrowsers.map((b) => (
                  <option key={b.path} value={b.path}>
                    {b.name} — {b.path}
                  </option>
                ))}
                <option value="__custom__">{t('自定义浏览器可执行文件 (.exe)...')}</option>
              </select>
            </label>

            <div className="flex gap-1.5">
              <input
                value={customBrowserPath}
                onChange={(e) => setCustomBrowserPath(e.target.value)}
                placeholder={t('留空自动探测；或输入/浏览任意浏览器 .exe 路径')}
                className="flex-1 rounded-lg border border-warm-border px-2.5 py-1.5 font-mono text-[11px]"
              />
              <button
                type="button"
                onClick={() => void handleBrowseBrowser()}
                className="px-2.5 py-1.5 rounded-lg border border-warm-border hover:bg-stone-50 text-warm-ink shrink-0 inline-flex items-center gap-1"
              >
                <FolderSearch className="w-3.5 h-3.5" />
                <span>{t('浏览')}</span>
              </button>
            </div>

            <p className="text-[11px] text-warm-muted leading-relaxed">
              {t('顶栏点击「隔离浏览器」时将自动跟随当前选中隔离环境的绑定出口。若浏览器顶部出现')}
              <code className="mx-1 font-mono text-[10.5px]">--host-resolver-rules</code>
              {t('提示条，属正常防 DNS 泄漏安全策略标识，完全无害可直接关闭该提示条。')}
            </p>
          </div>

          {/* Elevated UAC & Shortcut */}
          <div className="rounded-2xl bg-white border border-warm-border p-4 flex flex-col gap-2.5">
            <span className="font-semibold text-warm-ink">{t('桌面快捷启动与免 UAC 提权')}</span>
            <div className="flex items-center justify-between gap-2 rounded-xl bg-warm-panel border border-warm-border px-3 py-2.5">
              <div className="min-w-0">
                <div className="font-medium text-warm-ink flex items-center gap-1.5">
                  <ShieldCheck className="w-3.5 h-3.5 text-emerald-700" />
                  <span>{t('免 UAC 高权限快捷方式')}</span>
                </div>
                <p className="text-[11px] text-warm-muted mt-0.5">
                  {t('通过本机 Windows 计划任务高权限静默启动，桌面双击不弹 UAC 与黑框')}
                </p>
              </div>
              <button
                type="button"
                onClick={() => void handleToggleElevated(!elevated)}
                className={`px-3 py-1.5 rounded-full text-[11px] font-semibold shrink-0 transition-colors ${
                  elevated
                    ? 'bg-emerald-600 hover:bg-emerald-700 text-white'
                    : 'bg-stone-200 hover:bg-stone-300 text-warm-ink'
                }`}
              >
                {elevated ? t('已开启 · 点击关闭') : t('一键开启')}
              </button>
            </div>

            <button
              type="button"
              onClick={handleCreateStandardShortcut}
              className="inline-flex items-center justify-center gap-1.5 w-full py-2 rounded-xl border border-warm-border bg-white hover:bg-stone-50 text-warm-ink font-medium"
            >
              <ExternalLink className="w-3.5 h-3.5" />
              <span>{t('创建普通桌面快捷方式 (Airlock.lnk)')}</span>
            </button>
          </div>
        </div>
      </div>

      {/* Persistent Save Bar */}
      <div className="shrink-0 px-5 py-2.5 bg-white border-t border-warm-border flex items-center justify-between gap-2">
        <span className={`text-[11px] ${isDirty ? 'text-amber-700 font-medium' : 'text-warm-muted'}`}>
          {isDirty ? t('有未保存的系统设置更改') : t('全部系统设置已保存')}
        </span>
        <button
          type="button"
          disabled={saving}
          onClick={() => void handleSaveSettings()}
          className="px-4 py-1.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-xs font-semibold shadow-xs disabled:opacity-60"
        >
          {saving ? t('保存中...') : t('保存系统设置')}
        </button>
      </div>
    </div>
  );
}
