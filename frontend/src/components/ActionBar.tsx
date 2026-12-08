import { useEffect, useRef, useState } from 'react';
import { ChevronDown, Cpu, Loader2, Settings2, Star, Terminal, AppWindow } from 'lucide-react';
import type { config } from '../wailsjs/go/models';

interface ActionBarProps {
  status: string;
  hasProfiles: boolean;
  busy: boolean;
  apps: config.TargetApp[];
  profiles: config.ProfileView[];
  activeApp?: config.TargetApp;
  onOpenSetup: () => void;
  onConnect: () => void;
  onLaunchApp: (appId: string) => void;
  onSelectActiveApp: (appId: string) => void;
  onOpenAppSettings: () => void;
  onDisconnect: () => void;
  onCloseAndExitProtection: () => void;
}

export function ActionBar({
  status,
  hasProfiles,
  busy,
  apps,
  profiles,
  activeApp,
  onOpenSetup,
  onConnect,
  onLaunchApp,
  onSelectActiveApp,
  onOpenAppSettings,
  onDisconnect,
  onCloseAndExitProtection,
}: ActionBarProps) {
  const [menuOpen, setMenuOpen] = useState(false);
  const menuWrapRef = useRef<HTMLDivElement>(null);
  const isChecking = busy || status === 'CONNECTING' || status === 'CHECKING';

  useEffect(() => {
    if (!menuOpen) return;
    const handleOutside = (e: MouseEvent) => {
      if (menuWrapRef.current && !menuWrapRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    };
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMenuOpen(false);
    };
    document.addEventListener('mousedown', handleOutside);
    document.addEventListener('keydown', handleKey);
    return () => {
      document.removeEventListener('mousedown', handleOutside);
      document.removeEventListener('keydown', handleKey);
    };
  }, [menuOpen]);

  const enabledApps = apps.filter((a) => a.enabled);
  const menuApps = enabledApps.length > 0 ? enabledApps : apps;
  const primaryApp = activeApp ?? menuApps[0];
  const primaryName = primaryApp?.name || 'Antigravity';

  return (
    <div className="flex flex-col gap-2.5 airlock-action-bar">
      {!hasProfiles ? (
        <button
          type="button"
          onClick={onOpenSetup}
          className="w-full py-3 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-sm font-semibold shadow-sm transition-all active:scale-[0.99]"
        >
          配置首条静态 ISP 专线
        </button>
      ) : isChecking ? (
        <button
          type="button"
          disabled
          className="w-full py-3 rounded-full bg-amber-500/90 text-white text-sm font-semibold inline-flex items-center justify-center gap-2 cursor-wait"
        >
          <Loader2 className="w-4 h-4 animate-spin" />
          <span>{status === 'CHECKING' ? '正在校验出口与防泄漏...' : '正在连接链式通道...'}</span>
        </button>
      ) : status === 'READY' || status === 'RUNNING' ? (
        <div className="flex flex-col gap-2">
          <div ref={menuWrapRef} className="relative">
            {menuOpen && (
              <div className="absolute bottom-full right-0 mb-2 w-[280px] max-h-[250px] overflow-y-auto rounded-2xl bg-white border border-warm-border shadow-xl p-1.5 z-30 flex flex-col gap-0.5">
                <div className="px-2.5 py-1 text-[10.5px] font-medium text-warm-muted">
                  并发隔离启动（点击即开启受控实例）
                </div>
                {menuApps.map((app) => {
                  const isPrimary = app.id === primaryApp?.id;
                  return (
                    <div
                      key={app.id}
                      className={`flex items-center gap-1 rounded-xl px-1.5 py-1 transition-colors ${
                        isPrimary ? 'bg-red-50/70' : 'hover:bg-stone-100'
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => {
                          setMenuOpen(false);
                          onLaunchApp(app.id);
                        }}
                        className="flex-1 min-w-0 flex items-center gap-2 text-left px-1.5 py-1 rounded-lg"
                      >
                        <AppKindMiniIcon kind={app.kind} />
                        <span className="text-xs font-medium text-warm-ink truncate flex-1">
                          {app.name}
                        </span>
                        {app.profileId && (
                          <span className="text-[9.5px] px-1.5 py-0.5 rounded bg-blue-50 text-blue-700 border border-blue-200 max-w-[74px] truncate shrink-0">
                            {resolveAppExitLabel(app.profileId, profiles)}
                          </span>
                        )}
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-stone-100 text-warm-muted shrink-0">
                          {kindShortLabel(app.kind)}
                        </span>
                      </button>

                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          if (!isPrimary) {
                            onSelectActiveApp(app.id);
                          }
                        }}
                        title={isPrimary ? '当前默认主入口' : '设为默认主入口'}
                        className={`p-1.5 rounded-lg shrink-0 transition-colors ${
                          isPrimary
                            ? 'text-amber-500 cursor-default'
                            : 'text-stone-300 hover:text-amber-500 hover:bg-stone-200/60'
                        }`}
                      >
                        <Star className={`w-3.5 h-3.5 ${isPrimary ? 'fill-amber-400' : ''}`} />
                      </button>
                    </div>
                  );
                })}

                <div className="my-1 border-t border-warm-border/70" />
                <button
                  type="button"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenAppSettings();
                  }}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-xl text-[11.5px] font-medium text-warm-muted hover:text-warm-ink hover:bg-stone-100 transition-colors"
                >
                  <Settings2 className="w-3.5 h-3.5" />
                  <span>管理 / 添加 AI 工具（Codex / Claude...）</span>
                </button>
              </div>
            )}

            <div className="w-full rounded-full bg-warm-primary text-white shadow-sm flex items-stretch overflow-hidden">
              <button
                type="button"
                onClick={() => {
                  setMenuOpen(false);
                  onLaunchApp(primaryApp?.id || '');
                }}
                className="flex-1 min-w-0 py-3 pl-5 pr-2 text-sm font-semibold hover:bg-warm-primaryHover transition-colors truncate text-center active:scale-[0.99]"
              >
                打开 {primaryName}
              </button>
              <div className="w-px bg-white/25 my-2 shrink-0" />
              <button
                type="button"
                onClick={() => setMenuOpen((o) => !o)}
                title="切换或并发启动其他受控 AI 工具"
                aria-label="选择其他受控应用"
                className="px-3.5 hover:bg-warm-primaryHover transition-colors inline-flex items-center justify-center shrink-0"
              >
                <ChevronDown className={`w-4 h-4 transition-transform duration-150 ${menuOpen ? 'rotate-180' : ''}`} />
              </button>
            </div>
          </div>

          <button
            type="button"
            onClick={onDisconnect}
            className="w-full py-2.5 rounded-full bg-stone-100 hover:bg-stone-200/80 text-warm-ink text-xs font-medium transition-colors"
          >
            断开通道
          </button>
        </div>
      ) : status === 'FROZEN' ? (
        <div className="flex flex-col gap-2">
          <button
            type="button"
            onClick={onConnect}
            className="w-full py-3 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-sm font-semibold shadow-sm transition-all active:scale-[0.99]"
          >
            重新连接通道
          </button>
          <button
            type="button"
            onClick={onCloseAndExitProtection}
            className="w-full py-2.5 rounded-full bg-stone-100 hover:bg-stone-200/80 text-warm-ink text-xs font-medium transition-colors"
          >
            关闭受控应用并退出保护
          </button>
        </div>
      ) : (
        <button
          type="button"
          onClick={onConnect}
          className="w-full py-3 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-sm font-semibold shadow-sm transition-all active:scale-[0.99]"
        >
          连接并检查专线
        </button>
      )}

      <p className="text-[11px] text-center text-warm-muted leading-relaxed px-2">
        先检查网络，再确认进入。断开通道会保留窗口、任务和登录状态，并保持防泄漏断网保护。
      </p>
    </div>
  );
}

function kindShortLabel(kind: string): string {
  switch (kind) {
    case 'cli_terminal':
      return 'CLI';
    case 'electron':
      return 'Electron';
    default:
      return '原生';
  }
}

function resolveAppExitLabel(profileId: string, profiles: config.ProfileView[]): string {
  if (profileId === '__subscription_only__') {
    return '仅订阅';
  }
  const found = (profiles ?? []).find((p) => p.id === profileId);
  return found ? found.name : '独立通道';
}

function AppKindMiniIcon({ kind }: { kind: string }) {
  switch (kind) {
    case 'cli_terminal':
      return <Terminal className="w-3.5 h-3.5 text-emerald-700 shrink-0" />;
    case 'electron':
      return <AppWindow className="w-3.5 h-3.5 text-warm-primary shrink-0" />;
    default:
      return <Cpu className="w-3.5 h-3.5 text-stone-600 shrink-0" />;
  }
}
