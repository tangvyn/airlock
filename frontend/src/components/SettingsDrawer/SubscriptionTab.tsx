import { useLanguage } from '../../i18n/Language';
import { useState } from 'react';
import { Gauge, Loader2, RefreshCw, ShieldAlert } from 'lucide-react';
import {
  RefreshSubscription,
  SaveSubscription,
  SelectFrontlineNode,
  TestFrontlineDelays,
} from '../../wailsjs/go/main/App';
import { config } from '../../wailsjs/go/models';

interface SubscriptionTabProps {
  cfg: config.ConfigView;
  gatewayStatus: string;
  activeFrontlineNode?: string;
  onConfigUpdated: (next: config.ConfigView) => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

export function SubscriptionTab({
  cfg,
  gatewayStatus,
  activeFrontlineNode,
  onConfigUpdated,
  onNotify,
}: SubscriptionTabProps) {
  const { t } = useLanguage();
  const sub = cfg.subscription;
  const [upstreamMode, setUpstreamMode] = useState(sub.upstreamMode || 'subscription');
  const [subUrl, setSubUrl] = useState('');
  const [manualUri, setManualUri] = useState('');
  const [fetchMode, setFetchMode] = useState(sub.fetchMode || 'physical_direct');
  const [autoUpdateHours, setAutoUpdateHours] = useState(sub.autoUpdateHours || 24);
  const [dispatchMode, setDispatchMode] = useState(sub.dispatchMode || 'auto');
  const [regionFilterRegex, setRegionFilterRegex] = useState(
    sub.regionFilterRegex || '台湾|香港|日本|新加坡|TW|HK|JP|SG',
  );
  const [manualNodeName, setManualNodeName] = useState(sub.manualNodeName || '');

  const [saving, setSaving] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [testingDelays, setTestingDelays] = useState(false);
  const [delays, setDelays] = useState<Record<string, number>>({});
  const [directFetchError, setDirectFetchError] = useState('');

  const buildInput = (overrideFetchMode?: string) =>
    new config.SubscriptionInput({
      upstreamMode,
      url: subUrl,
      clearUrl: false,
      fetchMode: overrideFetchMode || fetchMode,
      autoUpdateHours,
      dispatchMode,
      regionFilterRegex,
      manualNodeName,
      manualNodeRawUri: manualUri,
      clearManualNodeUri: false,
    });

  const handleSave = async () => {
    setSaving(true);
    try {
      const next = await SaveSubscription(buildInput());
      onConfigUpdated(next);
      setSubUrl('');
      setManualUri('');
      onNotify(t('前置代理订阅配置已保存'));
    } catch (err) {
      onNotify(String(err), true);
    } finally {
      setSaving(false);
    }
  };

  const runRefresh = async (overrideFetchMode?: string) => {
    setRefreshing(true);
    setDirectFetchError('');
    try {
      const saved = await SaveSubscription(buildInput(overrideFetchMode));
      onConfigUpdated(saved);
      setSubUrl('');
      const res = await RefreshSubscription();
      onConfigUpdated(res.config);
      onNotify(t('已更新 {0} 个前置节点', res.nodeCount));
    } catch (err) {
      const msg = String(err);
      if ((overrideFetchMode || fetchMode) === 'physical_direct') {
        setDirectFetchError(msg);
      }
      onNotify(msg, true);
    } finally {
      setRefreshing(false);
    }
  };

  const handleRetryViaSystemProxy = async () => {
    setFetchMode('system_proxy');
    await runRefresh('system_proxy');
  };

  const handleTestDelays = async () => {
    setTestingDelays(true);
    try {
      const map = await TestFrontlineDelays();
      setDelays(map);
      onNotify(t('节点测速完成'));
    } catch (err) {
      onNotify(String(err), true);
    } finally {
      setTestingDelays(false);
    }
  };

  const handleLockNode = async (nodeName: string) => {
    try {
      const next = await SelectFrontlineNode(nodeName);
      setDispatchMode('manual');
      setManualNodeName(nodeName);
      onConfigUpdated(next);
      onNotify(t('已锁定前置节点：{0}', nodeName));
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  return (
    <div className="flex flex-col gap-3 text-xs">
      <div className="rounded-2xl bg-white border border-warm-border p-3.5 flex flex-col gap-2.5">
        <span className="font-semibold text-warm-ink">{t('前置代理与出口接入方式')}</span>
        <div className="grid grid-cols-2 gap-1.5">
          {[
            { id: 'subscription', label: t('前置订阅 → 静态 ISP') },
            { id: 'subscription_only', label: t('仅前置订阅直出（免 ISP）') },
            { id: 'manual_node', label: t('手动单节点 → 静态 ISP') },
            { id: 'direct_isp', label: t('直连静态 ISP（无前置）') },
          ].map((m) => (
            <button
              key={m.id}
              type="button"
              onClick={() => setUpstreamMode(m.id)}
              className={`py-1.5 px-2 rounded-lg border text-[11.5px] font-medium transition-colors ${
                upstreamMode === m.id
                  ? 'bg-warm-primary text-white border-warm-primary'
                  : 'bg-warm-panel text-warm-ink border-warm-border hover:bg-stone-100'
              }`}
            >
              {m.label}
            </button>
          ))}
        </div>

        {upstreamMode === 'subscription_only' && (
          <p className="text-[11px] text-emerald-800 bg-emerald-50 border border-emerald-200 rounded-lg p-2.5">
            {t('无需购买或配置静态 ISP 档案：将直接通过下方订阅节点隔离出网，同样享有物理网卡直连、DNS 防泄漏与断网冻结保护。')}
          </p>
        )}

        {upstreamMode === 'direct_isp' && (
          <p className="text-[11px] text-warm-muted bg-warm-panel rounded-lg p-2.5">
            {t('直连模式将不经过前置跳板节点，直接经物理网卡连接您的静态 ISP 服务器。')}
          </p>
        )}

        {upstreamMode === 'manual_node' && (
          <label className="flex flex-col gap-1">
            <span className="text-[11px] text-warm-muted">
              {t('单节点分享链接（支持 ss / vmess / vless / trojan / hy2 / socks5 / http）')}
            </span>
            <input
              type="password"
              value={manualUri}
              onChange={(e) => setManualUri(e.target.value)}
              placeholder={sub.hasManualNodeUri ? t('已使用 DPAPI 加密保存，留空不修改') : t('粘贴节点分享链接...')}
              className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs font-mono"
            />
          </label>
        )}

        {(upstreamMode === 'subscription' || upstreamMode === 'subscription_only') && (
          <>
            <label className="flex flex-col gap-1">
              <span className="text-[11px] text-warm-muted">
                {t('前置代理订阅链接（支持 Clash YAML / Base64 / 通用订阅，DPAPI 加密存储）')}
              </span>
              <input
                type="password"
                value={subUrl}
                onChange={(e) => setSubUrl(e.target.value)}
                placeholder={sub.hasUrl ? t('已加密保存 ({0})，留空不修改', sub.maskedUrl) : 'https://...'}
                className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs font-mono"
              />
            </label>

            <div className="grid grid-cols-2 gap-2">
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('订阅拉取方式')}</span>
                <select
                  value={fetchMode}
                  onChange={(e) => setFetchMode(e.target.value)}
                  className="rounded-lg border border-warm-border px-2 py-1.5 bg-white"
                >
                  <option value="physical_direct">{t('物理网卡直连（推荐）')}</option>
                  <option value="system_proxy">{t('走当前系统代理拉取')}</option>
                </select>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('自动刷新间隔（小时）')}</span>
                <input
                  type="number"
                  min={1}
                  value={autoUpdateHours}
                  onChange={(e) => setAutoUpdateHours(Number(e.target.value) || 24)}
                  className="rounded-lg border border-warm-border px-2.5 py-1.5 font-mono"
                />
              </label>
            </div>

            <div className="grid grid-cols-2 gap-2">
              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('调度模式')}</span>
                <select
                  value={dispatchMode}
                  onChange={(e) => setDispatchMode(e.target.value)}
                  className="rounded-lg border border-warm-border px-2 py-1.5 bg-white"
                >
                  <option value="auto">{t('智能优选 + 自动故障切换')}</option>
                  <option value="manual">{t('手动锁定单个前置节点')}</option>
                </select>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11px] text-warm-muted">{t('地区关键词过滤（正则）')}</span>
                <input
                  value={regionFilterRegex}
                  onChange={(e) => setRegionFilterRegex(e.target.value)}
                  className="rounded-lg border border-warm-border px-2.5 py-1.5 font-mono"
                />
              </label>
            </div>

            {directFetchError && (
              <div className="rounded-xl bg-amber-50 border border-amber-200 p-2.5 flex flex-col gap-2">
                <div className="flex items-start gap-1.5 text-[11px] text-amber-900">
                  <ShieldAlert className="w-3.5 h-3.5 shrink-0 mt-0.5 text-amber-700" />
                  <span>{t('物理网卡直连拉取订阅失败，若机场订阅域名需代理访问，可一键改走当前系统代理重试。')}</span>
                </div>
                <button
                  type="button"
                  disabled={refreshing}
                  onClick={handleRetryViaSystemProxy}
                  className="self-start px-3 py-1 rounded-lg bg-amber-600 hover:bg-amber-700 text-white text-[11px] font-medium"
                >
                  {t('改用当前系统代理重试')}
                </button>
              </div>
            )}

            <div className="flex items-center justify-between pt-1">
              <button
                type="button"
                disabled={refreshing}
                onClick={() => runRefresh()}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-stone-100 hover:bg-stone-200 text-warm-ink font-medium"
              >
                {refreshing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <RefreshCw className="w-3.5 h-3.5" />}
                <span>{t('刷新订阅节点')}</span>
              </button>

              <button
                type="button"
                disabled={saving}
                onClick={handleSave}
                className="px-4 py-1.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white font-medium"
              >
                {saving ? t('保存中...') : t('保存配置')}
              </button>
            </div>
          </>
        )}

        {upstreamMode !== 'subscription' && upstreamMode !== 'subscription_only' && (
          <div className="flex justify-end pt-1">
            <button
              type="button"
              disabled={saving}
              onClick={handleSave}
              className="px-4 py-1.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white font-medium"
            >
              {saving ? t('保存中...') : t('保存配置')}
            </button>
          </div>
        )}
      </div>

      {(upstreamMode === 'subscription' || upstreamMode === 'subscription_only') && (
        <div className="rounded-2xl bg-white border border-warm-border p-3.5 flex flex-col gap-2">
          <div className="flex items-center justify-between">
            <div>
              <span className="font-semibold text-warm-ink">{t('前置节点列表（{0} 个）', sub.cachedNodes.length)}</span>
              {activeFrontlineNode && (
                <p className="text-[11px] text-emerald-700 mt-0.5">{t('当前生效前置：{0}', activeFrontlineNode)}</p>
              )}
            </div>
            <button
              type="button"
              disabled={testingDelays || (gatewayStatus !== 'READY' && gatewayStatus !== 'RUNNING')}
              onClick={handleTestDelays}
              title={gatewayStatus === 'READY' || gatewayStatus === 'RUNNING' ? t('测速全部前置节点') : t('连接专线后可执行真实延迟测速')}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-warm-border hover:bg-stone-50 disabled:opacity-50"
            >
              {testingDelays ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Gauge className="w-3.5 h-3.5" />}
              <span>{t('测速')}</span>
            </button>
          </div>

          {sub.cachedNodes.length === 0 ? (
            <p className="text-[11px] text-warm-muted py-2">{t('尚未拉取订阅节点')}</p>
          ) : (
            <div className="max-h-48 overflow-y-auto divide-y divide-warm-border/70 border border-warm-border rounded-xl">
              {sub.cachedNodes.map((n) => {
                const locked = dispatchMode === 'manual' && manualNodeName === n.name;
                const ms = delays[n.name];
                return (
                  <button
                    key={n.name}
                    type="button"
                    onClick={() => handleLockNode(n.name)}
                    className={`w-full px-3 py-2 flex items-center justify-between text-left hover:bg-stone-50 ${
                      locked ? 'bg-red-50/50' : ''
                    }`}
                  >
                    <div className="min-w-0 pr-2">
                      <div className="font-medium text-warm-ink truncate">
                        {locked ? '🔒 ' : ''}
                        {n.name}
                      </div>
                      <div className="text-[10.5px] text-warm-muted uppercase">{n.type}</div>
                    </div>
                    <span className="text-[11px] font-mono shrink-0 text-warm-muted">
                      {ms === undefined ? t('点击锁定') : ms < 0 ? t('超时') : `${ms}ms`}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
