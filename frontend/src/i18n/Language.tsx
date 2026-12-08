import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react';
import { SetUILanguage } from '../wailsjs/go/main/App';
import english from './en';

export type Language = 'zh-CN' | 'en';
export type Translate = (message: string, ...values: unknown[]) => string;

const key = 'airlock.language';
const LanguageContext = createContext<{
  language: Language;
  setLanguage: (lang: Language) => void;
  t: Translate;
  toggleLanguage: () => void;
} | null>(null);

function readLanguage(): Language {
  try {
    return localStorage.getItem(key) === 'en' ? 'en' : 'zh-CN';
  } catch {
    return 'zh-CN';
  }
}

function translateOneEnglish(text: string): string {
  if (Object.prototype.hasOwnProperty.call(english, text)) {
    return english[text];
  }
  return translateDynamicEnglish(text) ?? text;
}

export function translateDynamicEnglish(text: string): string | null {
  let m: RegExpMatchArray | null;

  if ((m = text.match(/^(.+)已恢复并持续保护中$/))) {
    return `${translateOneEnglish(m[1])} reconnected and protection resumed`;
  }
  if ((m = text.match(/^(.+)已连接，体检全部通过$/))) {
    return `${translateOneEnglish(m[1])} connected · all checks passed`;
  }
  if ((m = text.match(/^(.+) · (.+) 已进入并持续受控保护中$/))) {
    return `${translateOneEnglish(m[1])} · ${translateOneEnglish(m[2])} is running under isolation`;
  }
  if ((m = text.match(/^隔离登录浏览器 \((.+)\) 已在「(.+)」通道中运行$/))) {
    return `Isolated browser (${m[1]}) is running through ${translateOneEnglish(m[2])}`;
  }
  if ((m = text.match(/^DNS 出口校验通过（共探测到 (\d+) 个递归出口，无本机泄漏）$/))) {
    return `DNS exit check passed (${m[1]} recursive exits detected, no local leak)`;
  }
  if ((m = text.match(/^环境「(.+)」已停用$/))) {
    return `Environment “${translateOneEnglish(m[1])}” is disabled`;
  }
  if ((m = text.match(/^环境「(.+)」绑定的新配置尚未在本次通道中挂载，请先点击「重载通道以应用新配置」$/))) {
    return `The new configuration for “${translateOneEnglish(m[1])}” is not loaded yet. Click “Reload channels” first.`;
  }
  if ((m = text.match(/^未能确认「(.+)」的受控进程已全部关闭，隔离保护仍在运行$/))) {
    return `Could not confirm all managed processes for “${translateOneEnglish(m[1])}” closed. Protection is still active.`;
  }
  if ((m = text.match(/^已启用的分流规则「(.+)」至少需要填写 1 个域名$/))) {
    return `Enabled routing rule “${translateOneEnglish(m[1])}” requires at least 1 domain`;
  }
  if ((m = text.match(/^已启用的分流规则「(.+)」必须选择目标出口档案$/))) {
    return `Enabled routing rule “${translateOneEnglish(m[1])}” must select a target exit profile`;
  }
  if ((m = text.match(/^分流规则「(.+)」引用的目标出口档案不存在$/))) {
    return `Target exit profile referenced by rule “${translateOneEnglish(m[1])}” does not exist`;
  }
  if ((m = text.match(/^分流规则「(.+)」: (.+)$/))) {
    return `Routing rule “${translateOneEnglish(m[1])}”: ${m[2]}`;
  }
  if ((m = text.match(/^出口「(.+)」未通过启动校验: (.+)$/))) {
    return `Exit “${translateOneEnglish(m[1])}” failed startup checks: ${translateOneEnglish(m[2])}`;
  }
  if ((m = text.match(/^解密静态 ISP 凭据失败: (.+)$/))) {
    return `Failed to decrypt static ISP credentials: ${m[1]}`;
  }
  if ((m = text.match(/^解密应用绑定档案「(.+)」凭据失败: (.+)$/))) {
    return `Failed to decrypt credentials for “${translateOneEnglish(m[1])}”: ${m[2]}`;
  }
  if ((m = text.match(/^解密域名分流目标档案「(.+)」凭据失败: (.+)$/))) {
    return `Failed to decrypt credentials for routing target “${translateOneEnglish(m[1])}”: ${m[2]}`;
  }
  if ((m = text.match(/^无法保存实测出口 IP: (.+)$/))) {
    return `Failed to save measured exit IP: ${m[1]}`;
  }
  if ((m = text.match(/^解析手动前置节点失败: (.+)$/))) {
    return `Failed to parse manual upstream node: ${m[1]}`;
  }
  if ((m = text.match(/^出口 IP 探测失败: (.+)$/))) {
    return `Exit IP probe failed: ${m[1]}`;
  }
  if ((m = text.match(/^终端程序不存在或不可访问: (.+)$/))) {
    return `Terminal executable not found or inaccessible: ${m[1]}`;
  }
  if ((m = text.match(/^关闭旧实例失败: (.+)$/))) {
    return `Failed to close existing instance: ${m[1]}`;
  }
  if ((m = text.match(/^无法确认是否存在非隔离实例: (.+)$/))) {
    return `Could not check for unprotected instances: ${m[1]}`;
  }
  if ((m = text.match(/^不支持的应用启动类型: (.+)$/))) {
    return `Unsupported launch kind: ${m[1]}`;
  }
  if ((m = text.match(/^未找到受控应用: (.+)$/))) {
    return `Managed app not found: ${m[1]}`;
  }
  return null;
}

export function LanguageProvider({ children }: { children: ReactNode }) {
  const [language, setLanguage] = useState<Language>(readLanguage);
  const t = useCallback<Translate>((message, ...values) => {
    let template = message;
    if (language === 'en') {
      if (Object.prototype.hasOwnProperty.call(english, message)) {
        template = english[message];
      } else if (!values.length) {
        template = translateDynamicEnglish(message) ?? message;
      }
    }
    if (!values.length) return template;
    return template.replace(/\{(\d+)\}/g, (match, index) => {
      const position = Number(index);
      return position < values.length ? String(values[position]) : match;
    });
  }, [language]);
  const toggleLanguage = useCallback(() => {
    setLanguage((current) => current === 'en' ? 'zh-CN' : 'en');
  }, []);

  useEffect(() => {
    document.documentElement.lang = language;
    try {
      localStorage.setItem(key, language);
    } catch {
      // The current selection still works if storage is unavailable.
    }
    if (typeof window !== 'undefined' && Boolean((window as unknown as { go?: unknown }).go)) {
      void SetUILanguage(language).catch(() => {});
    }
  }, [language]);

  return (
    <LanguageContext.Provider value={{ language, setLanguage, t, toggleLanguage }}>
      {children}
    </LanguageContext.Provider>
  );
}

export function useLanguage() {
  const value = useContext(LanguageContext);
  if (!value) {
    throw new Error('Airlock components must be rendered inside LanguageProvider.');
  }
  return value;
}
