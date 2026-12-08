import { useLanguage } from '../../i18n/Language';
import { AlertTriangle, RefreshCw, ShieldAlert, X } from 'lucide-react';
import type { process as processModels } from '../../wailsjs/go/models';

interface InstanceConflictModalProps {
  appName?: string;
  conflicts: processModels.ProcessBrief[];
  busy: boolean;
  onRetryDetect: () => void;
  onKillAndLaunch: (pids: number[]) => void;
  onGoToIsolatedSetting: () => void;
  onClose: () => void;
}

export function InstanceConflictModal({
  appName,
  conflicts,
  busy,
  onRetryDetect,
  onKillAndLaunch,
  onGoToIsolatedSetting,
  onClose,
}: InstanceConflictModalProps) {
  const { t } = useLanguage();
  if (conflicts.length === 0) return null;
  const displayApp = appName || t('受控应用');

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/35 backdrop-blur-[1px]">
      <div className="w-full max-w-[390px] rounded-2xl bg-white border border-warm-border shadow-xl p-5 flex flex-col gap-3.5">
        <div className="flex items-start justify-between gap-2">
          <div className="flex items-center gap-2 text-amber-700">
            <AlertTriangle className="w-5 h-5 shrink-0" />
            <h3 className="text-sm font-semibold text-warm-ink">{t('检测到非隔离 {0} 正在运行', displayApp)}</h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1 rounded-lg text-warm-muted hover:bg-stone-100"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <p className="text-xs text-warm-muted leading-relaxed">
          {t('单实例应用可能会把新窗口交给旧进程。请关闭以下非隔离进程，或为「{0}」启用独立数据目录。', displayApp)}
        </p>

        <div className="rounded-xl bg-warm-panel border border-warm-border p-2.5 max-h-28 overflow-y-auto flex flex-col gap-1 text-[11px] font-mono">
          {conflicts.map((c) => (
            <div key={c.pid} className="flex items-center justify-between text-warm-ink">
              <span>{c.exeName}</span>
              <span className="text-warm-muted">PID {c.pid}</span>
            </div>
          ))}
        </div>

        <div className="flex flex-col gap-2 pt-1">
          <button
            type="button"
            disabled={busy}
            onClick={onRetryDetect}
            className="w-full py-2 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-xs font-semibold inline-flex items-center justify-center gap-1.5"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            <span>{t('我已手动关闭，重新检测并启动')}</span>
          </button>

          <button
            type="button"
            disabled={busy}
            onClick={() => onKillAndLaunch(conflicts.map((c) => c.pid))}
            className="w-full py-2 rounded-full bg-red-50 hover:bg-red-100 text-red-700 border border-red-200 text-xs font-medium inline-flex items-center justify-center gap-1.5"
          >
            <ShieldAlert className="w-3.5 h-3.5" />
            <span>{t('一键关闭已有窗口并隔离启动')}</span>
          </button>

          <button
            type="button"
            disabled={busy}
            onClick={onGoToIsolatedSetting}
            className="w-full py-2 rounded-full bg-stone-100 hover:bg-stone-200 text-warm-ink text-xs font-medium"
          >
            {t('去设置启用独立数据目录')}
          </button>
        </div>
      </div>
    </div>
  );
}
