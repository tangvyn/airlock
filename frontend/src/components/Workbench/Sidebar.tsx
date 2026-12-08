import { useLanguage } from '../../i18n/Language';
import { Activity, Network, Pause, Play, Plus, SlidersHorizontal } from 'lucide-react';
import type { config, main } from '../../wailsjs/go/models';
import { boundExitLabel, kindShortLabel, type WorkbenchView } from '../../types/workbench';

interface SidebarProps {
  apps: config.TargetApp[];
  runtimes: Record<string, main.AppRuntimeInfo>;
  globalStatus: string;
  selectedView: WorkbenchView;
  busy: boolean;
  blockedPackets: number;
  onSelectView: (view: WorkbenchView) => void;
  onOpenAddApp: () => void;
  onQuickLaunchApp: (appId: string) => void;
  onQuickFreezeApp: (appId: string, appName: string) => void;
  onQuickResumeApp: (appId: string, appName: string) => void;
}

export function Sidebar({
  apps,
  runtimes,
  globalStatus,
  selectedView,
  busy,
  blockedPackets,
  onSelectView,
  onOpenAddApp,
  onQuickLaunchApp,
  onQuickFreezeApp,
  onQuickResumeApp,
}: SidebarProps) {
  const { t } = useLanguage();
  const isConnected = globalStatus === 'READY' || globalStatus === 'RUNNING';

  return (
    <aside className="w-[244px] shrink-0 bg-warm-panel border-r border-warm-border flex flex-col min-h-0">
      {/* Environments List */}
      <div className="flex-1 min-h-0 flex flex-col px-2.5 pt-3 pb-2">
        <div className="flex items-center justify-between px-1.5 pb-2">
          <span className="text-[11px] font-semibold text-warm-muted uppercase tracking-wider">
            {t('隔离环境 ({0})', apps.length)}
          </span>
          <button
            type="button"
            onClick={onOpenAddApp}
            className="inline-flex items-center gap-0.5 px-2 py-0.5 rounded-lg bg-white border border-warm-border hover:border-stone-300 text-[11px] font-medium text-warm-ink shadow-2xs transition-colors"
          >
            <Plus className="w-3 h-3 text-warm-primary" />
            <span>{t('新建')}</span>
          </button>
        </div>

        <div className="flex-1 min-h-0 overflow-y-auto space-y-1 pr-0.5">
          {apps.map((app) => {
            const rt = runtimes[app.id];
            const tracked = rt?.trackedCount ?? 0;
            const isSingleEnvFrozen = Boolean(rt?.frozen) && isConnected;
            const isAnyFrozen = isSingleEnvFrozen || (globalStatus === 'FROZEN' && tracked > 0);
            const isSelected = selectedView.kind === 'env' && selectedView.appId === app.id;
            const dotClass = resolveEnvDotClass(globalStatus, tracked, isAnyFrozen, Boolean(rt?.needsReconnect));

            const exitLabel = boundExitLabel(rt?.boundProfileName, app.profileId, t) || t('默认出口');
            const subRuleCount = rt?.activeDomainRuleCount ?? 0;

            // 3-state right quick button:
            // 1) running (tracked > 0 && !frozen) -> Pause (freeze this env)
            // 2) single-env frozen (tracked > 0 && isSingleEnvFrozen) -> Play amber/warm (resume this env)
            // 3) idle (tracked === 0) -> Play neutral (launch this env)
            const actionKind: 'pause' | 'resume' | 'launch' =
              tracked > 0 && isSingleEnvFrozen
                ? 'resume'
                : tracked > 0 && !isAnyFrozen
                  ? 'pause'
                  : 'launch';

            const actionDisabled =
              !isConnected ||
              busy ||
              app.enabled === false ||
              (actionKind === 'launch' && Boolean(rt?.needsReconnect));

            const actionTitle = (() => {
              if (!isConnected) {
                return globalStatus === 'FROZEN' ? t('全局已冻结，请先全局重连') : t('请先连接全局通道');
              }
              if (app.enabled === false) {
                return t('该环境已停用');
              }
              if (actionKind === 'pause') {
                return t('暂停/冻结此环境通道');
              }
              if (actionKind === 'resume') {
                return t('恢复此环境通道');
              }
              if (rt?.needsReconnect) {
                return t('配置已更改，请先重载通道');
              }
              return t('启动 {0}', app.name);
            })();

            const actionClass = (() => {
              if (actionDisabled) {
                return 'text-stone-300 cursor-not-allowed bg-transparent';
              }
              if (actionKind === 'pause') {
                return 'bg-emerald-50 text-emerald-700 border border-emerald-200 hover:bg-amber-50 hover:text-amber-700 hover:border-amber-200';
              }
              if (actionKind === 'resume') {
                return 'bg-amber-100 text-amber-800 border border-amber-300 hover:bg-emerald-600 hover:text-white hover:border-emerald-600';
              }
              return 'bg-stone-100 hover:bg-warm-primary text-warm-ink hover:text-white';
            })();

            const handleQuickClick = (e: React.MouseEvent) => {
              e.stopPropagation();
              if (actionDisabled) return;
              if (actionKind === 'pause') {
                onQuickFreezeApp(app.id, app.name);
              } else if (actionKind === 'resume') {
                onQuickResumeApp(app.id, app.name);
              } else {
                onQuickLaunchApp(app.id);
              }
            };

            return (
              <div
                key={app.id}
                onClick={() => onSelectView({ kind: 'env', appId: app.id })}
                className={`group rounded-xl px-2.5 py-2 border cursor-pointer transition-all flex items-center justify-between gap-2 ${
                  isSelected
                    ? 'bg-white border-warm-primary/50 shadow-2xs'
                    : 'bg-transparent border-transparent hover:bg-white/75 hover:border-warm-border/70'
                }`}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span className={`w-2 h-2 rounded-full shrink-0 ${dotClass}`} />
                    <span
                      className={`text-xs font-medium truncate ${
                        isSelected ? 'text-warm-ink' : 'text-warm-ink/90'
                      }`}
                    >
                      {t(app.name)}
                    </span>
                    <span className="text-[9.5px] px-1.5 py-0.2 rounded bg-stone-200/70 text-warm-muted shrink-0">
                      {kindShortLabel(app.kind, t)}
                    </span>
                  </div>

                  <div className="mt-1 pl-3.5 flex items-center gap-1 text-[10.5px] text-warm-muted truncate">
                    <span className="truncate">{exitLabel}</span>
                    {subRuleCount > 0 && (
                      <span className="text-[9.5px] px-1 rounded bg-blue-50 text-blue-700 border border-blue-200 shrink-0">
                        {t('+{0} 条分流', subRuleCount)}
                      </span>
                    )}
                    <span>·</span>
                    {isAnyFrozen ? (
                      <span className="text-amber-700 font-medium shrink-0">
                        {t('已冻结 ({0})', tracked)}
                      </span>
                    ) : tracked > 0 ? (
                      <span className="text-emerald-700 font-medium shrink-0">
                        {t('{0} 进程', tracked)}
                      </span>
                    ) : (
                      <span className="shrink-0">{t('待机')}</span>
                    )}
                  </div>
                </div>

                <button
                  type="button"
                  disabled={actionDisabled}
                  onClick={handleQuickClick}
                  title={actionTitle}
                  className={`w-6 h-6 rounded-lg flex items-center justify-center shrink-0 transition-colors ${actionClass}`}
                >
                  {actionKind === 'pause' ? (
                    <Pause className="w-3 h-3 fill-current" />
                  ) : (
                    <Play className="w-3 h-3 fill-current" />
                  )}
                </button>
              </div>
            );
          })}
        </div>
      </div>

      {/* Bottom Pinned Primary Navigation */}
      <nav className="shrink-0 border-t border-warm-border p-2.5 flex flex-col gap-1 bg-warm-panel">
        <NavButton
          active={selectedView.kind === 'network'}
          icon={<Network className="w-3.5 h-3.5" />}
          label={t('专线与订阅管理')}
          onClick={() => onSelectView({ kind: 'network' })}
        />
        <NavButton
          active={selectedView.kind === 'system'}
          icon={<SlidersHorizontal className="w-3.5 h-3.5" />}
          label={t('系统与防泄漏设置')}
          onClick={() => onSelectView({ kind: 'system' })}
        />
        <NavButton
          active={selectedView.kind === 'diagnostics'}
          icon={<Activity className="w-3.5 h-3.5" />}
          label={t('诊断与实时日志')}
          badge={blockedPackets > 0 ? String(blockedPackets) : undefined}
          onClick={() => onSelectView({ kind: 'diagnostics' })}
        />
      </nav>
      <footer className="shrink-0 px-5 pb-3 text-[10px] leading-4 text-warm-muted">
        Copyright © 2026 Tangvyn
      </footer>
    </aside>
  );
}

function NavButton({
  active,
  icon,
  label,
  badge,
  onClick,
}: {
  active: boolean;
  icon: React.ReactNode;
  label: string;
  badge?: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`w-full flex items-center justify-between gap-2 px-2.5 py-2 rounded-xl text-xs font-medium transition-colors ${
        active
          ? 'bg-white text-warm-primary border border-warm-border shadow-2xs'
          : 'text-warm-muted hover:text-warm-ink hover:bg-white/70 border border-transparent'
      }`}
    >
      <span className="flex items-center gap-2 min-w-0">
        {icon}
        <span className="truncate">{label}</span>
      </span>
      {badge && (
        <span className="px-1.5 py-0.2 rounded-full bg-amber-100 text-amber-800 text-[10px] font-mono shrink-0">
          {badge}
        </span>
      )}
    </button>
  );
}

function resolveEnvDotClass(
  globalStatus: string,
  trackedCount: number,
  isEnvFrozen: boolean,
  needsReconnect: boolean,
): string {
  if (globalStatus === 'ERROR' || needsReconnect) {
    return 'bg-red-500';
  }
  if (isEnvFrozen) {
    return 'bg-amber-500';
  }
  if (trackedCount > 0 && (globalStatus === 'READY' || globalStatus === 'RUNNING')) {
    return 'bg-emerald-500';
  }
  return 'bg-stone-300';
}
