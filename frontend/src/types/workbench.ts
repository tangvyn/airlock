import type { main } from '../wailsjs/go/models';
import type { Translate } from '../i18n/Language';

export interface RunningEnvSummary {
  appId: string;
  name: string;
  trackedCount: number;
}

export interface QuitConfirmPayload {
  totalTracked: number;
  environments: RunningEnvSummary[];
}

export interface RuntimeTelemetryPayload {
  appRuntimes: Record<string, main.AppRuntimeInfo>;
  interceptedPackets: number;
  blockedPackets: number;
  trackedPidCount: number;
}

export type WorkbenchView =
  | { kind: 'env'; appId: string }
  | { kind: 'network' }
  | { kind: 'system' }
  | { kind: 'diagnostics' };

export function kindShortLabel(kind: string, t: Translate): string {
  switch (kind) {
    case 'cli_terminal':
      return 'CLI';
    case 'electron':
      return 'Electron';
    default:
      return t('原生');
  }
}

export function kindFullLabel(kind: string, t: Translate): string {
  switch (kind) {
    case 'cli_terminal':
      return t('CLI 隔离终端');
    case 'electron':
      return t('Electron / Chromium 桌面端');
    default:
      return t('通用原生程序 (.exe)');
  }
}

export function boundExitLabel(name: string | undefined, profileId: string | undefined, t: Translate): string | undefined {
  if (!name) return undefined;
  if (!profileId && name.startsWith('默认 · ')) {
    const inner = name.slice('默认 · '.length);
    return t('默认 · {0}', t(inner));
  }
  if (!profileId || profileId === '__direct_bypass__' || profileId === '__subscription_only__') {
    return t(name);
  }
  return name;
}
