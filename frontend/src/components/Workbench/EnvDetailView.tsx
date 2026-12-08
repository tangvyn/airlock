import { useLanguage } from '../../i18n/Language';
import { AlertTriangle, Play, PlugZap, RefreshCw, Settings2, ShieldBan, ShieldCheck, Square } from 'lucide-react';
import type { config, main } from '../../wailsjs/go/models';
import { boundExitLabel, kindFullLabel } from '../../types/workbench';
import { StatusHero } from '../StatusHero';
import { CheckPanel } from '../CheckPanel';
import { FirstRunCard } from '../FirstRunCard';

interface EnvDetailViewProps {
  dashboard: main.DashboardState;
  app: config.TargetApp;
  runtime?: main.AppRuntimeInfo;
  hasReadyChannel: boolean;
  masked: boolean;
  busy: boolean;
  probing: boolean;
  onToggleMask: () => void;
  onChangeExitProfile: (app: config.TargetApp, nextProfileId: string) => void;
  onOpenAppConfig: () => void;
  onOpenNetwork: () => void;
  onConnectAll: () => void;
  onReloadChannels: () => void;
  onProbeExit: () => void;
  onLockMeasuredIP: (profileId: string) => void;
  onLaunchApp: () => void;
  onFreezeApp: () => void;
  onResumeApp: () => void;
  onCloseAppProcesses: () => void;
}

export function EnvDetailView({
  dashboard,
  app,
  runtime,
  hasReadyChannel,
  masked,
  busy,
  probing,
  onToggleMask,
  onChangeExitProfile,
  onOpenAppConfig,
  onOpenNetwork,
  onConnectAll,
  onReloadChannels,
  onProbeExit,
  onLockMeasuredIP,
  onLaunchApp,
  onFreezeApp,
  onResumeApp,
  onCloseAppProcesses,
}: EnvDetailViewProps) {
  const { t } = useLanguage();
  const globalStatus = dashboard.state?.status ?? 'IDLE';
  const profiles = dashboard.config?.profiles ?? [];
  const defaultProfile =
    profiles.find((p) => p.id === dashboard.config?.activeProfileId) ?? profiles[0];
  const defaultExitLabel =
    dashboard.config?.activeProfileId === '__subscription_only__' ||
    dashboard.config?.subscription?.upstreamMode === 'subscription_only' ||
    !defaultProfile
      ? t('仅前置订阅代理')
      : defaultProfile.name;

  const isConnected = globalStatus === 'READY' || globalStatus === 'RUNNING';
  const trackedCount = runtime?.trackedCount ?? 0;
  const isEnvFrozen = Boolean(runtime?.frozen) && isConnected;

  const displayStatus = (() => {
    if (!isConnected) {
      return globalStatus;
    }
    if (isEnvFrozen) {
      return 'ENV_FROZEN';
    }
    if (trackedCount > 0) {
      return 'RUNNING';
    }
    return 'READY';
  })();

  const effectiveProfileId =
    runtime?.boundProfileId || app.profileId || dashboard.config?.activeProfileId || '';
  const boundProfile =
    effectiveProfileId === '__subscription_only__' || effectiveProfileId === '__direct_bypass__'
      ? undefined
      : profiles.find((p) => p.id === effectiveProfileId);
  const exitDisplayName = boundExitLabel(runtime?.boundProfileName, app.profileId, t) || defaultExitLabel;
  const hasActiveDomainRules = (app.domainRoutes ?? []).some(
    (r) => r.enabled && (r.domains?.length ?? 0) > 0 && Boolean(r.targetProfileId),
  );

  const domainRouteBadges = (app.domainRoutes ?? [])
    .filter((r) => r.enabled && (r.domains?.length ?? 0) > 0 && Boolean(r.targetProfileId))
    .map((r) => {
      const targetName =
        r.targetProfileId === '__subscription_only__'
          ? t('仅前置订阅')
          : (profiles.find((p) => p.id === r.targetProfileId)?.name ?? t('指定出口'));
      return `${t(r.name)} → ${targetName}`;
    });

  const heroSubtitle = (() => {
    if (!hasReadyChannel) return undefined;
    if (globalStatus === 'CONNECTING' || globalStatus === 'CHECKING' || globalStatus === 'ERROR' || globalStatus === 'FROZEN') {
      return dashboard.state?.message ? t(dashboard.state.message) : undefined;
    }
    if (!isConnected) {
      return t('{0}（{1}）待命，点击下方连接通道', t(app.name), exitDisplayName);
    }
    if (isEnvFrozen) {
      return t('{0} 已单独断网冻结保护，其他隔离环境不受影响', t(app.name));
    }
    if (runtime?.needsReconnect) {
      return t('已选择新出口「{0}」，需重载通道后生效', exitDisplayName);
    }
    if (trackedCount > 0) {
      return t('{0} · {1} 持续保护中（{2} 进程）', t(app.name), exitDisplayName, trackedCount);
    }
    return t('{0} · {1} 已就绪', t(app.name), exitDisplayName);
  })();

  const isConnecting = globalStatus === 'CONNECTING' || globalStatus === 'CHECKING';

  return (
    <div className="flex-1 min-h-0 flex flex-col bg-warm-card overflow-hidden">
      {/* Environment Top Bar */}
      <div className="shrink-0 px-5 pt-4 pb-3 border-b border-warm-border/70 flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex items-center gap-2 min-w-0">
          <h2 className="text-base font-semibold text-warm-ink truncate">{t(app.name)}</h2>
          <span className="text-[10.5px] px-2 py-0.5 rounded-full bg-warm-panel border border-warm-border text-warm-muted shrink-0">
            {kindFullLabel(app.kind, t)}
          </span>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <div className="flex items-center gap-1.5">
            <span className="text-[11px] text-warm-muted">{t('绑定出口')}</span>
            <select
              value={app.profileId || ''}
              disabled={busy || isConnecting}
              onChange={(e) => onChangeExitProfile(app, e.target.value)}
              className="rounded-xl border border-warm-border bg-warm-panel px-2.5 py-1 text-xs font-medium text-warm-ink focus:outline-none focus:ring-2 focus:ring-warm-primary/30 max-w-[210px]"
            >
              <option value="">{t('跟随默认（{0}）', defaultExitLabel)}</option>
              <option value="__subscription_only__">{t('仅前置订阅代理')}</option>
              <option value="__direct_bypass__" disabled={!hasActiveDomainRules}>
                {hasActiveDomainRules ? t('默认直连（仅分流域名走代理）') : t('默认直连（仅分流域名走代理 · 需先启用分流规则）')}
              </option>
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                  {p.regionTag ? ` · ${t(p.regionTag)}` : ''}
                </option>
              ))}
            </select>
          </div>

          <button
            type="button"
            onClick={onOpenAppConfig}
            title={t('配置 {0} 路径、参数与独立数据目录', t(app.name))}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-xl border border-warm-border bg-white hover:bg-stone-50 text-xs text-warm-ink transition-colors"
          >
            <Settings2 className="w-3.5 h-3.5 text-warm-muted" />
            <span>{t('环境配置')}</span>
          </button>
        </div>
      </div>

      {/* Main Content */}
      <div className="flex-1 min-h-0 overflow-y-auto px-5 py-3">
        <div className="max-w-[680px] w-full mx-auto space-y-3 pb-2">
        {runtime?.needsReconnect && isConnected && (
          <div className="rounded-xl bg-amber-50 border border-amber-200 px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div className="flex items-center gap-2 text-xs text-amber-900 min-w-0">
              <AlertTriangle className="w-4 h-4 text-amber-600 shrink-0" />
              <span className="truncate">
                {t('该环境的绑定出口或域名分流规则已变更，点击一键平滑重载生效（应用无需重启）')}
              </span>
            </div>
            <button
              type="button"
              disabled={busy}
              onClick={onReloadChannels}
              className="inline-flex items-center gap-1 px-3 py-1 rounded-full bg-amber-600 hover:bg-amber-700 text-white text-[11px] font-semibold shrink-0 disabled:opacity-50 transition-colors"
            >
              <RefreshCw className="w-3 h-3" />
              <span>{t('重载通道以应用新配置')}</span>
            </button>
          </div>
        )}

        <StatusHero
          compact
          status={displayStatus}
          profileName={exitDisplayName}
          hasProfiles={hasReadyChannel}
          subtitle={heroSubtitle}
        />

        {hasReadyChannel ? (
          <CheckPanel
            snapshot={dashboard.state}
            displayStatus={displayStatus}
            activeProfileId={effectiveProfileId}
            profile={boundProfile}
            runtime={runtime}
            gate={runtime?.gateReport ?? (app.profileId ? undefined : dashboard.gate)}
            lastHeartbeatAt={dashboard.lastHeartbeatAt}
            masked={masked}
            probing={probing}
            domainRouteBadges={domainRouteBadges}
            onToggleMask={onToggleMask}
            onLockMeasuredIP={onLockMeasuredIP}
            onProbeExit={onProbeExit}
          />
        ) : (
          <FirstRunCard
            onOpenProfiles={onOpenNetwork}
            onOpenSubscription={onOpenNetwork}
          />
        )}

        {/* Per-Environment Action Bar */}
        <div className="mt-auto pt-1 flex flex-col gap-2">
          {!isConnected ? (
            <button
              type="button"
              disabled={!hasReadyChannel || busy || isConnecting}
              onClick={onConnectAll}
              className="w-full py-2.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-[13px] font-semibold shadow-sm inline-flex items-center justify-center gap-2 disabled:opacity-55 transition-all"
            >
              <PlugZap className="w-4 h-4" />
              <span>
                {isConnecting
                  ? t('正在检查通道...')
                  : globalStatus === 'FROZEN'
                    ? t('重新连接全部通道')
                    : t('连接并检查专线')}
              </span>
            </button>
          ) : isEnvFrozen ? (
            <div className="flex flex-col gap-2">
              <button
                type="button"
                disabled={busy}
                onClick={onResumeApp}
                className="w-full py-2.5 rounded-full bg-emerald-600 hover:bg-emerald-700 text-white text-[13px] font-semibold shadow-sm inline-flex items-center justify-center gap-2 disabled:opacity-60 transition-all"
              >
                <ShieldCheck className="w-4 h-4" />
                <span>{t('恢复此环境通道')}</span>
              </button>

              {trackedCount > 0 && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={onCloseAppProcesses}
                  className="w-full py-2 rounded-full bg-stone-100 hover:bg-red-50 hover:text-red-700 border border-warm-border text-warm-ink text-xs font-medium inline-flex items-center justify-center gap-1.5 transition-colors"
                >
                  <Square className="w-3.5 h-3.5" />
                  <span>{t('关闭此环境进程 ({0})', trackedCount)}</span>
                </button>
              )}
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              <button
                type="button"
                disabled={busy || Boolean(runtime?.needsReconnect) || app.enabled === false}
                onClick={onLaunchApp}
                className="w-full py-2.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-[13px] font-semibold shadow-sm inline-flex items-center justify-center gap-2 disabled:opacity-55 transition-all"
              >
                <Play className="w-4 h-4 fill-current" />
                <span>
                  {app.enabled === false
                    ? t('{0} 已停用（请在环境配置中启用）', app.name)
                    : t('打开 {0}', app.name)}
                </span>
              </button>

              {trackedCount > 0 && (
                <div className="grid grid-cols-2 gap-2">
                  <button
                    type="button"
                    disabled={busy}
                    onClick={onFreezeApp}
                    className="py-2 rounded-full bg-amber-50 hover:bg-amber-100 text-amber-800 border border-amber-200 text-xs font-medium inline-flex items-center justify-center gap-1.5 transition-colors"
                  >
                    <ShieldBan className="w-3.5 h-3.5" />
                    <span>{t('冻结/断开此环境')}</span>
                  </button>

                  <button
                    type="button"
                    disabled={busy}
                    onClick={onCloseAppProcesses}
                    className="py-2 rounded-full bg-stone-100 hover:bg-red-50 hover:text-red-700 hover:border-red-200 border border-warm-border text-warm-ink text-xs font-medium inline-flex items-center justify-center gap-1.5 transition-colors"
                  >
                    <Square className="w-3.5 h-3.5" />
                    <span>{t('关闭此环境进程 ({0})', trackedCount)}</span>
                  </button>
                </div>
              )}
            </div>
          )}

          <p className="text-[11px] text-center text-warm-muted leading-snug pb-1">
            {t('单环境冻结仅切断当前环境并保持其余环境正常运转；需退出请关闭所有受控窗口或使用托盘安全退出。')}
          </p>
        </div>
        </div>
      </div>
    </div>
  );
}
