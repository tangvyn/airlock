import { useLanguage } from '../../i18n/Language';
import { useEffect, useState } from 'react';
import { ChevronDown, ChevronRight, ShieldAlert, TriangleAlert } from 'lucide-react';
import type { QuitConfirmPayload } from '../../types/workbench';

interface QuitConfirmModalProps {
  payload: QuitConfirmPayload | null;
  onConfirmKillAndQuit: () => void;
  onConfirmQuitOnly: () => void;
  onCancel: () => void;
}

export function QuitConfirmModal({
  payload,
  onConfirmKillAndQuit,
  onConfirmQuitOnly,
  onCancel,
}: QuitConfirmModalProps) {
  const { language, t } = useLanguage();
  const [dangerExpanded, setDangerExpanded] = useState(false);
  const [confirmText, setConfirmText] = useState('');

  useEffect(() => {
    setDangerExpanded(false);
    setConfirmText('');
  }, [payload, language]);

  if (!payload || payload.totalTracked <= 0) return null;

  const confirmPhrase = t('我已确认');
  const canQuitOnly = confirmText.trim() === confirmPhrase;
  const envSummary =
    payload.environments.length > 0
      ? payload.environments.map((e) => t('{0}（{1} 进程）', t(e.name), e.trackedCount)).join(language === 'en' ? ', ' : '、')
      : t('{0} 个受控进程', payload.totalTracked);

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/40 backdrop-blur-[1.5px]">
      <div className="w-full max-w-[440px] rounded-2xl bg-white border border-warm-border shadow-2xl p-5 flex flex-col gap-3.5 max-h-[90vh] overflow-y-auto">
        <div className="flex items-center gap-2 text-orange-700">
          <ShieldAlert className="w-5 h-5 shrink-0" />
          <h3 className="text-sm font-semibold text-warm-ink">
            {t('仍有 {0} 个受控进程正在运行', payload.totalTracked)}
          </h3>
        </div>

        <div className="rounded-xl bg-warm-panel border border-warm-border px-3 py-2 text-xs text-warm-ink leading-relaxed">
          <span className="text-warm-muted">{t('运行中环境：')}</span>
          <span className="font-medium">{envSummary}</span>
        </div>

        <p className="text-xs text-warm-muted leading-relaxed">
          {t('为确保账号出口 IP 绝不暴露，强烈建议由 Airlock 统一关闭所有受控应用与终端窗口后再退出保护。')}
        </p>

        <div className="flex flex-col gap-2">
          <button
            type="button"
            onClick={onConfirmKillAndQuit}
            className="w-full py-2.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white text-xs font-semibold shadow-xs transition-colors"
          >
            {t('关闭全部受控进程并安全退出（推荐）')}
          </button>
          <button
            type="button"
            onClick={onCancel}
            className="w-full py-2 rounded-full bg-stone-100 hover:bg-stone-200 text-warm-ink text-xs font-medium transition-colors"
          >
            {t('取消（继续保留保护）')}
          </button>
        </div>

        {/* High-risk collapsible detach exit */}
        <div className="border-t border-warm-border pt-2.5 flex flex-col gap-2.5">
          <button
            type="button"
            onClick={() => setDangerExpanded((v) => !v)}
            className="inline-flex items-center justify-center gap-1 text-[11px] text-warm-muted hover:text-red-700 transition-colors self-center"
          >
            {dangerExpanded ? (
              <ChevronDown className="w-3.5 h-3.5" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5" />
            )}
            <span>{t('仅退出 Airlock（保留应用窗口不关闭）')}</span>
          </button>

          {dangerExpanded && (
            <div className="rounded-xl bg-red-50 border border-red-200 p-3 flex flex-col gap-2.5 text-xs">
              <div className="flex items-center gap-1.5 text-red-800 font-semibold">
                <TriangleAlert className="w-4 h-4 shrink-0" />
                <span>{t('高风险警告：仅退出 Airlock 将导致裸奔暴露！')}</span>
              </div>

              <ol className="list-decimal list-inside space-y-1 text-[11.5px] text-red-900/90 leading-relaxed">
                <li>
                  {t('退出后将卸载 WinDivert 防绕行驱动并关闭内置代理，正在运行的应用将立即失去静态 ISP 锁定保护。')}
                </li>
                <li>
                  {t('通过环境变量走代理的请求可能中断，直接联网或回退直连的请求可能暴露本机真实 IP 或第三方代理 IP。')}
                </li>
                <li>
                  {t('下次重新启动 Airlock 无法自动接管已脱离保护的旧窗口，需重启对应应用才能重新受控。')}
                </li>
              </ol>

              <div className="flex flex-col gap-1.5 pt-0.5">
                <input
                  value={confirmText}
                  onChange={(e) => setConfirmText(e.target.value)}
                  placeholder={t('请输入「{0}」以解锁退出', confirmPhrase)}
                  className="w-full rounded-lg border border-red-300 bg-white px-2.5 py-1.5 text-xs text-warm-ink focus:outline-none focus:ring-2 focus:ring-red-300"
                />
                <button
                  type="button"
                  disabled={!canQuitOnly}
                  onClick={onConfirmQuitOnly}
                  className="w-full py-2 rounded-full bg-red-600 hover:bg-red-700 text-white text-xs font-semibold disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
                >
                  {t('确认仅退出 Airlock')}
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
