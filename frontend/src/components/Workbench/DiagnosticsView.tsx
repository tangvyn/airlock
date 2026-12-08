import { useLanguage } from '../../i18n/Language';
import { Activity, Cpu, ShieldAlert } from 'lucide-react';
import type { logger } from '../../wailsjs/go/models';
import { DiagnosticsTab } from '../SettingsDrawer/DiagnosticsTab';

interface DiagnosticsViewProps {
  trackedPidCount: number;
  interceptedPackets: number;
  blockedPackets: number;
  logs: logger.Entry[];
  onRefreshLogs: () => Promise<logger.Entry[]>;
  onNotify: (msg: string, isError?: boolean) => void;
}

export function DiagnosticsView({
  trackedPidCount,
  interceptedPackets,
  blockedPackets,
  logs,
  onRefreshLogs,
  onNotify,
}: DiagnosticsViewProps) {
  const { t } = useLanguage();
  return (
    <div className="flex-1 min-h-0 flex flex-col bg-warm-bg">
      <div className="shrink-0 px-5 pt-4 pb-3 bg-warm-card border-b border-warm-border">
        <h2 className="text-base font-semibold text-warm-ink">{t('诊断与实时日志')}</h2>
        <p className="text-[11px] text-warm-muted mt-0.5">
          {t('WinDivert 内核实时接管遥测、冻结阻断计数与脱敏事件流')}
        </p>
      </div>

      <div className="flex-1 min-h-0 flex flex-col gap-3 p-5 overflow-hidden">
        <div className="shrink-0 grid grid-cols-3 gap-3 max-w-[660px] w-full mx-auto">
          <MetricCard
            icon={<Cpu className="w-4 h-4 text-emerald-700" />}
            label={t('受控进程总数')}
            value={trackedPidCount}
          />
          <MetricCard
            icon={<Activity className="w-4 h-4 text-warm-primary" />}
            label={t('WinDivert 接管包数')}
            value={interceptedPackets}
          />
          <MetricCard
            icon={<ShieldAlert className="w-4 h-4 text-amber-600" />}
            label={t('WinDivert 拦截丢弃')}
            value={blockedPackets}
          />
        </div>

        <div className="flex-1 min-h-0 max-w-[660px] w-full mx-auto flex flex-col">
          <DiagnosticsTab
            logs={logs}
            onRefreshLogs={onRefreshLogs}
            onNotify={onNotify}
          />
        </div>
      </div>
    </div>
  );
}

function MetricCard({
  icon,
  label,
  value,
}: {
  icon: React.ReactNode;
  label: string;
  value: number;
}) {
  return (
    <div className="rounded-2xl bg-white border border-warm-border px-3.5 py-2.5 flex items-center justify-between gap-2">
      <div className="flex flex-col">
        <span className="text-[11px] text-warm-muted">{label}</span>
        <span className="text-lg font-semibold font-mono text-warm-ink mt-0.5">{value}</span>
      </div>
      <div className="w-8 h-8 rounded-xl bg-warm-panel border border-warm-border flex items-center justify-center shrink-0">
        {icon}
      </div>
    </div>
  );
}
