import { X } from 'lucide-react';
import type { config, logger, main, network } from '../../wailsjs/go/models';
import { ProfilesTab } from './ProfilesTab';
import { SubscriptionTab } from './SubscriptionTab';
import { SystemTab } from './SystemTab';
import { DiagnosticsTab } from './DiagnosticsTab';

export type SettingsTabKey = 'profiles' | 'subscription' | 'system' | 'diagnostics';

interface SettingsDrawerProps {
  open: boolean;
  activeTab: SettingsTabKey;
  focusAppId?: string | null;
  dashboard: main.DashboardState;
  onChangeTab: (tab: SettingsTabKey) => void;
  onClose: () => void;
  onDashboardUpdated: (next: main.DashboardState) => void;
  onConfigUpdated: (next: config.ConfigView) => void;
  onNotify: (msg: string, isError?: boolean) => void;
  onRefreshAdapters: () => Promise<network.PhysicalAdapter[]>;
  onRefreshLogs: () => Promise<logger.Entry[]>;
}

const tabs: { key: SettingsTabKey; label: string }[] = [
  { key: 'profiles', label: '专线档案' },
  { key: 'subscription', label: '前置订阅' },
  { key: 'system', label: '应用与系统' },
  { key: 'diagnostics', label: '诊断与日志' },
];

export function SettingsDrawer({
  open,
  activeTab,
  focusAppId,
  dashboard,
  onChangeTab,
  onClose,
  onDashboardUpdated,
  onConfigUpdated,
  onNotify,
  onRefreshAdapters,
  onRefreshLogs,
}: SettingsDrawerProps) {
  if (!open) return null;

  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-black/25 backdrop-blur-[1px]">
      <div className="w-full h-full bg-warm-bg flex flex-col shadow-xl">
        <div className="flex items-center justify-between px-4 py-3 bg-white border-b border-warm-border shrink-0">
          <h2 className="text-sm font-semibold text-warm-ink">设置与专线管理</h2>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-lg text-warm-muted hover:text-warm-ink hover:bg-stone-100 transition-colors"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <nav className="grid grid-cols-4 gap-1 px-3 py-2 bg-white border-b border-warm-border shrink-0">
          {tabs.map((t) => {
            const active = activeTab === t.key;
            return (
              <button
                key={t.key}
                type="button"
                onClick={() => onChangeTab(t.key)}
                className={`py-1.5 rounded-lg text-xs font-medium transition-colors ${
                  active
                    ? 'bg-warm-primary text-white shadow-2xs'
                    : 'text-warm-muted hover:text-warm-ink hover:bg-stone-100'
                }`}
              >
                {t.label}
              </button>
            );
          })}
        </nav>

        <div className="flex-1 overflow-y-auto p-3.5">
          {activeTab === 'profiles' && (
            <ProfilesTab
              cfg={dashboard.config}
              gatewayStatus={dashboard.state.status}
              onConfigUpdated={onConfigUpdated}
              onDashboardUpdated={onDashboardUpdated}
              onNotify={onNotify}
            />
          )}
          {activeTab === 'subscription' && (
            <SubscriptionTab
              cfg={dashboard.config}
              gatewayStatus={dashboard.state.status}
              activeFrontlineNode={dashboard.activeFrontlineNode}
              onConfigUpdated={onConfigUpdated}
              onNotify={onNotify}
            />
          )}
          {activeTab === 'system' && (
            <SystemTab
              cfg={dashboard.config}
              focusAppId={focusAppId}
              elevatedEnabled={dashboard.elevatedShortcutEnabled}
              onConfigUpdated={onConfigUpdated}
              onRefreshAdapters={onRefreshAdapters}
              onNotify={onNotify}
            />
          )}
          {activeTab === 'diagnostics' && (
            <DiagnosticsTab
              logs={dashboard.recentLogs ?? []}
              onRefreshLogs={onRefreshLogs}
              onNotify={onNotify}
            />
          )}
        </div>
      </div>
    </div>
  );
}
