import type { main } from '../wailsjs/go/models';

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

export function kindShortLabel(kind: string): string {
  switch (kind) {
    case 'cli_terminal':
      return 'CLI';
    case 'electron':
      return 'Electron';
    default:
      return '原生';
  }
}

export function kindFullLabel(kind: string): string {
  switch (kind) {
    case 'cli_terminal':
      return 'CLI 隔离终端';
    case 'electron':
      return 'Electron / Chromium 桌面端';
    default:
      return '通用原生程序 (.exe)';
  }
}
