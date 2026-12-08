import type { Translate } from '../i18n/Language';
import type { probe } from '../wailsjs/go/models';

export function maskIP(ip: string | undefined, masked: boolean): string {
  const clean = (ip ?? '').trim();
  if (!clean) return '—';
  if (!masked) return clean;
  if (clean === '127.0.0.1' || clean === '::1') return clean;

  const v4 = clean.split('.');
  if (v4.length === 4) {
    return `${v4[0]}.•••.•••.${v4[3]}`;
  }
  if (clean.length <= 8) return '••••:••••';
  return `${clean.slice(0, 4)}:••••:${clean.slice(-4)}`;
}

export function formatDNSExits(exits: probe.DNSExit[] | undefined, masked: boolean, t: Translate): string {
  if (!exits || exits.length === 0) return t('待检测');
  const first = exits[0];
  const ipText = maskIP(first.ip, masked);
  const geo = first.geo ? ` (${t(first.geo)})` : '';
  if (exits.length === 1) {
    return `${ipText}${geo}`;
  }
  return t('{0} 等 {1} 个', `${ipText}${geo}`, exits.length);
}

export function formatTimeHMS(value: unknown): string {
  if (!value) return '--:--:--';
  const d = value instanceof Date ? value : new Date(String(value));
  if (Number.isNaN(d.getTime())) return '--:--:--';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}
