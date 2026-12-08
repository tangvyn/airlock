import { useLanguage } from '../i18n/Language';
import { CheckCircle2, ArrowRight } from 'lucide-react';

interface FirstRunCardProps {
  onOpenProfiles: () => void;
  onOpenSubscription: () => void;
}

export function FirstRunCard({ onOpenProfiles, onOpenSubscription }: FirstRunCardProps) {
  const { t } = useLanguage();
  return (
    <section className="rounded-2xl bg-warm-panel border border-warm-border p-4 flex flex-col gap-3">
      <div className="text-xs font-semibold text-warm-ink">{t('首次使用配置引导（3 步开启零泄漏隔离）')}</div>
      <div className="flex flex-col gap-2 text-xs text-warm-muted">
        <button
          type="button"
          onClick={onOpenProfiles}
          className="flex items-center justify-between rounded-xl bg-white border border-warm-border px-3 py-2 text-left hover:border-stone-300 transition-colors"
        >
          <span className="flex items-center gap-2 text-warm-ink">
            <CheckCircle2 className="w-3.5 h-3.5 text-warm-primary shrink-0" />
            {t('1. 添加静态 ISP 专线档案（如无固定 ISP 可跳过看第 2 步）')}
          </span>
          <ArrowRight className="w-3.5 h-3.5 text-warm-muted" />
        </button>

        <button
          type="button"
          onClick={onOpenSubscription}
          className="flex items-center justify-between rounded-xl bg-white border border-warm-border px-3 py-2 text-left hover:border-stone-300 transition-colors"
        >
          <span className="flex items-center gap-2 text-warm-ink">
            <CheckCircle2 className="w-3.5 h-3.5 text-stone-400 shrink-0" />
            {t('2. 配置前置订阅（支持「仅前置订阅直出」无需静态 ISP）')}
          </span>
          <ArrowRight className="w-3.5 h-3.5 text-warm-muted" />
        </button>

        <div className="flex items-center gap-2 rounded-xl bg-white/60 border border-dashed border-warm-border px-3 py-2 text-[11.5px]">
          <span className="w-3.5 h-3.5 rounded-full bg-stone-200 text-stone-600 inline-flex items-center justify-center text-[10px] font-bold shrink-0">
            3
          </span>
          <span>{t('返回主面板点击「连接并检查专线」，通过后一键启动受控 AI 工具')}</span>
        </div>
      </div>
    </section>
  );
}
