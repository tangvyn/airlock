import { AlertTriangle, Eye, EyeOff, Lock, RefreshCw, Route } from 'lucide-react';
import type { config, main, probe, state } from '../wailsjs/go/models';
import { formatDNSExits, formatTimeHMS, maskIP } from '../lib/format';

interface CheckPanelProps {
  snapshot: state.Snapshot;
  displayStatus: string;
  activeProfileId?: string;
  profile?: config.ProfileView;
  runtime?: main.AppRuntimeInfo;
  gate?: probe.GateReport;
  lastHeartbeatAt?: unknown;
  masked: boolean;
  probing?: boolean;
  domainRouteBadges?: string[];
  onToggleMask: () => void;
  onLockMeasuredIP: (profileId: string) => void;
  onProbeExit?: () => void;
}

export function CheckPanel({
  snapshot,
  displayStatus,
  activeProfileId,
  profile,
  runtime,
  gate,
  lastHeartbeatAt,
  masked,
  probing = false,
  domainRouteBadges = [],
  onToggleMask,
  onLockMeasuredIP,
  onProbeExit,
}: CheckPanelProps) {
  const effectiveProfileId = runtime?.boundProfileId || activeProfileId || '';
  const isDirectBypass = effectiveProfileId === '__direct_bypass__';
  const isSubOnly = effectiveProfileId === '__subscription_only__' || (!isDirectBypass && !profile);

  const expectedIpDisplay = isDirectBypass
    ? '默认直连（仅分流域名走代理）'
    : isSubOnly
      ? '仅前置订阅代理（免静态 ISP）'
      : profile?.expectedIp
        ? `${maskIP(profile.expectedIp, masked)}${profile.regionTag ? ` · ${profile.regionTag}` : ''}`
        : '未锁定（实测后可一键锁定）';

  const measuredIpDisplay = gate?.ip?.measuredIp
    ? `${maskIP(gate.ip.measuredIp, masked)}${gate.ip.country ? ` · ${gate.ip.country}` : ''}`
    : displayStatus === 'CONNECTING' || displayStatus === 'CHECKING' || probing
      ? '探测中...'
      : runtime?.needsReconnect
        ? '需重载通道挂载新出口'
        : '待检测';

  const dnsDisplay = gate?.dns
    ? gate.dns.exits && gate.dns.exits.length > 0
      ? formatDNSExits(gate.dns.exits, masked)
      : gate.dns.ok
        ? '已通过远程 DNS 校验'
        : gate.dns.message
    : '待检测';

  const tzDisplay = gate?.timezone?.displaySummary || '待检测';

  const envTracked = runtime?.trackedCount ?? snapshot.trackedPidCount ?? 0;
  const envIntercepted = runtime?.interceptedPackets ?? 0;
  const envBlocked = runtime?.blockedPackets ?? snapshot.blockedPackets ?? 0;

  const bypassDisplay = (() => {
    if (displayStatus === 'ENV_FROZEN') {
      return `单环境冻结保护中（受控 ${envTracked} 进程 · 已阻断 ${envBlocked} 包）`;
    }
    if (displayStatus === 'FROZEN') {
      return `全局断网冻结生效中，已拦截 ${snapshot.blockedPackets ?? 0} 个外网包`;
    }
    if (displayStatus === 'RUNNING') {
      return `受控 ${envTracked} 进程 · WinDivert 接管 ${envIntercepted} 包`;
    }
    if (gate?.bypass?.message) {
      return gate.bypass.message;
    }
    return '连接时自动校验 WinDivert 与防绕行驱动';
  })();

  const canOneClickLock =
    !isDirectBypass &&
    !isSubOnly &&
    Boolean(profile?.id) &&
    Boolean(gate?.ip?.measuredIp) &&
    (!profile?.expectedIp || profile.expectedIp !== gate?.ip?.measuredIp) &&
    (snapshot.status === 'READY' || snapshot.status === 'RUNNING') &&
    !runtime?.needsReconnect;

  const canRefreshProbe =
    Boolean(onProbeExit) &&
    (snapshot.status === 'READY' || snapshot.status === 'RUNNING') &&
    !runtime?.needsReconnect;

  const conclusionMeta = resolveConclusion(displayStatus, gate, snapshot, runtime);
  const heartbeatTime = formatTimeHMS(gate?.checkedAt ?? lastHeartbeatAt);

  return (
    <section className="rounded-2xl bg-warm-panel border border-warm-border p-4 flex flex-col gap-2.5">
      <div className="flex items-center justify-between pb-1 border-b border-warm-border/70">
        <span className="text-[11px] font-medium text-warm-muted tracking-wide">
          环境通道体检与防泄漏状态
        </span>
        <div className="flex items-center gap-1">
          {canRefreshProbe && (
            <button
              type="button"
              disabled={probing}
              onClick={onProbeExit}
              title="对该环境当前绑定出口发起实测"
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-lg text-[11px] text-warm-muted hover:text-warm-ink hover:bg-stone-200/60 transition-colors disabled:opacity-50"
            >
              <RefreshCw className={`w-3 h-3 ${probing ? 'animate-spin' : ''}`} />
              <span>{probing ? '实测中' : '实测此出口'}</span>
            </button>
          )}
          <button
            type="button"
            onClick={onToggleMask}
            title={masked ? '显示明文 IP' : '隐藏脱敏 IP'}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded-lg text-[11px] text-warm-muted hover:text-warm-ink hover:bg-stone-200/60 transition-colors"
          >
            {masked ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
            <span>{masked ? '脱敏' : '明文'}</span>
          </button>
        </div>
      </div>

      <div className="flex flex-col gap-2 text-xs">
        <InfoRow label="指定出口" value={expectedIpDisplay} />

        <div className="flex items-center justify-between gap-2">
          <span className="text-warm-muted shrink-0">专用实测</span>
          <div className="flex items-center gap-1.5 min-w-0 justify-end">
            <span className="font-medium text-warm-ink truncate font-mono text-[11.5px]">
              {measuredIpDisplay}
            </span>
            {gate?.chainLatencyMs && gate.chainLatencyMs > 0 ? (
              <span className="text-[10.5px] px-1.5 py-0.2 rounded bg-emerald-50 text-emerald-700 border border-emerald-200 shrink-0">
                {gate.chainLatencyMs}ms
              </span>
            ) : null}
            {canOneClickLock && profile && (
              <button
                type="button"
                onClick={() => onLockMeasuredIP(profile.id)}
                className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-amber-50 hover:bg-amber-100 text-amber-800 border border-amber-200 text-[10.5px] font-medium shrink-0 transition-colors"
              >
                <Lock className="w-2.5 h-2.5" />
                锁定
              </button>
            )}
          </div>
        </div>

        <InfoRow label="DNS 出口" value={dnsDisplay} mono />
        <InfoRow label="本机时区" value={tzDisplay} />
        <InfoRow label="禁止绕行" value={bypassDisplay} />
      </div>

      <div className="border-t border-warm-border/70 pt-2 flex flex-col gap-1">
        <div className="flex items-center gap-1.5 text-xs">
          <span className={`w-2 h-2 rounded-full shrink-0 ${conclusionMeta.dotClass}`} />
          <span className={`font-medium leading-snug ${conclusionMeta.textClass}`}>
            {conclusionMeta.text}
          </span>
        </div>
        {(snapshot.status === 'READY' || snapshot.status === 'RUNNING') && gate?.checkedAt && (
          <p className="text-[11px] text-warm-muted pl-3.5">
            最近实测 {heartbeatTime}，通道持续监测中
          </p>
        )}
        {isDirectBypass && (
          <div className="mt-0.5 pl-3.5 flex items-center gap-1.5 text-[11px] text-amber-900 bg-amber-50 border border-amber-200 rounded-lg px-2 py-1">
            <AlertTriangle className="w-3.5 h-3.5 shrink-0 text-amber-600" />
            <span>按域名分流模式：仅命中规则域名走代理，其余经物理网卡直连</span>
          </div>
        )}
        {domainRouteBadges.length > 0 && (
          <div className="mt-0.5 pl-3.5 flex items-center gap-1.5 text-[11px] text-blue-800 bg-blue-50/70 border border-blue-200/80 rounded-lg px-2 py-1">
            <Route className="w-3 h-3 shrink-0 text-blue-600" />
            <span className="truncate">
              已启用 {domainRouteBadges.length} 条插件分流：{domainRouteBadges.join(' · ')}
            </span>
          </div>
        )}
      </div>
    </section>
  );
}

function InfoRow({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <span className="text-warm-muted shrink-0">{label}</span>
      <span
        title={value}
        className={`text-warm-ink font-medium text-right truncate ${mono ? 'font-mono text-[11.5px]' : ''}`}
      >
        {value}
      </span>
    </div>
  );
}

function resolveConclusion(
  displayStatus: string,
  gate: probe.GateReport | undefined,
  snapshot: state.Snapshot,
  runtime?: main.AppRuntimeInfo,
) {
  switch (displayStatus) {
    case 'ENV_FROZEN':
      return {
        dotClass: 'bg-amber-500',
        textClass: 'text-amber-800',
        text: '仅此环境已冻结断网保护，其他隔离环境正常运行；点击下方「恢复此环境通道」即可 0 秒恢复',
      };
    case 'READY':
    case 'RUNNING':
      if (runtime?.needsReconnect) {
        return {
          dotClass: 'bg-amber-500',
          textClass: 'text-amber-800',
          text: '已切换新绑定出口，点击上方「重载通道以应用新出口」使其生效',
        };
      }
      if (!gate) {
        return {
          dotClass: 'bg-emerald-500',
          textClass: 'text-emerald-800',
          text: '出口已挂载就绪，可点击「实测此出口」确认延迟与 DNS，或直接打开环境',
        };
      }
      if (gate.warningNote) {
        return {
          dotClass: 'bg-amber-500',
          textClass: 'text-amber-800',
          text: `检查通过，${gate.warningNote}`,
        };
      }
      return {
        dotClass: 'bg-emerald-500',
        textClass: 'text-emerald-800',
        text: gate.conclusion || '检查通过，入口可安全使用',
      };
    case 'FROZEN':
      return {
        dotClass: 'bg-orange-500',
        textClass: 'text-orange-800',
        text: '全部通道已断开，所有受控环境网络已冻结保护（重连可恢复，关闭窗口后自动解除拦截）',
      };
    case 'ERROR':
      return {
        dotClass: 'bg-red-500',
        textClass: 'text-red-700',
        text: snapshot.message || gate?.conclusion || '检查未通过',
      };
    case 'CONNECTING':
    case 'CHECKING':
      return {
        dotClass: 'bg-amber-500 animate-pulse',
        textClass: 'text-amber-800',
        text: snapshot.message || '正在执行网络与防泄漏检查...',
      };
    default:
      return {
        dotClass: 'bg-stone-400',
        textClass: 'text-warm-muted',
        text: '未启动隔离通道，点击下方按钮先体检再进入',
      };
  }
}
