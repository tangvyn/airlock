import { useLanguage } from '../../i18n/Language';
import { useEffect, useState } from 'react';
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, Plus, Route, Sparkles, Trash2 } from 'lucide-react';
import { GetDomainRoutePresets } from '../../wailsjs/go/main/App';
import { config } from '../../wailsjs/go/models';

export interface DomainRouteDraft {
  id: string;
  name: string;
  presetKey: string;
  domainsText: string;
  targetProfileId: string;
  enabled: boolean;
}

export function normalizeDomainTextToArray(text: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of text.split(/[\n,，;；\s]+/)) {
    const clean = part.trim().toLowerCase();
    if (!clean || seen.has(clean)) continue;
    seen.add(clean);
    out.push(clean);
  }
  return out;
}

export function domainRulesToDrafts(rules?: config.DomainRouteRule[]): DomainRouteDraft[] {
  return (rules ?? []).map((r) => ({
    id: r.id || '',
    name: r.name || '',
    presetKey: r.presetKey || '',
    domainsText: (r.domains ?? []).join('\n'),
    targetProfileId: r.targetProfileId || '',
    enabled: r.enabled !== false,
  }));
}

export function draftsToDomainRules(drafts: DomainRouteDraft[]): config.DomainRouteRule[] {
  return drafts.map(
    (d) =>
      new config.DomainRouteRule({
        id: d.id,
        name: d.name.trim() || '自定义分流',
        presetKey: d.presetKey || '',
        domains: normalizeDomainTextToArray(d.domainsText),
        targetProfileId: d.targetProfileId || '',
        enabled: d.enabled,
      }),
  );
}

interface DomainRoutesEditorProps {
  rules: DomainRouteDraft[];
  profiles: config.ProfileView[];
  appDefaultProfileId: string;
  onChange: (next: DomainRouteDraft[]) => void;
}

export function DomainRoutesEditor({
  rules,
  profiles,
  appDefaultProfileId,
  onChange,
}: DomainRoutesEditorProps) {
  const { t } = useLanguage();
  const [expanded, setExpanded] = useState(rules.length > 0);
  const [presets, setPresets] = useState<config.DomainRoutePreset[]>([]);
  const [presetPickerOpen, setPresetPickerOpen] = useState(false);

  useEffect(() => {
    void GetDomainRoutePresets()
      .then((list) => setPresets(list || []))
      .catch(() => {});
  }, []);

  useEffect(() => {
    if (rules.length > 0) {
      setExpanded(true);
    }
  }, [rules.length]);

  const pickDefaultTargetProfileId = () => {
    const alternate = profiles.find((p) => p.id !== appDefaultProfileId);
    if (alternate) return alternate.id;
    return '__subscription_only__';
  };

  const handleAddPreset = (preset: config.DomainRoutePreset) => {
    setExpanded(true);
    setPresetPickerOpen(false);
    const nextRule: DomainRouteDraft = {
      id: '',
      name: preset.name,
      presetKey: preset.presetKey,
      domainsText: (preset.domains ?? []).join('\n'),
      targetProfileId: pickDefaultTargetProfileId(),
      enabled: true,
    };
    onChange([...rules, nextRule]);
  };

  const handleAddCustom = () => {
    setExpanded(true);
    setPresetPickerOpen(false);
    const nextRule: DomainRouteDraft = {
      id: '',
      name: t('自定义服务分流'),
      presetKey: '',
      domainsText: '',
      targetProfileId: pickDefaultTargetProfileId(),
      enabled: true,
    };
    onChange([...rules, nextRule]);
  };

  const updateAt = (idx: number, patch: Partial<DomainRouteDraft>) => {
    onChange(rules.map((r, i) => (i === idx ? { ...r, ...patch } : r)));
  };

  const moveAt = (idx: number, delta: -1 | 1) => {
    const target = idx + delta;
    if (target < 0 || target >= rules.length) return;
    const copy = [...rules];
    const [item] = copy.splice(idx, 1);
    copy.splice(target, 0, item);
    onChange(copy);
  };

  const removeAt = (idx: number) => {
    onChange(rules.filter((_, i) => i !== idx));
  };

  const enabledCount = rules.filter(
    (r) => r.enabled && normalizeDomainTextToArray(r.domainsText).length > 0 && r.targetProfileId,
  ).length;

  return (
    <div className="shrink-0 rounded-xl border border-warm-border bg-white">
      <button
        type="button"
        onClick={() => setExpanded((v) => !v)}
        className="w-full px-3 py-2.5 flex items-center justify-between gap-2 bg-warm-panel/60 hover:bg-warm-panel rounded-t-xl transition-colors text-left"
      >
        <div className="flex items-center gap-2 min-w-0">
          {expanded ? (
            <ChevronDown className="w-3.5 h-3.5 text-warm-muted shrink-0" />
          ) : (
            <ChevronRight className="w-3.5 h-3.5 text-warm-muted shrink-0" />
          )}
          <Route className="w-3.5 h-3.5 text-warm-primary shrink-0" />
          <span className="font-semibold text-warm-ink text-xs truncate">
            {t('环境内域名分流（插件跨区出口）')}
          </span>
        </div>

        <span
          className={`text-[10.5px] px-2 py-0.5 rounded-full shrink-0 ${
            enabledCount > 0
              ? 'bg-emerald-50 text-emerald-700 border border-emerald-200 font-medium'
              : 'bg-stone-100 text-warm-muted'
          }`}
        >
          {enabledCount > 0 ? t('已启用 {0} 条', enabledCount) : t('未配置')}
        </span>
      </button>

      {expanded && (
        <div className="p-3 flex flex-col gap-2.5 border-t border-warm-border/70">
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              onClick={() => setPresetPickerOpen((v) => !v)}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-stone-100 hover:bg-stone-200 text-[11px] font-medium text-warm-ink transition-colors"
            >
              <Sparkles className="w-3 h-3 text-warm-primary" />
              <span>{t('从预设一键添加')}</span>
              <ChevronDown className="w-3 h-3 text-warm-muted" />
            </button>

            <button
              type="button"
              onClick={handleAddCustom}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-warm-border bg-white hover:bg-stone-50 text-[11px] font-medium text-warm-ink transition-colors"
            >
              <Plus className="w-3 h-3" />
              <span>{t('自定义规则')}</span>
            </button>
          </div>

          {presetPickerOpen && (
            <div className="rounded-xl bg-warm-panel border border-warm-border p-2 flex flex-col gap-1">
              {presets.map((p) => (
                <button
                  key={p.presetKey}
                  type="button"
                  onClick={() => handleAddPreset(p)}
                  className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg bg-white border border-warm-border/80 hover:border-warm-primary/50 hover:bg-red-50/30 text-left transition-colors"
                >
                  <div className="min-w-0">
                    <div className="text-[11.5px] font-medium text-warm-ink">{t(p.name)}</div>
                    <div className="text-[10.5px] text-warm-muted truncate">{t(p.description)}</div>
                  </div>
                  <span className="text-[10.5px] px-2 py-0.5 rounded-full bg-stone-100 text-warm-ink shrink-0">
                    {t('添加')}
                  </span>
                </button>
              ))}
            </div>
          )}

          {rules.length === 0 ? (
            <div className="rounded-lg bg-warm-panel/60 border border-dashed border-warm-border px-3 py-2.5 text-[11px] text-warm-muted text-center">
              {t('暂无域名分流规则；所有域名默认走本环境绑定出口。')}
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {rules.map((rule, idx) => (
                <div
                  key={`${rule.id || 'new'}-${idx}`}
                  className={`rounded-xl border p-2.5 flex flex-col gap-2 transition-colors ${
                    rule.enabled
                      ? 'bg-warm-panel/50 border-warm-border'
                      : 'bg-stone-50/70 border-warm-border/60 opacity-75'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 flex-1 min-w-0">
                      <input
                        type="checkbox"
                        checked={rule.enabled}
                        onChange={(e) => updateAt(idx, { enabled: e.target.checked })}
                        title={t('启用或停用此规则')}
                      />
                      <input
                        value={rule.name}
                        onChange={(e) => updateAt(idx, { name: e.target.value })}
                        placeholder={t('规则名称（如 OpenAI / Codex）')}
                        className="flex-1 min-w-0 rounded-lg border border-warm-border bg-white px-2 py-1 text-[11.5px] font-medium"
                      />
                    </div>

                    <div className="flex items-center gap-0.5 shrink-0">
                      <button
                        type="button"
                        disabled={idx === 0}
                        onClick={() => moveAt(idx, -1)}
                        title={t('上移优先级')}
                        className="p-1 rounded text-warm-muted hover:text-warm-ink hover:bg-stone-200/60 disabled:opacity-30"
                      >
                        <ArrowUp className="w-3 h-3" />
                      </button>
                      <button
                        type="button"
                        disabled={idx === rules.length - 1}
                        onClick={() => moveAt(idx, 1)}
                        title={t('下移优先级')}
                        className="p-1 rounded text-warm-muted hover:text-warm-ink hover:bg-stone-200/60 disabled:opacity-30"
                      >
                        <ArrowDown className="w-3 h-3" />
                      </button>
                      <button
                        type="button"
                        onClick={() => removeAt(idx)}
                        title={t('删除规则')}
                        className="p-1 rounded text-stone-400 hover:text-red-600 hover:bg-red-50"
                      >
                        <Trash2 className="w-3 h-3" />
                      </button>
                    </div>
                  </div>

                  <label className="flex items-center justify-between gap-2 text-[11px]">
                    <span className="text-warm-muted shrink-0">{t('目标出口')}</span>
                    <select
                      value={rule.targetProfileId}
                      onChange={(e) => updateAt(idx, { targetProfileId: e.target.value })}
                      className="flex-1 rounded-lg border border-warm-border bg-white px-2 py-1 text-[11.5px]"
                    >
                      <option value="">{t('请选择目标出口档案...')}</option>
                      <option value="__subscription_only__">{t('仅前置订阅代理')}</option>
                      {profiles.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.name}
                          {p.regionTag ? ` · ${t(p.regionTag)}` : ''}
                        </option>
                      ))}
                    </select>
                  </label>

                  <label className="flex flex-col gap-1">
                    <textarea
                      rows={2}
                      value={rule.domainsText}
                      onChange={(e) => updateAt(idx, { domainsText: e.target.value })}
                      placeholder={t('每行或逗号分隔域名，如：\nopenai.com\nfull:auth0.openai.com\nkeyword:codex')}
                      className="w-full rounded-lg border border-warm-border bg-white px-2 py-1.5 font-mono text-[11px] leading-snug resize-y"
                    />
                    <span className="text-[10px] text-warm-muted">
                      {t('纯域名默认后缀匹配（含子域名）；可选前缀')} <code className="font-mono">full:</code> {t('精确匹配或')} <code className="font-mono">keyword:</code> {t('关键词')}
                    </span>
                  </label>
                </div>
              ))}
            </div>
          )}

          <p className="text-[10.5px] text-warm-muted leading-relaxed">
            {t('命中规则的域名走指定出口（含 DNS 对齐），其余全部走本环境默认出口，零直连泄漏。')}
          </p>
        </div>
      )}
    </div>
  );
}
