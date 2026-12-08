import { useLanguage } from '../../i18n/Language';
import { Download, RefreshCw } from 'lucide-react';
import { ExportDiagnostics } from '../../wailsjs/go/main/App';
import type { logger } from '../../wailsjs/go/models';
import { formatTimeHMS } from '../../lib/format';

interface DiagnosticsTabProps {
  logs: logger.Entry[];
  onRefreshLogs: () => Promise<logger.Entry[]>;
  onNotify: (msg: string, isError?: boolean) => void;
}

export function DiagnosticsTab({ logs, onRefreshLogs, onNotify }: DiagnosticsTabProps) {
  const { t } = useLanguage();
  const handleExport = async () => {
    try {
      const path = await ExportDiagnostics();
      if (path) {
        onNotify(t('已导出脱敏诊断报告：{0}', path));
      }
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  return (
    <div className="flex flex-col gap-3 h-full text-xs">
      <div className="flex items-center justify-between">
        <span className="text-warm-muted">{t('实时事件日志（IP 与凭据已自动脱敏）')}</span>
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => void onRefreshLogs()}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-white border border-warm-border hover:bg-stone-50"
          >
            <RefreshCw className="w-3 h-3" />
            {t('刷新')}
          </button>
          <button
            type="button"
            onClick={handleExport}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-warm-primary hover:bg-warm-primaryHover text-white font-medium"
          >
            <Download className="w-3 h-3" />
            {t('导出诊断')}
          </button>
        </div>
      </div>

      <div className="flex-1 min-h-[340px] rounded-2xl bg-white border border-warm-border p-3 overflow-y-auto font-mono text-[11px] flex flex-col gap-1.5">
        {logs.length === 0 ? (
          <div className="text-warm-muted text-center py-8">{t('暂无事件日志')}</div>
        ) : (
          [...logs].reverse().map((entry, idx) => (
            <div key={idx} className="leading-relaxed border-b border-warm-border/50 pb-1 last:border-none">
              <span className="text-stone-400 mr-1.5">{formatTimeHMS(entry.timestamp)}</span>
              <span
                className={`font-semibold mr-1.5 ${
                  entry.level === 'ERROR'
                    ? 'text-red-600'
                    : entry.level === 'WARN'
                      ? 'text-amber-600'
                      : 'text-emerald-700'
                }`}
              >
                [{entry.module}]
              </span>
              <span className="text-warm-ink break-all">{entry.message}</span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
