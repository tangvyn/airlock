import { useLanguage, type Translate } from '../../i18n/Language';
import { Eye, EyeOff, Globe, PlugZap, Power } from 'lucide-react';

interface GlobalHeaderProps {
  status: string;
  totalTracked: number;
  hasReadyChannel: boolean;
  busy: boolean;
  masked: boolean;
  browserName?: string;
  selectedAppName?: string;
  selectedExitName?: string;
  onToggleMask: () => void;
  onOpenBrowser: () => void;
  onConnectAll: () => void;
  onDisconnectAll: () => void;
}

export function GlobalHeader({
  status,
  totalTracked,
  hasReadyChannel,
  busy,
  masked,
  browserName,
  selectedAppName,
  selectedExitName,
  onToggleMask,
  onOpenBrowser,
  onConnectAll,
  onDisconnectAll,
}: GlobalHeaderProps) {
  const { language, setLanguage, t } = useLanguage();
  const isConnected = status === 'READY' || status === 'RUNNING';
  const isConnecting = status === 'CONNECTING' || status === 'CHECKING';
  const badge = resolveGlobalBadge(t, status, totalTracked);

  const browserTooltip = selectedAppName
    ? t('打开隔离登录浏览器 ({0})，将跟随「{1}」出口：{2}', browserName || 'Edge/Chrome', selectedAppName, selectedExitName || t('默认'))
    : t('打开隔离登录浏览器 ({0})', browserName || 'Chrome/Edge');

  return (
    <header className="h-[52px] shrink-0 bg-warm-card border-b border-warm-border px-4 flex items-center justify-between gap-3">
      <div className="flex items-center gap-3 min-w-0">
        <div className="flex items-center gap-2 shrink-0">
          <div className="w-7 h-7 rounded-xl bg-warm-panel border border-warm-border flex items-center justify-center text-warm-primary">
            <svg viewBox="0 0 24 24" className="w-4 h-4" fill="none">
              <path
                d="M6.5 20V10.5C6.5 7.46 8.96 5 12 5C15.04 5 17.5 7.46 17.5 10.5V20"
                stroke="currentColor"
                strokeWidth="2.2"
                strokeLinecap="round"
              />
              <path d="M4.5 20H19.5" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" />
            </svg>
          </div>
          <span className="text-sm font-semibold text-warm-ink tracking-tight">Airlock</span>
        </div>

        <span
          className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] font-medium border truncate ${badge.pillClass}`}
        >
          <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${badge.dotClass}`} />
          <span className="truncate">{badge.label}</span>
        </span>
      </div>

      <div className="flex items-center gap-1.5 shrink-0">
        <div
          role="group"
          aria-label={t('界面语言')}
          className="inline-flex items-center h-[30px] p-0.5 rounded-xl border border-warm-border bg-warm-panel shrink-0"
        >
          <button
            type="button"
            lang="zh-CN"
            aria-pressed={language === 'zh-CN'}
            onClick={() => setLanguage('zh-CN')}
            title={t('切换到中文')}
            className={`h-full px-2 rounded-[9px] text-[11px] leading-none transition-colors whitespace-nowrap ${
              language === 'zh-CN'
                ? 'bg-white text-warm-ink font-semibold shadow-2xs border border-warm-border/70'
                : 'text-warm-muted hover:text-warm-ink font-medium'
            }`}
          >
            中
          </button>
          <button
            type="button"
            lang="en"
            aria-pressed={language === 'en'}
            onClick={() => setLanguage('en')}
            title={t('切换到英文')}
            className={`h-full px-2 rounded-[9px] text-[11px] leading-none transition-colors whitespace-nowrap ${
              language === 'en'
                ? 'bg-white text-warm-ink font-semibold shadow-2xs border border-warm-border/70'
                : 'text-warm-muted hover:text-warm-ink font-medium'
            }`}
          >
            EN
          </button>
        </div>

        <button
          type="button"
          onClick={onToggleMask}
          title={masked ? t('当前脱敏显示 IP，点击显示明文') : t('当前明文显示 IP，点击切换脱敏')}
          className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-warm-border bg-warm-panel hover:bg-stone-100 text-[11px] text-warm-ink transition-colors whitespace-nowrap shrink-0"
        >
          {masked ? <EyeOff className="w-3.5 h-3.5 text-warm-muted" /> : <Eye className="w-3.5 h-3.5 text-warm-primary" />}
          <span>{masked ? t('脱敏') : t('明文')}</span>
        </button>

        <button
          type="button"
          disabled={!isConnected || busy}
          onClick={onOpenBrowser}
          title={isConnected ? browserTooltip : t('请先连接全局通道后再启动隔离浏览器')}
          className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-xl border border-warm-border bg-white hover:bg-stone-50 text-[11px] font-medium text-warm-ink disabled:opacity-45 disabled:cursor-not-allowed transition-colors whitespace-nowrap shrink-0"
        >
          <Globe className="w-3.5 h-3.5 text-warm-muted" />
          <span>{t('隔离浏览器')}</span>
        </button>

        {isConnected ? (
          <button
            type="button"
            disabled={busy}
            onClick={onDisconnectAll}
            title={t('断开全部通道；若有运行中进程将进入全局冻结保护')}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-rose-200 bg-rose-50/70 hover:bg-rose-100 text-[11px] font-semibold text-rose-700 disabled:opacity-50 transition-colors whitespace-nowrap shrink-0"
          >
            <Power className="w-3.5 h-3.5" />
            <span>{t('全局断开')}</span>
          </button>
        ) : (
          <button
            type="button"
            disabled={!hasReadyChannel || busy || isConnecting}
            onClick={onConnectAll}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-warm-primary hover:bg-warm-primaryHover text-[11px] font-semibold text-white disabled:opacity-50 transition-colors whitespace-nowrap shrink-0"
          >
            <PlugZap className="w-3.5 h-3.5" />
            <span>{isConnecting ? t('连接中...') : status === 'FROZEN' ? t('全局重连') : t('连接全部通道')}</span>
          </button>
        )}
      </div>
    </header>
  );
}

function resolveGlobalBadge(t: Translate, status: string, totalTracked: number) {
  switch (status) {
    case 'RUNNING':
      return {
        label: t('运行保护中 · 共 {0} 进程', totalTracked),
        pillClass: 'bg-emerald-50 border-emerald-200 text-emerald-800',
        dotClass: 'bg-emerald-500',
      };
    case 'READY':
      return {
        label: t('通道就绪'),
        pillClass: 'bg-emerald-50/70 border-emerald-200 text-emerald-700',
        dotClass: 'bg-emerald-500',
      };
    case 'FROZEN':
      return {
        label: t('全部已冻结 · {0} 进程断网保护', totalTracked),
        pillClass: 'bg-orange-50 border-orange-200 text-orange-800',
        dotClass: 'bg-orange-500',
      };
    case 'CONNECTING':
    case 'CHECKING':
      return {
        label: t('正在连接体检...'),
        pillClass: 'bg-amber-50 border-amber-200 text-amber-800',
        dotClass: 'bg-amber-500 animate-pulse',
      };
    case 'ERROR':
      return {
        label: t('通道异常'),
        pillClass: 'bg-red-50 border-red-200 text-red-700',
        dotClass: 'bg-red-500',
      };
    default:
      return {
        label: t('未连接'),
        pillClass: 'bg-warm-panel border-warm-border text-warm-muted',
        dotClass: 'bg-stone-400',
      };
  }
}
