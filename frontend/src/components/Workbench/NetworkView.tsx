import { useLanguage } from '../../i18n/Language';
import { useState } from 'react';
import { Server, Waypoints } from 'lucide-react';
import type { config, main } from '../../wailsjs/go/models';
import { ProfilesTab } from '../SettingsDrawer/ProfilesTab';
import { SubscriptionTab } from '../SettingsDrawer/SubscriptionTab';

interface NetworkViewProps {
  dashboard: main.DashboardState;
  onConfigUpdated: (next: config.ConfigView) => void;
  onDashboardUpdated: (next: main.DashboardState) => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

export function NetworkView({
  dashboard,
  onConfigUpdated,
  onDashboardUpdated,
  onNotify,
}: NetworkViewProps) {
  const { t } = useLanguage();
  const [section, setSection] = useState<'profiles' | 'subscription'>('profiles');
  const profiles = dashboard.config?.profiles ?? [];
  const sub = dashboard.config?.subscription;

  return (
    <div className="flex-1 min-h-0 flex flex-col bg-warm-bg">
      <div className="shrink-0 px-5 pt-4 pb-3 bg-warm-card border-b border-warm-border flex flex-wrap items-center justify-between gap-2.5">
        <div>
          <h2 className="text-base font-semibold text-warm-ink">{t('专线与订阅管理')}</h2>
          <p className="text-[11px] text-warm-muted mt-0.5">
            {t('{0} 条静态 ISP 档案 · {1} 个前置节点', profiles.length, sub?.cachedNodes?.length ?? 0)}
          </p>
        </div>

        <div className="inline-flex rounded-xl bg-warm-panel border border-warm-border p-1 gap-1">
          <button
            type="button"
            onClick={() => setSection('profiles')}
            className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-lg text-xs font-medium transition-colors ${
              section === 'profiles'
                ? 'bg-white text-warm-primary shadow-2xs border border-warm-border'
                : 'text-warm-muted hover:text-warm-ink'
            }`}
          >
            <Server className="w-3.5 h-3.5" />
            <span>{t('静态 ISP 专线档案')}</span>
          </button>
          <button
            type="button"
            onClick={() => setSection('subscription')}
            className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-lg text-xs font-medium transition-colors ${
              section === 'subscription'
                ? 'bg-white text-warm-primary shadow-2xs border border-warm-border'
                : 'text-warm-muted hover:text-warm-ink'
            }`}
          >
            <Waypoints className="w-3.5 h-3.5" />
            <span>{t('前置订阅与节点')}</span>
          </button>
        </div>
      </div>

      <div className="flex-1 min-h-0 overflow-y-auto p-5">
        <div className="max-w-[680px] mx-auto space-y-3">
          {section === 'profiles' ? (
            <ProfilesTab
              cfg={dashboard.config}
              gatewayStatus={dashboard.state?.status ?? 'IDLE'}
              onConfigUpdated={onConfigUpdated}
              onDashboardUpdated={onDashboardUpdated}
              onNotify={onNotify}
            />
          ) : (
            <SubscriptionTab
              cfg={dashboard.config}
              gatewayStatus={dashboard.state?.status ?? 'IDLE'}
              activeFrontlineNode={dashboard.activeFrontlineNode}
              onConfigUpdated={onConfigUpdated}
              onNotify={onNotify}
            />
          )}
        </div>
      </div>
    </div>
  );
}
