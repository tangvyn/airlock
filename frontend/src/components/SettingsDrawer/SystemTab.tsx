import { useEffect, useRef, useState } from 'react';
import {
  AppWindow,
  Cpu,
  ExternalLink,
  FileUp,
  FolderOpen,
  FolderSearch,
  GlobeLock,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Star,
  Terminal,
  Trash2,
} from 'lucide-react';
import {
  AutoDetectAppExe,
  BrowseAndImportShortcutForApp,
  BrowseAppExe,
  BrowseBrowserExe,
  BrowseWorkDir,
  CreateDesktopShortcut,
  DeleteTargetApp,
  GetAppPresets,
  ImportShortcutAutoForApp,
  ListAvailableShells,
  ListInstalledBrowsers,
  SaveSettings,
  SaveTargetApp,
  SetActiveApp,
  SetElevatedShortcut,
} from '../../wailsjs/go/main/App';
import { browser, config, network, process as processModels } from '../../wailsjs/go/models';

interface SystemTabProps {
  cfg: config.ConfigView;
  focusAppId?: string | null;
  elevatedEnabled: boolean;
  onConfigUpdated: (next: config.ConfigView) => void;
  onRefreshAdapters: () => Promise<network.PhysicalAdapter[]>;
  onNotify: (msg: string, isError?: boolean) => void;
}

interface AppDraft {
  id: string;
  name: string;
  presetKey: string;
  kind: string;
  profileId: string;
  exePath: string;
  extraArgs: string;
  workDir: string;
  startupCommand: string;
  useIsolatedDataDir: boolean;
  isolatedDataDirPath: string;
  checkSingleInstance: boolean;
  enabled: boolean;
}

function appToDraft(app?: config.TargetApp): AppDraft {
  if (!app) {
    return {
      id: '',
      name: '自定义应用',
      presetKey: 'custom',
      kind: 'generic_exe',
      profileId: '',
      exePath: '',
      extraArgs: '',
      workDir: '',
      startupCommand: '',
      useIsolatedDataDir: false,
      isolatedDataDirPath: '',
      checkSingleInstance: false,
      enabled: true,
    };
  }
  return {
    id: app.id || '',
    name: app.name || '',
    presetKey: app.presetKey || 'custom',
    kind: app.kind || 'generic_exe',
    profileId: app.profileId || '',
    exePath: app.exePath || '',
    extraArgs: app.extraArgs || '',
    workDir: app.workDir || '',
    startupCommand: app.startupCommand || '',
    useIsolatedDataDir: Boolean(app.useIsolatedDataDir),
    isolatedDataDirPath: app.isolatedDataDirPath || '',
    checkSingleInstance: Boolean(app.checkSingleInstance),
    enabled: app.enabled !== false,
  };
}

export function SystemTab({
  cfg,
  focusAppId,
  elevatedEnabled,
  onConfigUpdated,
  onRefreshAdapters,
  onNotify,
}: SystemTabProps) {
  const s = cfg.settings;
  const targetApps = cfg.targetApps ?? [];
  const initialSelected =
    (focusAppId && targetApps.find((a) => a.id === focusAppId)?.id) ||
    cfg.activeAppId ||
    targetApps[0]?.id ||
    '';

  const [selectedAppId, setSelectedAppId] = useState<string>(initialSelected);
  const [draftApp, setDraftApp] = useState<AppDraft>(() =>
    appToDraft(targetApps.find((a) => a.id === initialSelected) ?? targetApps[0]),
  );
  const [showPresetPicker, setShowPresetPicker] = useState(false);
  const [presets, setPresets] = useState<config.AppPreset[]>([]);
  const [shells, setShells] = useState<processModels.ShellOption[]>([]);
  const [suggestedShortcut, setSuggestedShortcut] = useState<processModels.ShortcutInfo | null>(null);
  const [highlightEditor, setHighlightEditor] = useState(false);
  const editorRef = useRef<HTMLDivElement>(null);

  const [customBrowserPath, setCustomBrowserPath] = useState(s.customBrowserPath || '');
  const [installedBrowsers, setInstalledBrowsers] = useState<browser.BrowserOption[]>([]);
  const [allowedProcsText, setAllowedProcsText] = useState((s.allowedChildProcesses ?? []).join(', '));
  const [physicalInterfaceMode, setPhysicalInterfaceMode] = useState(s.physicalInterfaceMode || 'auto');
  const [manualInterfaceName, setManualInterfaceName] = useState(s.manualInterfaceName || '');
  const [autoConnectOnLaunch, setAutoConnectOnLaunch] = useState(s.autoConnectOnLaunch);
  const [heartbeatIntervalSec, setHeartbeatIntervalSec] = useState(s.heartbeatIntervalSec || 30);

  const [adapters, setAdapters] = useState<network.PhysicalAdapter[]>([]);
  const [elevated, setElevated] = useState(elevatedEnabled);
  const [savingApp, setSavingApp] = useState(false);
  const [savingSettings, setSavingSettings] = useState(false);

  const savedSelectedApp =
    selectedAppId === '__new__' ? undefined : targetApps.find((a) => a.id === selectedAppId);

  const isAppDirty =
    selectedAppId === '__new__' ||
    (savedSelectedApp
      ? draftApp.name.trim() !== savedSelectedApp.name.trim() ||
        draftApp.kind !== savedSelectedApp.kind ||
        draftApp.profileId !== (savedSelectedApp.profileId || '') ||
        draftApp.exePath.trim() !== (savedSelectedApp.exePath || '').trim() ||
        draftApp.extraArgs.trim() !== (savedSelectedApp.extraArgs || '').trim() ||
        draftApp.workDir.trim() !== (savedSelectedApp.workDir || '').trim() ||
        draftApp.startupCommand.trim() !== (savedSelectedApp.startupCommand || '').trim() ||
        draftApp.useIsolatedDataDir !== savedSelectedApp.useIsolatedDataDir ||
        draftApp.isolatedDataDirPath.trim() !== (savedSelectedApp.isolatedDataDirPath || '').trim() ||
        draftApp.checkSingleInstance !== savedSelectedApp.checkSingleInstance ||
        draftApp.enabled !== savedSelectedApp.enabled
      : false);

  const isGlobalDirty =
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
    void GetAppPresets()
      .then((list) => setPresets(list || []))
      .catch(() => {});
    void ListAvailableShells()
      .then((list) => setShells(list || []))
      .catch(() => {});
  }, []);

  // Focus target conflicting app when navigated from InstanceConflictModal
  useEffect(() => {
    if (!focusAppId) return;
    const match = targetApps.find((a) => a.id === focusAppId);
    if (!match) return;
    setSelectedAppId(match.id);
    setDraftApp(appToDraft(match));
    setHighlightEditor(true);
    const t1 = setTimeout(() => {
      editorRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    }, 60);
    const t2 = setTimeout(() => setHighlightEditor(false), 2400);
    return () => {
      clearTimeout(t1);
      clearTimeout(t2);
    };
  }, [focusAppId]);

  // Keep draft synchronized when selecting another Electron app without extraArgs -> probe shortcut suggestion
  useEffect(() => {
    setSuggestedShortcut(null);
    if (draftApp.kind !== 'electron' || !draftApp.id || draftApp.extraArgs.trim() !== '') {
      return;
    }
    let cancelled = false;
    void ImportShortcutAutoForApp(draftApp.id)
      .then((sc) => {
        if (cancelled || !sc || (!sc.arguments && !sc.targetPath)) return;
        const hasArgs = Boolean(sc.arguments && sc.arguments.trim());
        const diffTarget =
          Boolean(sc.targetPath) &&
          Boolean(draftApp.exePath) &&
          sc.targetPath.toLowerCase() !== draftApp.exePath.toLowerCase();
        if (hasArgs || diffTarget) {
          setSuggestedShortcut(sc);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [draftApp.id, draftApp.kind]);

  const selectApp = (app: config.TargetApp) => {
    setSelectedAppId(app.id);
    setDraftApp(appToDraft(app));
    setShowPresetPicker(false);
  };

  const persistAppDraft = async (nextDraft: AppDraft, successMsg: string) => {
    if (!nextDraft.name.trim()) {
      onNotify('应用名称不能为空', true);
      return null;
    }
    setSavingApp(true);
    try {
      const prevIds = new Set(targetApps.map((a) => a.id));
      const payload = new config.TargetApp({
        id: nextDraft.id,
        name: nextDraft.name.trim(),
        presetKey: nextDraft.presetKey || 'custom',
        kind: nextDraft.kind,
        profileId: nextDraft.profileId || '',
        exePath: nextDraft.exePath.trim(),
        extraArgs: nextDraft.extraArgs.trim(),
        workDir: nextDraft.workDir.trim(),
        startupCommand: nextDraft.startupCommand.trim(),
        useIsolatedDataDir: nextDraft.kind === 'electron' ? nextDraft.useIsolatedDataDir : false,
        isolatedDataDirPath:
          nextDraft.kind === 'electron' ? nextDraft.isolatedDataDirPath.trim() : '',
        checkSingleInstance:
          nextDraft.kind === 'cli_terminal' ? false : nextDraft.checkSingleInstance,
        enabled: nextDraft.enabled,
      });
      const nextCfg = await SaveTargetApp(payload);
      onConfigUpdated(nextCfg);

      const saved =
        (nextDraft.id && (nextCfg.targetApps ?? []).find((a) => a.id === nextDraft.id)) ||
        (nextCfg.targetApps ?? []).find((a) => !prevIds.has(a.id)) ||
        nextCfg.targetApps?.[nextCfg.targetApps.length - 1];
      if (saved) {
        setSelectedAppId(saved.id);
        setDraftApp(appToDraft(saved));
      }
      onNotify(successMsg);
      return nextCfg;
    } catch (err) {
      onNotify(String(err), true);
      return null;
    } finally {
      setSavingApp(false);
    }
  };

  const handleAddFromPreset = async (preset: config.AppPreset) => {
    let detected = '';
    try {
      detected = await AutoDetectAppExe(preset.presetKey);
    } catch {
      detected = '';
    }
    const nextDraft: AppDraft = {
      id: '',
      name: preset.name,
      presetKey: preset.presetKey,
      kind: preset.kind,
      profileId: '',
      exePath: detected || '',
      extraArgs: '',
      workDir: '',
      startupCommand: preset.defaultStartupCmd || '',
      useIsolatedDataDir: false,
      isolatedDataDirPath: '',
      checkSingleInstance: preset.checkSingleInstance,
      enabled: true,
    };
    const msg =
      preset.kind === 'cli_terminal'
        ? `已添加「${preset.name}」（隔离终端模式，可直接使用）`
        : detected
          ? `已添加「${preset.name}」并自动识别路径`
          : `已添加「${preset.name}」（暂未检测到路径，请点击「浏览」或导入 .lnk）`;
    const nextCfg = await persistAppDraft(nextDraft, msg);
    if (nextCfg) {
      setShowPresetPicker(false);
    }
  };

  const handleCreateCustomDraft = () => {
    setShowPresetPicker(false);
    setSelectedAppId('__new__');
    setDraftApp(appToDraft(undefined));
    setSuggestedShortcut(null);
  };

  const handleDeleteApp = async (app: config.TargetApp) => {
    if (targetApps.length <= 1) {
      onNotify('至少需要保留一个受控应用', true);
      return;
    }
    try {
      const nextCfg = await DeleteTargetApp(app.id);
      onConfigUpdated(nextCfg);
      const nextTarget =
        (nextCfg.targetApps ?? []).find((a) => a.id === nextCfg.activeAppId) ??
        nextCfg.targetApps?.[0];
      if (nextTarget) {
        setSelectedAppId(nextTarget.id);
        setDraftApp(appToDraft(nextTarget));
      }
      onNotify(`已删除受控应用「${app.name}」`);
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleSetDefaultApp = async (app: config.TargetApp) => {
    try {
      const nextCfg = await SetActiveApp(app.id);
      onConfigUpdated(nextCfg);
      onNotify(`已将「${app.name}」设为默认主入口`);
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleAutoDetectApp = async () => {
    try {
      const p = await AutoDetectAppExe(draftApp.presetKey || 'custom');
      if (!p) {
        onNotify('未在常见目录检测到该程序，请点击「浏览」或从 .lnk 导入', true);
        return;
      }
      setDraftApp((prev) => ({ ...prev, exePath: p }));
      onNotify(`已自动识别路径：${p}`);
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleBrowseAppExe = async () => {
    try {
      const p = await BrowseAppExe();
      if (p) setDraftApp((prev) => ({ ...prev, exePath: p }));
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleBrowseWorkDir = async () => {
    try {
      const p = await BrowseWorkDir();
      if (p) setDraftApp((prev) => ({ ...prev, workDir: p }));
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const applyShortcutInfo = async (sc: processModels.ShortcutInfo, toastPrefix: string) => {
    if (!sc || (!sc.targetPath && !sc.arguments)) return;
    const nextDraft: AppDraft = {
      ...draftApp,
      exePath: sc.targetPath || draftApp.exePath,
      extraArgs: sc.arguments || '',
    };
    setDraftApp(nextDraft);
    setSuggestedShortcut(null);
    const msg = nextDraft.extraArgs
      ? `${toastPrefix}并已自动保存（附加参数：${nextDraft.extraArgs}）`
      : `${toastPrefix}并已自动保存（该快捷方式无附加参数）`;
    await persistAppDraft(nextDraft, msg);
  };

  const handleImportShortcutAuto = async () => {
    try {
      const sc = await ImportShortcutAutoForApp(draftApp.id || '');
      await applyShortcutInfo(sc, '已从原有快捷方式导入');
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleBrowseShortcut = async () => {
    try {
      const sc = await BrowseAndImportShortcutForApp(draftApp.id || '');
      if (sc && (sc.targetPath || sc.arguments)) {
        await applyShortcutInfo(sc, '已从所选 .lnk 快捷方式导入');
      }
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleBrowseBrowser = async () => {
    try {
      const p = await BrowseBrowserExe();
      if (p) setCustomBrowserPath(p);
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const persistGlobalSettings = async (successMsg: string) => {
    setSavingSettings(true);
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
      onNotify(successMsg);
    } catch (err) {
      onNotify(String(err), true);
    } finally {
      setSavingSettings(false);
    }
  };

  const handleSaveAll = async () => {
    if (isAppDirty) {
      const savedCfg = await persistAppDraft(draftApp, '受控应用与系统设置已保存');
      if (!savedCfg) return;
      if (isGlobalDirty) {
        await persistGlobalSettings('受控应用与系统设置已保存');
      }
      return;
    }
    await persistGlobalSettings('应用与系统设置已保存');
  };

  const handleToggleElevated = async (enable: boolean) => {
    try {
      const res = await SetElevatedShortcut(enable);
      setElevated(res);
      onNotify(
        res ? '已创建免 UAC 计划任务与桌面快捷方式（最小化静默启动）' : '已关闭免 UAC 计划任务',
      );
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleCreateStandardShortcut = async () => {
    try {
      const path = await CreateDesktopShortcut();
      onNotify(`已创建桌面快捷方式：${path}`);
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const anyDirty = isAppDirty || isGlobalDirty;
  const anySaving = savingApp || savingSettings;

  return (
    <div className="flex flex-col gap-3 text-xs">
      {/* Managed Target Apps Section */}
      <div className="rounded-2xl bg-white border border-warm-border p-3.5 flex flex-col gap-2.5">
        <div className="flex items-center justify-between gap-2">
          <span className="font-semibold text-warm-ink">受控应用管理（多 AI 工具通用隔离）</span>
          <span className="text-[10.5px] text-warm-muted">支持按应用分流不同出口</span>
        </div>

        {/* Compact Managed Apps List */}
        <div className="flex flex-col gap-1.5">
          {targetApps.map((app) => {
            const isSelected = selectedAppId === app.id;
            const isDefault = cfg.activeAppId === app.id;
            return (
              <div
                key={app.id}
                onClick={() => selectApp(app)}
                className={`flex items-center justify-between gap-2 px-2.5 py-2 rounded-xl border cursor-pointer transition-all ${
                  isSelected
                    ? 'bg-red-50/60 border-warm-primary/60'
                    : 'bg-warm-panel/60 border-warm-border hover:bg-stone-100/70'
                }`}
              >
                <div className="flex items-center gap-2 min-w-0">
                  <KindBadgeIcon kind={app.kind} />
                  <span className="font-medium text-warm-ink truncate">{app.name}</span>
                  <span className="text-[10px] px-1.5 py-0.5 rounded bg-white border border-warm-border text-warm-muted shrink-0">
                    {kindLabel(app.kind)}
                  </span>
                  {app.profileId && (
                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-blue-50 border border-blue-200 text-blue-700 truncate max-w-[92px]">
                      {resolveProfileBadge(app.profileId, cfg.profiles)}
                    </span>
                  )}
                  {!app.enabled && (
                    <span className="text-[10px] px-1.5 py-0.5 rounded bg-stone-200 text-stone-600 shrink-0">
                      已停用
                    </span>
                  )}
                </div>

                <div className="flex items-center gap-1 shrink-0">
                  {isDefault ? (
                    <span className="inline-flex items-center gap-0.5 text-[10.5px] px-2 py-0.5 rounded-full bg-amber-100 text-amber-800 font-medium">
                      <Star className="w-2.5 h-2.5 fill-amber-500 text-amber-500" />
                      默认
                    </span>
                  ) : (
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleSetDefaultApp(app);
                      }}
                      className="text-[10.5px] px-2 py-0.5 rounded-full bg-white border border-warm-border text-warm-muted hover:text-warm-ink hover:border-stone-300"
                    >
                      设为默认
                    </button>
                  )}

                  {targetApps.length > 1 && (
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleDeleteApp(app);
                      }}
                      title={`删除 ${app.name}`}
                      className="p-1 rounded-lg text-stone-400 hover:text-red-600 hover:bg-red-50 transition-colors"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  )}
                </div>
              </div>
            );
          })}
        </div>

        {/* Add Buttons */}
        <div className="flex flex-wrap gap-1.5">
          <button
            type="button"
            onClick={() => setShowPresetPicker((v) => !v)}
            className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-stone-100 hover:bg-stone-200 text-warm-ink font-medium"
          >
            <Sparkles className="w-3.5 h-3.5 text-warm-primary" />
            <span>+ 从预设一键添加（Codex / Claude / Cursor...）</span>
          </button>
          <button
            type="button"
            onClick={handleCreateCustomDraft}
            className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 text-warm-ink font-medium"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>自定义添加</span>
          </button>
        </div>

        {showPresetPicker && (
          <div className="rounded-xl bg-warm-panel border border-warm-border p-2.5 flex flex-col gap-1.5">
            <div className="text-[11px] font-medium text-warm-ink">选择常用 AI 工具预设快速添加：</div>
            <div className="grid grid-cols-1 gap-1.5">
              {presets.map((p) => (
                <button
                  key={p.presetKey}
                  type="button"
                  onClick={() => void handleAddFromPreset(p)}
                  className="flex items-center justify-between gap-2 text-left px-2.5 py-2 rounded-lg bg-white border border-warm-border hover:border-warm-primary/60 hover:bg-red-50/30 transition-colors"
                >
                  <div className="min-w-0">
                    <div className="font-medium text-warm-ink flex items-center gap-1.5">
                      <KindBadgeIcon kind={p.kind} />
                      <span>{p.name}</span>
                    </div>
                    <div className="text-[10.5px] text-warm-muted truncate mt-0.5">{p.description}</div>
                  </div>
                  <span className="text-[10.5px] px-2 py-0.5 rounded-full bg-stone-100 text-warm-ink shrink-0">
                    添加
                  </span>
                </button>
              ))}
            </div>
          </div>
        )}

        {/* Selected / Draft App Editor */}
        <div
          ref={editorRef}
          className={`rounded-xl border p-3 flex flex-col gap-2.5 transition-all ${
            highlightEditor
              ? 'bg-amber-50/40 border-amber-400 ring-2 ring-amber-300/60'
              : 'bg-warm-panel/50 border-warm-border'
          }`}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="font-semibold text-warm-ink">
              {selectedAppId === '__new__'
                ? '新建自定义受控应用'
                : `配置：${draftApp.name || '受控应用'}`}
            </span>
            <span
              className={`text-[10.5px] ${isAppDirty ? 'text-amber-700 font-medium' : 'text-warm-muted'}`}
            >
              {isAppDirty ? '有未保存的应用更改' : '已保存'}
            </span>
          </div>

          <div className="grid grid-cols-2 gap-2">
            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-warm-muted">应用名称</span>
              <input
                value={draftApp.name}
                onChange={(e) => setDraftApp((prev) => ({ ...prev, name: e.target.value }))}
                placeholder="如 Codex CLI / Cursor"
                className="rounded-lg border border-warm-border bg-white px-2.5 py-1.5 text-[11.5px]"
              />
            </label>

            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-warm-muted">启动类型</span>
              <select
                value={draftApp.kind}
                onChange={(e) => {
                  const nextKind = e.target.value;
                  setDraftApp((prev) => ({
                    ...prev,
                    kind: nextKind,
                    checkSingleInstance:
                      nextKind === 'cli_terminal'
                        ? false
                        : nextKind === 'electron'
                          ? true
                          : prev.checkSingleInstance,
                  }));
                }}
                className="rounded-lg border border-warm-border bg-white px-2 py-1.5 text-[11.5px]"
              >
                <option value="electron">Electron / Chromium 桌面端</option>
                <option value="cli_terminal">CLI 隔离终端</option>
                <option value="generic_exe">通用原生程序 (.exe)</option>
              </select>
            </label>
          </div>

          <label className="flex flex-col gap-1">
            <span className="text-[11px] text-warm-muted">
              专属出口档案（支持多应用并发走不同静态 ISP 或仅前置订阅；改后重连通道生效）
            </span>
            <select
              value={draftApp.profileId}
              onChange={(e) => setDraftApp((prev) => ({ ...prev, profileId: e.target.value }))}
              className="rounded-lg border border-warm-border bg-white px-2.5 py-1.5 text-[11.5px]"
            >
              <option value="">跟随主界面当前通道（默认）</option>
              <option value="__subscription_only__">仅前置订阅代理（免静态 ISP）</option>
              {(cfg.profiles ?? []).map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                  {p.regionTag ? ` · ${p.regionTag}` : ''}
                </option>
              ))}
            </select>
          </label>

          {draftApp.kind === 'electron' && (
            <>
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">程序可执行文件路径 (.exe，留空自动探测)</span>
                <div className="flex gap-1.5">
                  <input
                    value={draftApp.exePath}
                    onChange={(e) => setDraftApp((prev) => ({ ...prev, exePath: e.target.value }))}
                    placeholder="点击右侧自动探测、浏览或从 .lnk 导入"
                    className="flex-1 rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                  />
                  <button
                    type="button"
                    onClick={() => void handleAutoDetectApp()}
                    className="px-2.5 py-1.5 rounded-lg bg-stone-100 hover:bg-stone-200 text-warm-ink shrink-0"
                  >
                    自动探测
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleBrowseAppExe()}
                    className="p-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 shrink-0"
                    title="浏览选择 exe"
                  >
                    <FolderSearch className="w-4 h-4" />
                  </button>
                </div>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">
                  附加启动参数（支持扩展 / 插件 / 调试参数，自动过滤冲突代理项）
                </span>
                <input
                  value={draftApp.extraArgs}
                  onChange={(e) => setDraftApp((prev) => ({ ...prev, extraArgs: e.target.value }))}
                  placeholder="例如：--remote-debugging-port=0"
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                />
              </label>

              <div className="flex flex-wrap gap-1.5">
                <button
                  type="button"
                  onClick={() => void handleImportShortcutAuto()}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-stone-100 hover:bg-stone-200 text-warm-ink font-medium"
                >
                  <Sparkles className="w-3.5 h-3.5 text-warm-primary" />
                  <span>从原有快捷方式导入路径与参数</span>
                </button>
                <button
                  type="button"
                  onClick={() => void handleBrowseShortcut()}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 text-warm-ink"
                >
                  <FileUp className="w-3.5 h-3.5" />
                  <span>选择 .lnk 文件</span>
                </button>
              </div>

              {suggestedShortcut && (
                <div className="rounded-xl bg-amber-50 border border-amber-200 p-2.5 flex flex-col gap-1.5 text-[11px] text-amber-900">
                  <div className="font-medium">
                    检测到对应快捷方式包含自定义参数或目标，建议导入以保持插件生效：
                  </div>
                  <div className="font-mono text-[10.5px] text-amber-800 break-all">
                    {suggestedShortcut.shortcutPath}
                    {suggestedShortcut.arguments ? ` (${suggestedShortcut.arguments})` : ''}
                  </div>
                  <button
                    type="button"
                    onClick={() =>
                      void applyShortcutInfo(suggestedShortcut, '已填入快捷方式路径与参数')
                    }
                    className="self-start px-2.5 py-1 rounded-lg bg-amber-600 hover:bg-amber-700 text-white font-medium"
                  >
                    一键填入并保存
                  </button>
                </div>
              )}

              <label className="inline-flex items-center gap-2 cursor-pointer pt-0.5">
                <input
                  type="checkbox"
                  checked={draftApp.useIsolatedDataDir}
                  onChange={(e) =>
                    setDraftApp((prev) => ({ ...prev, useIsolatedDataDir: e.target.checked }))
                  }
                />
                <span>启用独立数据目录（--user-data-dir，适合多账号/免冲突并存）</span>
              </label>

              {draftApp.useIsolatedDataDir && (
                <input
                  value={draftApp.isolatedDataDirPath}
                  onChange={(e) =>
                    setDraftApp((prev) => ({ ...prev, isolatedDataDirPath: e.target.value }))
                  }
                  placeholder="留空由 Airlock 自动分配独立配置目录"
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                />
              )}

              <label className="inline-flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={draftApp.checkSingleInstance}
                  onChange={(e) =>
                    setDraftApp((prev) => ({ ...prev, checkSingleInstance: e.target.checked }))
                  }
                />
                <span>启动前检测非隔离同名实例冲突（推荐）</span>
              </label>
            </>
          )}

          {draftApp.kind === 'cli_terminal' && (
            <>
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">
                  终端 Shell（独立控制台拉起，严禁 wt.exe；支持并开多终端且不注浏览器参数）
                </span>
                <select
                  value={
                    draftApp.exePath.trim() === ''
                      ? ''
                      : shells.some((sh) => sh.path.toLowerCase() === draftApp.exePath.trim().toLowerCase())
                        ? draftApp.exePath.trim()
                        : '__custom__'
                  }
                  onChange={(e) => {
                    const v = e.target.value;
                    if (v === '__custom__') {
                      void handleBrowseAppExe();
                    } else {
                      setDraftApp((prev) => ({ ...prev, exePath: v }));
                    }
                  }}
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5"
                >
                  <option value="">
                    自动首选（{shells[0]?.name || 'pwsh.exe / powershell.exe'}）
                  </option>
                  {shells.map((sh) => (
                    <option key={sh.path} value={sh.path}>
                      {sh.name} — {sh.path}
                    </option>
                  ))}
                  <option value="__custom__">手动选择 pwsh.exe / powershell.exe...</option>
                </select>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">默认工作目录（留空默认用户主目录）</span>
                <div className="flex gap-1.5">
                  <input
                    value={draftApp.workDir}
                    onChange={(e) => setDraftApp((prev) => ({ ...prev, workDir: e.target.value }))}
                    placeholder="例如：D:\Code\MyProject（若目录不存在将自动回落主目录）"
                    className="flex-1 rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                  />
                  <button
                    type="button"
                    onClick={() => void handleBrowseWorkDir()}
                    className="px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 text-warm-ink shrink-0 inline-flex items-center gap-1"
                  >
                    <FolderOpen className="w-3.5 h-3.5" />
                    <span>浏览</span>
                  </button>
                </div>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">
                  启动自动执行命令（原样透传，留空则仅打开隔离终端）
                </span>
                <input
                  value={draftApp.startupCommand}
                  onChange={(e) =>
                    setDraftApp((prev) => ({ ...prev, startupCommand: e.target.value }))
                  }
                  placeholder="例如：codex 或 claude"
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                />
              </label>
            </>
          )}

          {draftApp.kind === 'generic_exe' && (
            <>
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">程序可执行文件路径 (.exe)</span>
                <div className="flex gap-1.5">
                  <input
                    value={draftApp.exePath}
                    onChange={(e) => setDraftApp((prev) => ({ ...prev, exePath: e.target.value }))}
                    placeholder="输入或浏览原生程序 .exe 路径"
                    className="flex-1 rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                  />
                  <button
                    type="button"
                    onClick={() => void handleBrowseAppExe()}
                    className="px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 shrink-0 inline-flex items-center gap-1"
                  >
                    <FolderSearch className="w-3.5 h-3.5" />
                    <span>浏览</span>
                  </button>
                </div>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">
                  附加启动参数（原样透传，绝不注入浏览器参数）
                </span>
                <input
                  value={draftApp.extraArgs}
                  onChange={(e) => setDraftApp((prev) => ({ ...prev, extraArgs: e.target.value }))}
                  placeholder="选填命令行参数"
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                />
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">默认工作目录（选填）</span>
                <div className="flex gap-1.5">
                  <input
                    value={draftApp.workDir}
                    onChange={(e) => setDraftApp((prev) => ({ ...prev, workDir: e.target.value }))}
                    placeholder="留空默认程序所在目录"
                    className="flex-1 rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                  />
                  <button
                    type="button"
                    onClick={() => void handleBrowseWorkDir()}
                    className="px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 shrink-0 inline-flex items-center gap-1"
                  >
                    <FolderOpen className="w-3.5 h-3.5" />
                    <span>浏览</span>
                  </button>
                </div>
              </label>

              <label className="inline-flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={draftApp.checkSingleInstance}
                  onChange={(e) =>
                    setDraftApp((prev) => ({ ...prev, checkSingleInstance: e.target.checked }))
                  }
                />
                <span>启动前检测非隔离同名实例冲突</span>
              </label>
            </>
          )}

          <div className="flex items-center justify-between gap-2 pt-1 border-t border-warm-border/70">
            <label className="inline-flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={draftApp.enabled}
                onChange={(e) => setDraftApp((prev) => ({ ...prev, enabled: e.target.checked }))}
              />
              <span>启用该受控应用</span>
            </label>

            <button
              type="button"
              disabled={savingApp}
              onClick={() => void persistAppDraft(draftApp, `已保存受控应用「${draftApp.name}」`)}
              className="px-3 py-1 rounded-full bg-stone-900 hover:bg-stone-800 text-white text-[11px] font-medium disabled:opacity-60"
            >
              {savingApp ? '保存中...' : selectedAppId === '__new__' ? '保存新建应用' : '保存此应用'}
            </button>
          </div>
        </div>

        <label className="flex flex-col gap-1 pt-0.5">
          <span className="text-[11px] text-warm-muted">
            高级放行子进程白名单（逗号分隔，默认留空以保持最严格全树隔离）
          </span>
          <input
            value={allowedProcsText}
            onChange={(e) => setAllowedProcsText(e.target.value)}
            placeholder="例如：my-local-sync.exe"
            className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 font-mono text-[11px]"
          />
        </label>
      </div>

      {/* Isolated Login Browser Card */}
      <div className="rounded-2xl bg-white border border-warm-border p-3.5 flex flex-col gap-2.5">
        <div className="flex items-center justify-between">
          <span className="font-semibold text-warm-ink flex items-center gap-1.5">
            <GlobeLock className="w-3.5 h-3.5 text-warm-primary" />
            <span>隔离登录浏览器</span>
          </span>
          {customBrowserPath.trim() && (
            <button
              type="button"
              onClick={() => setCustomBrowserPath('')}
              className="text-[11px] text-warm-muted hover:text-warm-ink"
            >
              恢复自动检测
            </button>
          )}
        </div>

        <label className="flex flex-col gap-1">
          <span className="text-[11px] text-warm-muted">选择已安装浏览器（或手动指定路径）</span>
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
              自动检测{installedBrowsers[0] ? `（默认：${installedBrowsers[0].name}）` : ''}
            </option>
            {installedBrowsers.map((b) => (
              <option key={b.path} value={b.path}>
                {b.name} — {b.path}
              </option>
            ))}
            <option value="__custom__">自定义浏览器可执行文件 (.exe)...</option>
          </select>
        </label>

        <div className="flex gap-1.5">
          <input
            value={customBrowserPath}
            onChange={(e) => setCustomBrowserPath(e.target.value)}
            placeholder="留空自动探测；或输入/浏览任意浏览器 .exe 路径"
            className="flex-1 rounded-lg border border-warm-border px-2.5 py-1.5 font-mono text-[11px]"
          />
          <button
            type="button"
            onClick={() => void handleBrowseBrowser()}
            className="px-2.5 py-1.5 rounded-lg border border-warm-border hover:bg-stone-50 text-warm-ink shrink-0 inline-flex items-center gap-1"
            title="浏览选择浏览器 .exe"
          >
            <FolderSearch className="w-3.5 h-3.5" />
            <span>浏览</span>
          </button>
        </div>

        <p className="text-[11px] text-warm-muted leading-relaxed">
          推荐使用 Chrome / Edge / Brave 等 Chromium 内核浏览器；切换不同浏览器时将自动分配独立临时配置目录。顶部若显示
          <code className="mx-1 font-mono text-[10.5px]">--host-resolver-rules</code>
          提示条属正常防 DNS 泄漏标识，安全无害可直接点 × 关闭。
        </p>
      </div>

      {/* Physical NIC & Heartbeat Card */}
      <div className="rounded-2xl bg-white border border-warm-border p-3.5 flex flex-col gap-2.5">
        <div className="flex items-center justify-between">
          <span className="font-semibold text-warm-ink">物理默认网卡与巡检策略</span>
          <button
            type="button"
            onClick={loadAdapters}
            className="inline-flex items-center gap-1 text-[11px] text-warm-muted hover:text-warm-ink"
          >
            <RefreshCw className="w-3 h-3" />
            刷新网卡
          </button>
        </div>

        <div className="grid grid-cols-2 gap-2">
          <label className="flex flex-col gap-1">
            <span className="text-[11px] text-warm-muted">物理网卡绑定模式</span>
            <select
              value={physicalInterfaceMode}
              onChange={(e) => setPhysicalInterfaceMode(e.target.value)}
              className="rounded-lg border border-warm-border px-2 py-1.5 bg-white"
            >
              <option value="auto">自动识别物理默认网卡（推荐）</option>
              <option value="manual">手动指定物理网卡</option>
            </select>
          </label>

          <label className="flex flex-col gap-1">
            <span className="text-[11px] text-warm-muted">运行心跳巡检周期（秒）</span>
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
            <option value="">请选择物理网卡...</option>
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
          <span>打开 Airlock 时自动连接并执行体检门禁</span>
        </label>
      </div>

      {/* Desktop Shortcut & Elevated Launch Card */}
      <div className="rounded-2xl bg-white border border-warm-border p-3.5 flex flex-col gap-2.5">
        <span className="font-semibold text-warm-ink">桌面快捷启动与免 UAC 提权</span>
        <div className="flex items-center justify-between gap-2 rounded-xl bg-warm-panel border border-warm-border px-3 py-2.5">
          <div className="min-w-0">
            <div className="font-medium text-warm-ink flex items-center gap-1.5">
              <ShieldCheck className="w-3.5 h-3.5 text-emerald-700" />
              <span>免 UAC 高权限快捷方式</span>
            </div>
            <p className="text-[11px] text-warm-muted mt-0.5">
              通过本机 Windows 计划任务高权限静默启动，桌面双击不弹 UAC 与黑框
            </p>
          </div>
          <button
            type="button"
            onClick={() => handleToggleElevated(!elevated)}
            className={`px-3 py-1.5 rounded-full text-[11px] font-semibold shrink-0 transition-colors ${
              elevated
                ? 'bg-emerald-600 hover:bg-emerald-700 text-white'
                : 'bg-stone-200 hover:bg-stone-300 text-warm-ink'
            }`}
          >
            {elevated ? '已开启 · 点击关闭' : '一键开启'}
          </button>
        </div>

        <button
          type="button"
          onClick={handleCreateStandardShortcut}
          className="inline-flex items-center justify-center gap-1.5 w-full py-2 rounded-xl border border-warm-border bg-white hover:bg-stone-50 text-warm-ink font-medium"
        >
          <ExternalLink className="w-3.5 h-3.5" />
          <span>创建普通桌面快捷方式 (Airlock.lnk)</span>
        </button>
      </div>

      {/* Sticky Footer */}
      <div className="sticky -bottom-3.5 -mx-3.5 px-4 py-2.5 mt-1 bg-white/95 backdrop-blur-xs border-t border-warm-border flex items-center justify-between gap-2 z-10">
        <span className={`text-[11px] ${anyDirty ? 'text-amber-700 font-medium' : 'text-warm-muted'}`}>
          {anyDirty ? '有未保存的设置更改' : '全部应用与系统设置已保存'}
        </span>
        <button
          type="button"
          disabled={anySaving}
          onClick={() => void handleSaveAll()}
          className="px-4 py-1.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-xs font-semibold shadow-xs disabled:opacity-60"
        >
          {anySaving ? '保存中...' : '保存系统设置'}
        </button>
      </div>
    </div>
  );
}

function kindLabel(kind: string): string {
  switch (kind) {
    case 'cli_terminal':
      return 'CLI 终端';
    case 'electron':
      return 'Electron';
    default:
      return '原生程序';
  }
}

function resolveProfileBadge(profileId: string, profiles: config.ProfileView[]): string {
  if (profileId === '__subscription_only__') {
    return '仅前置订阅';
  }
  const found = (profiles ?? []).find((p) => p.id === profileId);
  return found ? found.name : '自定义出口';
}

function KindBadgeIcon({ kind }: { kind: string }) {
  switch (kind) {
    case 'cli_terminal':
      return <Terminal className="w-3.5 h-3.5 text-emerald-700 shrink-0" />;
    case 'electron':
      return <AppWindow className="w-3.5 h-3.5 text-warm-primary shrink-0" />;
    default:
      return <Cpu className="w-3.5 h-3.5 text-stone-600 shrink-0" />;
  }
}
