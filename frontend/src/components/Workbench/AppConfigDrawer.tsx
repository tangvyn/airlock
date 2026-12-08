import { useLanguage } from '../../i18n/Language';
import { useEffect, useState } from 'react';
import { FileUp, FolderOpen, FolderSearch, Sparkles, Star, Trash2, X } from 'lucide-react';
import {
  AutoDetectAppExe,
  BrowseAndImportShortcutForApp,
  BrowseAppExe,
  BrowseWorkDir,
  DeleteTargetApp,
  ImportShortcutAutoForApp,
  ListAvailableShells,
  SaveTargetApp,
  SetActiveApp,
} from '../../wailsjs/go/main/App';
import { config, process as processModels } from '../../wailsjs/go/models';
import {
  DomainRoutesEditor,
  domainRulesToDrafts,
  draftsToDomainRules,
  normalizeDomainTextToArray,
  type DomainRouteDraft,
} from './DomainRoutesEditor';

interface AppConfigDrawerProps {
  open: boolean;
  app: config.TargetApp | null;
  cfg: config.ConfigView;
  gatewayStatus: string;
  canDelete: boolean;
  onClose: () => void;
  onConfigUpdated: (next: config.ConfigView, deletedNextAppId?: string) => void;
  onSmoothReload: () => Promise<void>;
  onNotify: (msg: string, isError?: boolean) => void;
}

interface AppDraft {
  id: string;
  name: string;
  presetKey: string;
  kind: string;
  profileId: string;
  domainRoutes: DomainRouteDraft[];
  exePath: string;
  extraArgs: string;
  workDir: string;
  startupCommand: string;
  useIsolatedDataDir: boolean;
  isolatedDataDirPath: string;
  checkSingleInstance: boolean;
  enabled: boolean;
}

function appToDraft(app?: config.TargetApp | null): AppDraft {
  if (!app) {
    return {
      id: '',
      name: '',
      presetKey: 'custom',
      kind: 'generic_exe',
      profileId: '',
      domainRoutes: [],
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
    domainRoutes: domainRulesToDrafts(app.domainRoutes),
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

function domainRoutesEqual(drafts: DomainRouteDraft[], saved?: config.DomainRouteRule[]): boolean {
  const normSaved = (saved ?? []).map((r) => ({
    name: r.name.trim(),
    targetProfileId: r.targetProfileId || '',
    enabled: Boolean(r.enabled),
    domains: r.domains ?? [],
  }));
  const normDraft = drafts.map((d) => ({
    name: d.name.trim() || '自定义分流',
    targetProfileId: d.targetProfileId || '',
    enabled: Boolean(d.enabled),
    domains: normalizeDomainTextToArray(d.domainsText),
  }));
  return JSON.stringify(normDraft) === JSON.stringify(normSaved);
}

export function AppConfigDrawer({
  open,
  app,
  cfg,
  gatewayStatus,
  canDelete,
  onClose,
  onConfigUpdated,
  onSmoothReload,
  onNotify,
}: AppConfigDrawerProps) {
  const { t } = useLanguage();
  const [draft, setDraft] = useState<AppDraft>(() => appToDraft(app));
  const [shells, setShells] = useState<processModels.ShellOption[]>([]);
  const [suggestedShortcut, setSuggestedShortcut] = useState<processModels.ShortcutInfo | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!open) return;
    setDraft(appToDraft(app));
    setSuggestedShortcut(null);
    void ListAvailableShells()
      .then((list) => setShells(list || []))
      .catch(() => {});
  }, [open, app?.id]);

  useEffect(() => {
    setSuggestedShortcut(null);
    if (!open || !app || app.kind !== 'electron' || !app.id || (app.extraArgs || '').trim() !== '') {
      return;
    }
    let cancelled = false;
    void ImportShortcutAutoForApp(app.id)
      .then((sc) => {
        if (cancelled || !sc || (!sc.arguments && !sc.targetPath)) return;
        const hasArgs = Boolean(sc.arguments && sc.arguments.trim());
        const diffTarget =
          Boolean(sc.targetPath) &&
          Boolean(app.exePath) &&
          sc.targetPath.toLowerCase() !== (app.exePath ?? '').toLowerCase();
        if (hasArgs || diffTarget) {
          setSuggestedShortcut(sc);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [open, app?.id]);

  if (!open || !app) return null;

  const domainDirty = !domainRoutesEqual(draft.domainRoutes, app.domainRoutes);
  const isDirty =
    draft.name.trim() !== app.name.trim() ||
    draft.kind !== app.kind ||
    draft.profileId !== (app.profileId || '') ||
    domainDirty ||
    draft.exePath.trim() !== (app.exePath || '').trim() ||
    draft.extraArgs.trim() !== (app.extraArgs || '').trim() ||
    draft.workDir.trim() !== (app.workDir || '').trim() ||
    draft.startupCommand.trim() !== (app.startupCommand || '').trim() ||
    draft.useIsolatedDataDir !== Boolean(app.useIsolatedDataDir) ||
    draft.isolatedDataDirPath.trim() !== (app.isolatedDataDirPath || '').trim() ||
    draft.checkSingleInstance !== Boolean(app.checkSingleInstance) ||
    draft.enabled !== (app.enabled !== false);

  const isDefault = cfg.activeAppId === app.id;
  const isConnected = gatewayStatus === 'READY' || gatewayStatus === 'RUNNING';
  const hasActiveDomainRules = draft.domainRoutes.some(
    (r) =>
      r.enabled &&
      normalizeDomainTextToArray(r.domainsText).length > 0 &&
      Boolean(r.targetProfileId),
  );

  const persistDraft = async (nextDraft: AppDraft, successMsg: string) => {
    if (!nextDraft.name.trim()) {
      onNotify(t('环境名称不能为空'), true);
      return;
    }
    const rulesChanged = !domainRoutesEqual(nextDraft.domainRoutes, app.domainRoutes);
    const directModeChanged =
      nextDraft.profileId !== (app.profileId || '') &&
      (nextDraft.profileId === '__direct_bypass__' || (app.profileId || '') === '__direct_bypass__');
    const needsSubRuleReload = rulesChanged || directModeChanged;
    setSaving(true);
    try {
      const payload = new config.TargetApp({
        id: nextDraft.id,
        name: nextDraft.name.trim(),
        presetKey: nextDraft.presetKey || 'custom',
        kind: nextDraft.kind,
        profileId: nextDraft.profileId || '',
        domainRoutes: draftsToDomainRules(nextDraft.domainRoutes),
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
      const updatedApp = (nextCfg.targetApps ?? []).find((a) => a.id === payload.id);
      if (updatedApp) {
        setDraft(appToDraft(updatedApp));
      }

      if (isConnected && needsSubRuleReload) {
        onNotify(t('已保存分流配置，正在平滑重载通道以热生效（应用无需重启）...'));
        try {
          await onSmoothReload();
          onNotify(t('已平滑应用最新分流规则（运行中的应用无需重启）'));
        } catch (reloadErr) {
          onNotify(t('配置已保存，但自动热重载失败：{0}', String(reloadErr)), true);
        }
      } else {
        onNotify(successMsg);
      }
    } catch (err) {
      onNotify(String(err), true);
    } finally {
      setSaving(false);
    }
  };

  const applyShortcutInfo = async (sc: processModels.ShortcutInfo, toastPrefix: string) => {
    if (!sc || (!sc.targetPath && !sc.arguments)) return;
    const nextDraft: AppDraft = {
      ...draft,
      exePath: sc.targetPath || draft.exePath,
      extraArgs: sc.arguments || '',
    };
    setDraft(nextDraft);
    setSuggestedShortcut(null);
    const msg = nextDraft.extraArgs
      ? t('{0}并已自动保存（附加参数：{1}）', toastPrefix, nextDraft.extraArgs)
      : t('{0}并已自动保存（该快捷方式无附加参数）', toastPrefix);
    await persistDraft(nextDraft, msg);
  };

  const handleDelete = async () => {
    if (!canDelete) {
      onNotify(t('至少需要保留一个隔离环境'), true);
      return;
    }
    try {
      const nextCfg = await DeleteTargetApp(app.id);
      const nextTarget =
        (nextCfg.targetApps ?? []).find((a) => a.id === nextCfg.activeAppId) ??
        nextCfg.targetApps?.[0];
      onConfigUpdated(nextCfg, nextTarget?.id);
      onNotify(t('已删除隔离环境「{0}」', t(app.name)));
      onClose();
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-black/25 backdrop-blur-[1px]">
      <div className="w-full max-w-[460px] h-full bg-warm-bg border-l border-warm-border shadow-2xl flex flex-col">
        <div className="shrink-0 px-4 py-3 bg-white border-b border-warm-border flex items-center justify-between gap-2">
          <div className="min-w-0">
            <h3 className="text-sm font-semibold text-warm-ink truncate">
              {t('配置隔离环境「{0}」', t(app.name))}
            </h3>
            <p className="text-[11px] text-warm-muted">{t('路径、插件域名子分流与数据隔离策略')}</p>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            {isDefault ? (
              <span className="inline-flex items-center gap-1 text-[10.5px] px-2 py-0.5 rounded-full bg-amber-100 text-amber-800 font-medium">
                <Star className="w-3 h-3 fill-amber-500 text-amber-500" />
                {t('默认入口')}
              </span>
            ) : (
              <button
                type="button"
                onClick={() => {
                  void SetActiveApp(app.id)
                    .then((nextCfg) => {
                      onConfigUpdated(nextCfg);
                      onNotify(t('已将「{0}」设为默认主入口', t(app.name)));
                    })
                    .catch((e) => onNotify(String(e), true));
                }}
                className="text-[10.5px] px-2 py-0.5 rounded-full border border-warm-border bg-white hover:bg-stone-50 text-warm-muted hover:text-warm-ink"
              >
                {t('设为默认')}
              </button>
            )}
            <button
              type="button"
              onClick={onClose}
              className="p-1.5 rounded-lg text-warm-muted hover:text-warm-ink hover:bg-stone-100"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        <div className="flex-1 min-h-0 overflow-y-auto p-4 space-y-3 text-xs">
          <div className="grid grid-cols-2 gap-2.5">
            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-warm-muted">{t('环境名称')}</span>
              <input
                value={draft.name}
                onChange={(e) => setDraft((p) => ({ ...p, name: e.target.value }))}
                className="rounded-lg border border-warm-border bg-white px-2.5 py-1.5 text-xs"
              />
            </label>

            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-warm-muted">{t('启动类型')}</span>
              <select
                value={draft.kind}
                onChange={(e) => {
                  const nextKind = e.target.value;
                  setDraft((p) => ({
                    ...p,
                    kind: nextKind,
                    checkSingleInstance:
                      nextKind === 'cli_terminal'
                        ? false
                        : nextKind === 'electron'
                          ? true
                          : p.checkSingleInstance,
                  }));
                }}
                className="rounded-lg border border-warm-border bg-white px-2 py-1.5 text-xs"
              >
                <option value="electron">{t('Electron / Chromium 桌面端')}</option>
                <option value="cli_terminal">{t('CLI 隔离终端')}</option>
                <option value="generic_exe">{t('通用原生程序 (.exe)')}</option>
              </select>
            </label>
          </div>

          <label className="flex flex-col gap-1">
            <span className="text-[11px] text-warm-muted">{t('环境默认出口线路')}</span>
            <select
              value={draft.profileId}
              onChange={(e) => setDraft((p) => ({ ...p, profileId: e.target.value }))}
              className="rounded-lg border border-warm-border bg-white px-2.5 py-1.5 text-xs"
            >
              <option value="">{t('跟随默认出口')}</option>
              <option value="__subscription_only__">{t('仅前置订阅代理（免静态 ISP）')}</option>
              <option value="__direct_bypass__" disabled={!hasActiveDomainRules}>
                {hasActiveDomainRules ? t('默认直连（仅分流域名走代理）') : t('默认直连（仅分流域名走代理 · 需先启用分流规则）')}
              </option>
              {(cfg.profiles ?? []).map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                  {p.regionTag ? ` · ${t(p.regionTag)}` : ''}
                </option>
              ))}
            </select>
          </label>

          {/* Per-Environment Domain Sub-Routing Editor */}
          <DomainRoutesEditor
            rules={draft.domainRoutes}
            profiles={cfg.profiles ?? []}
            appDefaultProfileId={draft.profileId || cfg.activeProfileId || ''}
            onChange={(nextRules) => setDraft((p) => ({ ...p, domainRoutes: nextRules }))}
          />

          {draft.kind === 'electron' && (
            <>
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('程序可执行文件路径 (.exe，留空自动探测)')}</span>
                <div className="flex gap-1.5">
                  <input
                    value={draft.exePath}
                    onChange={(e) => setDraft((p) => ({ ...p, exePath: e.target.value }))}
                    placeholder={t('点击自动探测、浏览或从 .lnk 导入')}
                    className="flex-1 rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      void AutoDetectAppExe(draft.presetKey || 'custom')
                        .then((p) => {
                          if (!p) {
                            onNotify(t('未在常见目录检测到该程序，请点击「浏览」或从 .lnk 导入'), true);
                            return;
                          }
                          setDraft((prev) => ({ ...prev, exePath: p }));
                          onNotify(t('已自动识别路径：{0}', p));
                        })
                        .catch((e) => onNotify(String(e), true));
                    }}
                    className="px-2.5 py-1.5 rounded-lg bg-stone-100 hover:bg-stone-200 text-warm-ink shrink-0"
                  >
                    {t('自动探测')}
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      void BrowseAppExe()
                        .then((p) => {
                          if (p) setDraft((prev) => ({ ...prev, exePath: p }));
                        })
                        .catch((e) => onNotify(String(e), true));
                    }}
                    className="p-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 shrink-0"
                    title={t('浏览选择 exe')}
                  >
                    <FolderSearch className="w-4 h-4" />
                  </button>
                </div>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">
                  {t('附加启动参数（支持扩展 / 调试参数，自动过滤冲突代理项）')}
                </span>
                <input
                  value={draft.extraArgs}
                  onChange={(e) => setDraft((p) => ({ ...p, extraArgs: e.target.value }))}
                  placeholder={t('例如：--remote-debugging-port=0')}
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                />
              </label>

              <div className="flex flex-wrap gap-1.5">
                <button
                  type="button"
                  onClick={() => {
                    void ImportShortcutAutoForApp(draft.id)
                      .then((sc) => applyShortcutInfo(sc, t('已从原有快捷方式导入')))
                      .catch((e) => onNotify(String(e), true));
                  }}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-stone-100 hover:bg-stone-200 text-warm-ink font-medium"
                >
                  <Sparkles className="w-3.5 h-3.5 text-warm-primary" />
                  <span>{t('从原有快捷方式导入')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => {
                    void BrowseAndImportShortcutForApp(draft.id)
                      .then((sc) => {
                        if (sc && (sc.targetPath || sc.arguments)) {
                          void applyShortcutInfo(sc, t('已从所选 .lnk 快捷方式导入'));
                        }
                      })
                      .catch((e) => onNotify(String(e), true));
                  }}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 text-warm-ink"
                >
                  <FileUp className="w-3.5 h-3.5" />
                  <span>{t('选择 .lnk 文件')}</span>
                </button>
              </div>

              {suggestedShortcut && (
                <div className="rounded-xl bg-amber-50 border border-amber-200 p-2.5 flex flex-col gap-1.5 text-[11px] text-amber-900">
                  <div className="font-medium">{t('检测到对应快捷方式，建议导入保持扩展生效：')}</div>
                  <div className="font-mono text-[10.5px] text-amber-800 break-all">
                    {suggestedShortcut.shortcutPath}
                    {suggestedShortcut.arguments ? ` (${suggestedShortcut.arguments})` : ''}
                  </div>
                  <button
                    type="button"
                    onClick={() => void applyShortcutInfo(suggestedShortcut, t('已填入快捷方式路径与参数'))}
                    className="self-start px-2.5 py-1 rounded-lg bg-amber-600 hover:bg-amber-700 text-white font-medium"
                  >
                    {t('一键填入并保存')}
                  </button>
                </div>
              )}

              <label className="inline-flex items-center gap-2 cursor-pointer pt-1">
                <input
                  type="checkbox"
                  checked={draft.useIsolatedDataDir}
                  onChange={(e) =>
                    setDraft((p) => ({ ...p, useIsolatedDataDir: e.target.checked }))
                  }
                />
                <span>{t('启用独立数据目录（--user-data-dir，多账号免冲突）')}</span>
              </label>

              {draft.useIsolatedDataDir && (
                <input
                  value={draft.isolatedDataDirPath}
                  onChange={(e) =>
                    setDraft((p) => ({ ...p, isolatedDataDirPath: e.target.value }))
                  }
                  placeholder={t('留空由 Airlock 自动分配独立配置目录')}
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                />
              )}

              <label className="inline-flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={draft.checkSingleInstance}
                  onChange={(e) =>
                    setDraft((p) => ({ ...p, checkSingleInstance: e.target.checked }))
                  }
                />
                <span>{t('启动前检测非隔离同名实例冲突（推荐）')}</span>
              </label>
            </>
          )}

          {draft.kind === 'cli_terminal' && (
            <>
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">
                  {t('终端 Shell（独立控制台拉起，严禁 wt.exe）')}
                </span>
                <select
                  value={
                    draft.exePath.trim() === ''
                      ? ''
                      : shells.some((sh) => sh.path.toLowerCase() === draft.exePath.trim().toLowerCase())
                        ? draft.exePath.trim()
                        : '__custom__'
                  }
                  onChange={(e) => {
                    const v = e.target.value;
                    if (v === '__custom__') {
                      void BrowseAppExe().then((p) => {
                        if (p) setDraft((prev) => ({ ...prev, exePath: p }));
                      });
                    } else {
                      setDraft((prev) => ({ ...prev, exePath: v }));
                    }
                  }}
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5"
                >
                  <option value="">
                    {t('自动首选（{0}）', shells[0]?.name || 'pwsh.exe / powershell.exe')}
                  </option>
                  {shells.map((sh) => (
                    <option key={sh.path} value={sh.path}>
                      {sh.name} — {sh.path}
                    </option>
                  ))}
                  <option value="__custom__">{t('手动选择 pwsh.exe / powershell.exe...')}</option>
                </select>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('默认工作目录（不存在时回落主目录）')}</span>
                <div className="flex gap-1.5">
                  <input
                    value={draft.workDir}
                    onChange={(e) => setDraft((p) => ({ ...p, workDir: e.target.value }))}
                    placeholder={t('例如：D:\\Code\\MyProject')}
                    className="flex-1 rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      void BrowseWorkDir().then((p) => {
                        if (p) setDraft((prev) => ({ ...prev, workDir: p }));
                      });
                    }}
                    className="px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 shrink-0 inline-flex items-center gap-1"
                  >
                    <FolderOpen className="w-3.5 h-3.5" />
                    <span>{t('浏览')}</span>
                  </button>
                </div>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">
                  {t('启动自动执行命令（原样执行，留空仅打开隔离终端）')}
                </span>
                <input
                  value={draft.startupCommand}
                  onChange={(e) => setDraft((p) => ({ ...p, startupCommand: e.target.value }))}
                  placeholder={t('例如：codex 或 claude')}
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                />
              </label>
            </>
          )}

          {draft.kind === 'generic_exe' && (
            <>
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('程序可执行文件路径 (.exe)')}</span>
                <div className="flex gap-1.5">
                  <input
                    value={draft.exePath}
                    onChange={(e) => setDraft((p) => ({ ...p, exePath: e.target.value }))}
                    placeholder={t('输入或浏览原生程序 .exe 路径')}
                    className="flex-1 rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      void BrowseAppExe().then((p) => {
                        if (p) setDraft((prev) => ({ ...prev, exePath: p }));
                      });
                    }}
                    className="px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 shrink-0 inline-flex items-center gap-1"
                  >
                    <FolderSearch className="w-3.5 h-3.5" />
                    <span>{t('浏览')}</span>
                  </button>
                </div>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('附加启动参数（原样透传）')}</span>
                <input
                  value={draft.extraArgs}
                  onChange={(e) => setDraft((p) => ({ ...p, extraArgs: e.target.value }))}
                  className="w-full rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                />
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('默认工作目录（选填）')}</span>
                <div className="flex gap-1.5">
                  <input
                    value={draft.workDir}
                    onChange={(e) => setDraft((p) => ({ ...p, workDir: e.target.value }))}
                    className="flex-1 rounded-lg border border-warm-border bg-white px-2.5 py-1.5 font-mono text-[11px]"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      void BrowseWorkDir().then((p) => {
                        if (p) setDraft((prev) => ({ ...prev, workDir: p }));
                      });
                    }}
                    className="px-2.5 py-1.5 rounded-lg border border-warm-border bg-white hover:bg-stone-50 shrink-0 inline-flex items-center gap-1"
                  >
                    <FolderOpen className="w-3.5 h-3.5" />
                    <span>{t('浏览')}</span>
                  </button>
                </div>
              </label>

              <label className="inline-flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={draft.checkSingleInstance}
                  onChange={(e) =>
                    setDraft((p) => ({ ...p, checkSingleInstance: e.target.checked }))
                  }
                />
                <span>{t('启动前检测非隔离同名实例冲突')}</span>
              </label>
            </>
          )}

          <div className="pt-2 border-t border-warm-border flex items-center justify-between">
            <label className="inline-flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={draft.enabled}
                onChange={(e) => setDraft((p) => ({ ...p, enabled: e.target.checked }))}
              />
              <span>{t('启用该隔离环境')}</span>
            </label>

            {canDelete && (
              <button
                type="button"
                onClick={() => void handleDelete()}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg text-red-600 hover:bg-red-50 border border-transparent hover:border-red-200 transition-colors"
              >
                <Trash2 className="w-3.5 h-3.5" />
                <span>{t('删除环境')}</span>
              </button>
            )}
          </div>
        </div>

        {/* Sticky Footer */}
        <div className="shrink-0 px-4 py-3 bg-white border-t border-warm-border flex items-center justify-between gap-2">
          <span className={`text-[11px] ${isDirty ? 'text-amber-700 font-medium' : 'text-warm-muted'}`}>
            {isDirty
              ? isConnected && domainDirty
                ? t('域名分流已修改 · 保存将平滑热生效')
                : t('有未保存的环境配置更改')
              : t('当前配置已保存')}
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              className="px-3 py-1.5 rounded-full bg-stone-100 hover:bg-stone-200 text-xs text-warm-ink font-medium"
            >
              {t('关闭')}
            </button>
            <button
              type="button"
              disabled={saving}
              onClick={() => void persistDraft(draft, t('已保存环境「{0}」配置', t(draft.name)))}
              className="px-4 py-1.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-xs font-semibold disabled:opacity-60"
            >
              {saving ? t('处理中...') : isConnected && domainDirty ? t('保存并热生效') : t('保存配置')}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
