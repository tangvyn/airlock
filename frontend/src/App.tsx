import { useLanguage } from './i18n/Language';
import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  CloseAntigravityAndExitProtection,
  CloseAppProcesses,
  ConfirmSafeQuit,
  ConnectAndCheck,
  DisconnectAllChannels,
  FreezeAppChannel,
  GetDashboardState,
  GetLogs,
  KillUntrackedAndLaunchApp,
  LaunchApp,
  LaunchIsolatedBrowserForApp,
  ListPhysicalAdapters,
  LockMeasuredExitIP,
  ProbeAppExit,
  ReloadChannels,
  ResumeAppChannel,
  SaveTargetApp,
} from './wailsjs/go/main/App';
import { EventsOn } from './wailsjs/runtime/runtime';
import {
  config as configModels,
  main,
  type logger,
  type probe,
  type process as processModels,
  type state,
} from './wailsjs/go/models';
import { GlobalHeader } from './components/Workbench/GlobalHeader';
import { Sidebar } from './components/Workbench/Sidebar';
import { EnvDetailView } from './components/Workbench/EnvDetailView';
import { AppConfigDrawer } from './components/Workbench/AppConfigDrawer';
import { AddAppModal } from './components/Workbench/AddAppModal';
import { NetworkView } from './components/Workbench/NetworkView';
import { SystemSettingsView } from './components/Workbench/SystemSettingsView';
import { DiagnosticsView } from './components/Workbench/DiagnosticsView';
import { InstanceConflictModal } from './components/Modals/InstanceConflictModal';
import { QuitConfirmModal } from './components/Modals/QuitConfirmModal';
import {
  boundExitLabel,
  type QuitConfirmPayload,
  type RuntimeTelemetryPayload,
  type WorkbenchView,
} from './types/workbench';

export function App() {
  const { t } = useLanguage();
  const [dashboard, setDashboard] = useState<main.DashboardState | null>(null);
  const [masked, setMasked] = useState(true);
  const [busy, setBusy] = useState(false);
  const [probingAppId, setProbingAppId] = useState<string | null>(null);

  const [selectedView, setSelectedView] = useState<WorkbenchView>({ kind: 'env', appId: '' });
  const [configDrawerOpen, setConfigDrawerOpen] = useState(false);
  const [addModalOpen, setAddModalOpen] = useState(false);

  const [conflictCtx, setConflictCtx] = useState<{
    appId: string;
    appName: string;
    conflicts: processModels.ProcessBrief[];
  } | null>(null);
  const [quitPayload, setQuitPayload] = useState<QuitConfirmPayload | null>(null);
  const [toast, setToast] = useState<{ text: string; isError?: boolean } | null>(null);

  const notify = useCallback((text: string, isError = false) => {
    setToast({ text, isError });
  }, []);

  useEffect(() => {
    if (!toast) return;
    const t = setTimeout(() => setToast(null), 4200);
    return () => clearTimeout(t);
  }, [toast]);

  const refreshAll = useCallback(async () => {
    try {
      const ds = await GetDashboardState();
      setDashboard(ds);
      setSelectedView((prev) => {
        if (prev.kind !== 'env') return prev;
        const apps = ds.config?.targetApps ?? [];
        if (prev.appId && apps.some((a) => a.id === prev.appId)) {
          return prev;
        }
        const initialId = ds.config?.activeAppId || apps[0]?.id || '';
        return { kind: 'env', appId: initialId };
      });
    } catch (err) {
      notify(String(err), true);
    }
  }, [notify]);

  const maskIpByDefault = dashboard?.config?.settings?.maskIpByDefault;
  useEffect(() => {
    setMasked(maskIpByDefault ?? true);
  }, [maskIpByDefault]);

  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  useEffect(() => {
    const unsubs = [
      EventsOn('airlock:state', (snap: state.Snapshot) => {
        setDashboard((prev) =>
          prev ? main.DashboardState.createFrom({ ...prev, state: snap }) : prev,
        );
      }),
      EventsOn('airlock:gate', (gate: probe.GateReport) => {
        setDashboard((prev) =>
          prev
            ? main.DashboardState.createFrom({ ...prev, gate, lastHeartbeatAt: gate.checkedAt })
            : prev,
        );
      }),
      EventsOn('airlock:heartbeat', (ts: unknown) => {
        setDashboard((prev) =>
          prev ? main.DashboardState.createFrom({ ...prev, lastHeartbeatAt: ts }) : prev,
        );
      }),
      EventsOn('airlock:runtimes', (rt: RuntimeTelemetryPayload) => {
        if (!rt) return;
        setDashboard((prev) =>
          prev
            ? main.DashboardState.createFrom({
                ...prev,
                appRuntimes: rt.appRuntimes ?? prev.appRuntimes,
                interceptedPackets: rt.interceptedPackets ?? prev.interceptedPackets,
                blockedPackets: rt.blockedPackets ?? prev.blockedPackets,
                state: {
                  ...prev.state,
                  trackedPidCount: rt.trackedPidCount ?? prev.state?.trackedPidCount ?? 0,
                },
              })
            : prev,
        );
      }),
      EventsOn('airlock:log', (entry: logger.Entry) => {
        setDashboard((prev) => {
          if (!prev) return prev;
          const logs = [...(prev.recentLogs ?? []), entry].slice(-300);
          return main.DashboardState.createFrom({ ...prev, recentLogs: logs });
        });
      }),
      EventsOn('airlock:quit-confirm', (payload: QuitConfirmPayload | number) => {
        if (typeof payload === 'number') {
          setQuitPayload({ totalTracked: payload > 0 ? payload : 1, environments: [] });
          return;
        }
        if (payload && payload.totalTracked > 0) {
          setQuitPayload(payload);
        }
      }),
      EventsOn('airlock:network-changed', () => {
        notify(t('检测到本机物理网卡发生切换，建议按需重新检查通道'));
      }),
      EventsOn('airlock:quit-error', (message: string) => {
        notify(message, true);
        void refreshAll();
      }),
    ];

    return () => {
      for (const unsub of unsubs) {
        if (typeof unsub === 'function') unsub();
      }
    };
  }, [notify, refreshAll, t]);

  const targetApps = dashboard?.config?.targetApps ?? [];
  const runtimes = dashboard?.appRuntimes ?? {};

  const activeEnvApp = useMemo(() => {
    if (selectedView.kind === 'env' && selectedView.appId) {
      return targetApps.find((a) => a.id === selectedView.appId) ?? targetApps[0] ?? null;
    }
    return (
      targetApps.find((a) => a.id === dashboard?.config?.activeAppId) ??
      targetApps[0] ??
      null
    );
  }, [selectedView, targetApps, dashboard?.config?.activeAppId]);

  const handleConnectAll = async () => {
    setBusy(true);
    try {
      const ds = await ConnectAndCheck();
      setDashboard(ds);
    } catch (err) {
      await refreshAll();
      notify(String(err), true);
    } finally {
      setBusy(false);
    }
  };

  const handleDisconnectAll = async () => {
    setBusy(true);
    try {
      const ds = await DisconnectAllChannels();
      setDashboard(ds);
      notify(t('已断开全部隔离通道'));
    } catch (err) {
      notify(String(err), true);
    } finally {
      setBusy(false);
    }
  };

  const handleReloadChannels = async () => {
    setBusy(true);
    try {
      const ds = await ReloadChannels();
      setDashboard(ds);
      notify(t('已重载通道并挂载最新出口线路'));
    } catch (err) {
      await refreshAll();
      notify(String(err), true);
    } finally {
      setBusy(false);
    }
  };

  const handleLaunchApp = async (appId?: string) => {
    setBusy(true);
    const fallbackId = appId || activeEnvApp?.id || dashboard?.config?.activeAppId || '';
    const matchedApp = targetApps.find((a) => a.id === fallbackId);
    try {
      const res = await LaunchApp(fallbackId, false);
      if (!res.launched && res.conflicts && res.conflicts.length > 0) {
        setConflictCtx({
          appId: res.appId || fallbackId,
          appName: t(res.appName || matchedApp?.name || '受控应用'),
          conflicts: res.conflicts,
        });
        return;
      }
      setConflictCtx(null);
      await refreshAll();
      notify(res.launched
        ? t('已安全启动 {0}', t(res.appName || matchedApp?.name || '受控应用'))
        : res.message);
    } catch (err) {
      notify(String(err), true);
    } finally {
      setBusy(false);
    }
  };

  const handleKillConflictsAndLaunch = async (pids: number[]) => {
    const targetAppId = conflictCtx?.appId || activeEnvApp?.id || '';
    setBusy(true);
    try {
      const res = await KillUntrackedAndLaunchApp(targetAppId, pids);
      if (!res.launched && res.conflicts && res.conflicts.length > 0) {
        setConflictCtx({
          appId: res.appId || targetAppId,
          appName: t(res.appName || conflictCtx?.appName || '受控应用'),
          conflicts: res.conflicts,
        });
        return;
      }
      setConflictCtx(null);
      await refreshAll();
      notify(res.launched ? t('已关闭旧进程并启动隔离环境') : res.message);
    } catch (err) {
      notify(String(err), true);
    } finally {
      setBusy(false);
    }
  };

  const handleFreezeApp = async (appId: string, appName: string) => {
    setBusy(true);
    try {
      const ds = await FreezeAppChannel(appId);
      setDashboard(ds);
      notify(t('已独立冻结「{0}」，其他环境不受影响', t(appName)));
    } catch (err) {
      notify(String(err), true);
    } finally {
      setBusy(false);
    }
  };

  const handleResumeApp = async (appId: string, appName: string) => {
    setBusy(true);
    try {
      const ds = await ResumeAppChannel(appId);
      setDashboard(ds);
      notify(t('已恢复「{0}」隔离通道', t(appName)));
    } catch (err) {
      notify(String(err), true);
    } finally {
      setBusy(false);
    }
  };

  const handleCloseAppProcesses = async (appId: string, appName: string) => {
    setBusy(true);
    try {
      const ds = await CloseAppProcesses(appId);
      setDashboard(ds);
      notify(t('已关闭「{0}」全部受控进程', t(appName)));
    } catch (err) {
      notify(String(err), true);
    } finally {
      setBusy(false);
    }
  };

  const handleProbeAppExit = async (appId: string) => {
    setProbingAppId(appId);
    try {
      const ds = await ProbeAppExit(appId);
      setDashboard(ds);
      notify(t('已完成当前环境出口实测校验'));
    } catch (err) {
      notify(String(err), true);
    } finally {
      setProbingAppId(null);
    }
  };

  const handleChangeExitProfile = async (app: configModels.TargetApp, nextProfileId: string) => {
    try {
      const payload = new configModels.TargetApp({
        ...app,
        profileId: nextProfileId,
      });
      await SaveTargetApp(payload);
      await refreshAll();
      notify(t('已更新「{0}」绑定出口', t(app.name)));
    } catch (err) {
      notify(String(err), true);
    }
  };

  const handleOpenBrowser = async () => {
    const targetAppId = selectedView.kind === 'env' ? selectedView.appId : activeEnvApp?.id || '';
    try {
      await LaunchIsolatedBrowserForApp(targetAppId, '');
      await refreshAll();
      notify(
        activeEnvApp
          ? t('已启动隔离登录浏览器（跟随「{0}」出口）', t(activeEnvApp.name))
          : t('已启动隔离登录浏览器'),
      );
    } catch (err) {
      notify(String(err), true);
    }
  };

  const handleLockMeasuredIP = async (profileId: string) => {
    try {
      await LockMeasuredExitIP(profileId);
      await refreshAll();
      notify(t('已锁定当前实测出口 IP 为预期静态 ISP'));
    } catch (err) {
      notify(String(err), true);
    }
  };

  const handleConfigUpdated = (nextCfg: configModels.ConfigView, nextSelectedAppId?: string) => {
    setDashboard((prev) =>
      prev ? main.DashboardState.createFrom({ ...prev, config: nextCfg }) : prev,
    );
    if (nextSelectedAppId) {
      setSelectedView({ kind: 'env', appId: nextSelectedAppId });
    }
    void refreshAll();
  };

  const status = dashboard?.state?.status ?? 'IDLE';
  const profiles = dashboard?.config?.profiles ?? [];
  const activeProfileId = dashboard?.config?.activeProfileId ?? '';
  const isSubOnly =
    activeProfileId === '__subscription_only__' ||
    dashboard?.config?.subscription?.upstreamMode === 'subscription_only' ||
    (profiles.length === 0 &&
      (Boolean(dashboard?.config?.subscription?.hasUrl) ||
        Boolean(dashboard?.config?.subscription?.hasManualNodeUri)));
  const hasReadyChannel = profiles.length > 0 || isSubOnly;
  const totalTracked = dashboard?.state?.trackedPidCount ?? 0;

  const selectedRuntime = activeEnvApp ? runtimes[activeEnvApp.id] : undefined;

  return (
    <div className="h-screen w-screen overflow-hidden bg-warm-bg flex flex-col select-none">
      {toast && (
        <div
          className={`fixed bottom-5 right-5 z-50 pointer-events-none max-w-[420px] px-3.5 py-2 rounded-xl text-xs font-medium shadow-md border ${
            toast.isError
              ? 'bg-red-50 text-red-700 border-red-200'
              : 'bg-stone-900/95 text-white border-stone-800'
          }`}
        >
          {t(toast.text)}
        </div>
      )}

      <GlobalHeader
        status={status}
        totalTracked={totalTracked}
        hasReadyChannel={hasReadyChannel}
        busy={busy}
        masked={masked}
        browserName={dashboard?.browserDetectedName}
        selectedAppName={activeEnvApp ? t(activeEnvApp.name) : undefined}
        selectedExitName={boundExitLabel(selectedRuntime?.boundProfileName, activeEnvApp?.profileId, t)}
        onToggleMask={() => setMasked((m) => !m)}
        onOpenBrowser={() => void handleOpenBrowser()}
        onConnectAll={() => void handleConnectAll()}
        onDisconnectAll={() => void handleDisconnectAll()}
      />

      <div className="flex-1 min-h-0 flex overflow-hidden">
        <Sidebar
          apps={targetApps}
          runtimes={runtimes}
          globalStatus={status}
          selectedView={selectedView}
          busy={busy}
          blockedPackets={dashboard?.blockedPackets ?? 0}
          onSelectView={setSelectedView}
          onOpenAddApp={() => setAddModalOpen(true)}
          onQuickLaunchApp={(appId) => {
            setSelectedView({ kind: 'env', appId });
            void handleLaunchApp(appId);
          }}
          onQuickFreezeApp={(appId, appName) => {
            setSelectedView({ kind: 'env', appId });
            void handleFreezeApp(appId, appName);
          }}
          onQuickResumeApp={(appId, appName) => {
            setSelectedView({ kind: 'env', appId });
            void handleResumeApp(appId, appName);
          }}
        />

        <main className="flex-1 min-w-0 min-h-0 flex flex-col overflow-hidden">
          {!dashboard ? (
            <div className="flex-1 flex items-center justify-center text-xs text-warm-muted">
              {t('正在初始化 Airlock 工作台...')}
            </div>
          ) : selectedView.kind === 'network' ? (
            <NetworkView
              dashboard={dashboard}
              onConfigUpdated={(cfg) => handleConfigUpdated(cfg)}
              onDashboardUpdated={(ds) => setDashboard(ds)}
              onNotify={notify}
            />
          ) : selectedView.kind === 'system' ? (
            <SystemSettingsView
              cfg={dashboard.config}
              elevatedEnabled={dashboard.elevatedShortcutEnabled}
              onConfigUpdated={(cfg) => handleConfigUpdated(cfg)}
              onRefreshAdapters={ListPhysicalAdapters}
              onNotify={notify}
            />
          ) : selectedView.kind === 'diagnostics' ? (
            <DiagnosticsView
              trackedPidCount={totalTracked}
              interceptedPackets={dashboard.interceptedPackets ?? 0}
              blockedPackets={dashboard.blockedPackets ?? 0}
              logs={dashboard.recentLogs ?? []}
              onRefreshLogs={async () => {
                const entries = await GetLogs();
                setDashboard((prev) =>
                  prev ? main.DashboardState.createFrom({ ...prev, recentLogs: entries }) : prev,
                );
                return entries;
              }}
              onNotify={notify}
            />
          ) : activeEnvApp ? (
            <EnvDetailView
              dashboard={dashboard}
              app={activeEnvApp}
              runtime={runtimes[activeEnvApp.id]}
              hasReadyChannel={hasReadyChannel}
              masked={masked}
              busy={busy}
              probing={probingAppId === activeEnvApp.id}
              onToggleMask={() => setMasked((m) => !m)}
              onChangeExitProfile={(app, profileId) => void handleChangeExitProfile(app, profileId)}
              onOpenAppConfig={() => setConfigDrawerOpen(true)}
              onOpenNetwork={() => setSelectedView({ kind: 'network' })}
              onConnectAll={() => void handleConnectAll()}
              onReloadChannels={() => void handleReloadChannels()}
              onProbeExit={() => void handleProbeAppExit(activeEnvApp.id)}
              onLockMeasuredIP={(pid) => void handleLockMeasuredIP(pid)}
              onLaunchApp={() => void handleLaunchApp(activeEnvApp.id)}
              onFreezeApp={() => void handleFreezeApp(activeEnvApp.id, activeEnvApp.name)}
              onResumeApp={() => void handleResumeApp(activeEnvApp.id, activeEnvApp.name)}
              onCloseAppProcesses={() =>
                void handleCloseAppProcesses(activeEnvApp.id, activeEnvApp.name)
              }
            />
          ) : (
            <div className="flex-1 flex items-center justify-center text-xs text-warm-muted">
              {t('点击左侧「+ 新建」添加第一个隔离环境')}
            </div>
          )}
        </main>
      </div>

      {dashboard && (
        <>
          <AppConfigDrawer
            open={configDrawerOpen}
            app={activeEnvApp}
            cfg={dashboard.config}
            gatewayStatus={status}
            canDelete={targetApps.length > 1}
            onClose={() => setConfigDrawerOpen(false)}
            onConfigUpdated={(nextCfg, nextId) => handleConfigUpdated(nextCfg, nextId)}
            onSmoothReload={handleReloadChannels}
            onNotify={notify}
          />

          <AddAppModal
            open={addModalOpen}
            existingIds={targetApps.map((a) => a.id)}
            onClose={() => setAddModalOpen(false)}
            onCreated={(nextCfg, newId, openConfigAfter) => {
              handleConfigUpdated(nextCfg, newId);
              if (openConfigAfter) {
                setConfigDrawerOpen(true);
              }
            }}
            onNotify={notify}
          />
        </>
      )}

      <InstanceConflictModal
        appName={conflictCtx?.appName}
        conflicts={conflictCtx?.conflicts ?? []}
        busy={busy}
        onRetryDetect={() => void handleLaunchApp(conflictCtx?.appId)}
        onKillAndLaunch={handleKillConflictsAndLaunch}
        onGoToIsolatedSetting={() => {
          const targetId = conflictCtx?.appId || '';
          setConflictCtx(null);
          if (targetId) {
            setSelectedView({ kind: 'env', appId: targetId });
          }
          setConfigDrawerOpen(true);
        }}
        onClose={() => setConflictCtx(null)}
      />

      <QuitConfirmModal
        payload={quitPayload}
        onConfirmKillAndQuit={() => {
          setQuitPayload(null);
          void ConfirmSafeQuit(true);
        }}
        onConfirmQuitOnly={() => {
          setQuitPayload(null);
          void ConfirmSafeQuit(false);
        }}
        onCancel={() => setQuitPayload(null)}
      />
    </div>
  );
}

// Keep reference to CloseAntigravityAndExitProtection importable if needed cleanly
void CloseAntigravityAndExitProtection;

export default App;
