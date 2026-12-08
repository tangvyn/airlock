import { useLanguage } from '../../i18n/Language';
import { useEffect, useState } from 'react';
import { AppWindow, Cpu, Plus, Sparkles, Terminal, X } from 'lucide-react';
import { AutoDetectAppExe, GetAppPresets, SaveTargetApp } from '../../wailsjs/go/main/App';
import { config } from '../../wailsjs/go/models';

interface AddAppModalProps {
  open: boolean;
  existingIds: string[];
  onClose: () => void;
  onCreated: (nextCfg: config.ConfigView, newAppId: string, openConfigAfter: boolean) => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

export function AddAppModal({
  open,
  existingIds,
  onClose,
  onCreated,
  onNotify,
}: AddAppModalProps) {
  const { t } = useLanguage();
  const [presets, setPresets] = useState<config.AppPreset[]>([]);
  const [customMode, setCustomMode] = useState(false);
  const [customName, setCustomName] = useState('');
  const [customKind, setCustomKind] = useState('generic_exe');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!open) return;
    setCustomMode(false);
    setCustomName('');
    setCustomKind('generic_exe');
    void GetAppPresets()
      .then((list) => setPresets(list || []))
      .catch(() => {});
  }, [open]);

  if (!open) return null;

  const createApp = async (payload: config.TargetApp, openConfigIfEmptyPath: boolean) => {
    setSaving(true);
    try {
      const prevSet = new Set(existingIds);
      const nextCfg = await SaveTargetApp(payload);
      const added =
        (nextCfg.targetApps ?? []).find((a) => !prevSet.has(a.id)) ??
        nextCfg.targetApps?.[nextCfg.targetApps.length - 1];
      const newId = added?.id || '';
      const needsPath = openConfigIfEmptyPath && payload.kind !== 'cli_terminal' && !payload.exePath;
      onCreated(nextCfg, newId, needsPath);
      onClose();
    } catch (err) {
      onNotify(String(err), true);
    } finally {
      setSaving(false);
    }
  };

  const handlePickPreset = async (preset: config.AppPreset) => {
    let detected = '';
    if (preset.kind !== 'cli_terminal') {
      try {
        detected = await AutoDetectAppExe(preset.presetKey);
      } catch {
        detected = '';
      }
    }
    const payload = new config.TargetApp({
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
    });
    const msg =
      preset.kind === 'cli_terminal'
        ? t('已新建隔离终端「{0}」', t(preset.name))
        : detected
          ? t('已新建「{0}」并自动识别路径', t(preset.name))
          : t('已新建「{0}」（暂未检测到可执行文件，请在右侧选择 .exe 或导入 .lnk）', t(preset.name));
    await createApp(payload, true);
    onNotify(msg);
  };

  const handleCreateCustom = async () => {
    if (!customName.trim()) {
      onNotify(t('请输入自定义环境名称'), true);
      return;
    }
    const payload = new config.TargetApp({
      id: '',
      name: customName.trim(),
      presetKey: 'custom',
      kind: customKind,
      profileId: '',
      exePath: '',
      extraArgs: '',
      workDir: '',
      startupCommand: '',
      useIsolatedDataDir: false,
      isolatedDataDirPath: '',
      checkSingleInstance: customKind === 'electron',
      enabled: true,
    });
    await createApp(payload, customKind !== 'cli_terminal');
    onNotify(t('已新建自定义隔离环境「{0}」', customName.trim()));
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/35 backdrop-blur-[1px]">
      <div className="w-full max-w-[440px] rounded-2xl bg-white border border-warm-border shadow-2xl p-5 flex flex-col gap-3.5 max-h-[88vh]">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Sparkles className="w-4 h-4 text-warm-primary" />
            <h3 className="text-sm font-semibold text-warm-ink">{t('新建隔离环境')}</h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1 rounded-lg text-warm-muted hover:text-warm-ink hover:bg-stone-100"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {!customMode ? (
          <>
            <p className="text-xs text-warm-muted">
              {t('从预设一键添加常用 AI 工具（独立隔离进程树与专属出口），或创建自定义隔离环境：')}
            </p>
            <div className="flex-1 min-h-0 overflow-y-auto flex flex-col gap-1.5 pr-0.5">
              {presets.map((p) => (
                <button
                  key={p.presetKey}
                  type="button"
                  disabled={saving}
                  onClick={() => void handlePickPreset(p)}
                  className="flex items-center justify-between gap-2 text-left px-3 py-2.5 rounded-xl bg-warm-panel hover:bg-red-50/40 border border-warm-border hover:border-warm-primary/50 transition-colors disabled:opacity-60"
                >
                  <div className="min-w-0">
                    <div className="text-xs font-semibold text-warm-ink flex items-center gap-1.5">
                      <KindIcon kind={p.kind} />
                      <span>{t(p.name)}</span>
                    </div>
                    <div className="text-[11px] text-warm-muted truncate mt-0.5">{t(p.description)}</div>
                  </div>
                  <span className="text-[11px] px-2.5 py-0.5 rounded-full bg-white border border-warm-border text-warm-ink font-medium shrink-0">
                    {t('添加')}
                  </span>
                </button>
              ))}
            </div>

            <button
              type="button"
              onClick={() => setCustomMode(true)}
              className="w-full py-2 rounded-xl border border-dashed border-warm-border hover:border-stone-400 text-xs font-medium text-warm-ink inline-flex items-center justify-center gap-1.5 transition-colors"
            >
              <Plus className="w-3.5 h-3.5" />
              <span>{t('自定义添加其他应用 / 终端 / 原生工具')}</span>
            </button>
          </>
        ) : (
          <div className="flex flex-col gap-3 text-xs">
            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-warm-muted">{t('环境名称')}</span>
              <input
                value={customName}
                onChange={(e) => setCustomName(e.target.value)}
                placeholder={t('如 Gemini CLI / Windsurf / 自定义工具')}
                className="rounded-lg border border-warm-border px-2.5 py-2"
              />
            </label>

            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-warm-muted">{t('隔离启动类型')}</span>
              <select
                value={customKind}
                onChange={(e) => setCustomKind(e.target.value)}
                className="rounded-lg border border-warm-border px-2.5 py-2 bg-white"
              >
                <option value="electron">{t('Electron / Chromium 桌面端')}</option>
                <option value="cli_terminal">{t('CLI 隔离终端')}</option>
                <option value="generic_exe">{t('通用原生程序 (.exe)')}</option>
              </select>
            </label>

            <div className="flex gap-2 pt-1">
              <button
                type="button"
                onClick={() => setCustomMode(false)}
                className="flex-1 py-2 rounded-full bg-stone-100 hover:bg-stone-200 text-warm-ink font-medium"
              >
                {t('返回预设列表')}
              </button>
              <button
                type="button"
                disabled={saving}
                onClick={() => void handleCreateCustom()}
                className="flex-1 py-2 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white font-semibold disabled:opacity-60"
              >
                {saving ? t('创建中...') : t('确认创建')}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

function KindIcon({ kind }: { kind: string }) {
  switch (kind) {
    case 'cli_terminal':
      return <Terminal className="w-3.5 h-3.5 text-emerald-700 shrink-0" />;
    case 'electron':
      return <AppWindow className="w-3.5 h-3.5 text-warm-primary shrink-0" />;
    default:
      return <Cpu className="w-3.5 h-3.5 text-stone-600 shrink-0" />;
  }
}
