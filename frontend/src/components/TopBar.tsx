import { ChevronDown, GlobeLock, Settings } from 'lucide-react';
import type { config } from '../wailsjs/go/models';

interface TopBarProps {
  profiles: config.ProfileView[];
  activeProfileId: string;
  isSubOnly: boolean;
  canSwitchProfile: boolean;
  canOpenBrowser: boolean;
  browserName?: string;
  onSelectProfile: (id: string) => void;
  onOpenBrowser: () => void;
  onOpenSettings: () => void;
}

export function TopBar({
  profiles,
  activeProfileId,
  isSubOnly,
  canSwitchProfile,
  canOpenBrowser,
  browserName,
  onSelectProfile,
  onOpenBrowser,
  onOpenSettings,
}: TopBarProps) {
  const selectValue = isSubOnly
    ? '__subscription_only__'
    : (profiles.find((p) => p.id === activeProfileId)?.id ?? profiles[0]?.id ?? '__subscription_only__');

  return (
    <header className="flex items-center justify-between gap-2 pb-1">
      <div className="relative flex items-center min-w-0">
        {profiles.length > 0 || isSubOnly ? (
          <div className="relative inline-flex items-center">
            <select
              value={selectValue}
              disabled={!canSwitchProfile}
              onChange={(e) => onSelectProfile(e.target.value)}
              title={canSwitchProfile ? '切换默认出口通道' : '通道运行中，请先断开后再切换通道'}
              className={`appearance-none bg-transparent pr-6 pl-1 py-1 text-sm font-semibold text-warm-ink rounded-lg transition-colors focus:outline-none ${
                canSwitchProfile
                  ? 'hover:bg-stone-100 cursor-pointer'
                  : 'opacity-80 cursor-not-allowed'
              }`}
            >
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                  {p.regionTag ? ` · ${p.regionTag}` : ''}
                </option>
              ))}
              <option value="__subscription_only__">仅前置订阅代理 · 免静态 ISP</option>
            </select>
            <ChevronDown className="w-3.5 h-3.5 text-warm-muted pointer-events-none absolute right-1.5" />
          </div>
        ) : (
          <span className="text-sm font-semibold text-warm-ink px-1">Airlock 专用入口</span>
        )}
      </div>

      <div className="flex items-center gap-1.5 shrink-0">
        <button
          type="button"
          onClick={onOpenBrowser}
          disabled={!canOpenBrowser}
          title={
            canOpenBrowser
              ? `打开隔离登录浏览器 (${browserName || 'Edge/Chrome'})`
              : '请先连接并通过专线检查后再打开隔离浏览器'
          }
          className={`p-2 rounded-xl border transition-all ${
            canOpenBrowser
              ? 'border-warm-border bg-white text-warm-ink hover:bg-stone-50 hover:border-stone-300 shadow-2xs'
              : 'border-transparent text-stone-300 cursor-not-allowed'
          }`}
        >
          <GlobeLock className="w-4 h-4" />
        </button>

        <button
          type="button"
          onClick={onOpenSettings}
          title="打开设置抽屉"
          className="p-2 rounded-xl border border-warm-border bg-white text-warm-ink hover:bg-stone-50 hover:border-stone-300 transition-all shadow-2xs"
        >
          <Settings className="w-4 h-4" />
        </button>
      </div>
    </header>
  );
}
