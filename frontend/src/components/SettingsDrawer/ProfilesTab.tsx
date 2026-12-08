import { useLanguage } from '../../i18n/Language';
import { useState } from 'react';
import { Check, Loader2, Lock, Plus, Trash2 } from 'lucide-react';
import {
  DeleteProfile,
  ProbeAndLockProfileIP,
  SaveProfile,
  SetActiveProfile,
} from '../../wailsjs/go/main/App';
import { config, main } from '../../wailsjs/go/models';

interface ProfilesTabProps {
  cfg: config.ConfigView;
  gatewayStatus: string;
  onConfigUpdated: (next: config.ConfigView) => void;
  onDashboardUpdated: (next: main.DashboardState) => void;
  onNotify: (msg: string, isError?: boolean) => void;
}

const emptyDraft = (): config.ProfileInput =>
  new config.ProfileInput({
    id: '',
    name: '',
    regionTag: '',
    expectedIp: '',
    strictIpMatch: true,
    protocol: 'socks5',
    server: '',
    port: 1080,
    username: '',
    password: '',
    clearPassword: false,
    cipher: 'aes-256-gcm',
    uuid: '',
    clearUuid: false,
    flow: '',
    network: 'tcp',
    wsPath: '',
    wsHost: '',
    tls: false,
    sni: '',
    skipCertVerify: false,
    udp: true,
    isDefault: false,
  });

export function ProfilesTab({
  cfg,
  gatewayStatus,
  onConfigUpdated,
  onDashboardUpdated,
  onNotify,
}: ProfilesTabProps) {
  const { t } = useLanguage();
  const [editing, setEditing] = useState<config.ProfileInput | null>(() =>
    cfg.profiles.length === 0 ? emptyDraft() : null,
  );
  const [hasExistingSecret, setHasExistingSecret] = useState(false);
  const [saving, setSaving] = useState(false);
  const [probing, setProbing] = useState(false);

  const canSwitch = gatewayStatus === 'IDLE' || gatewayStatus === 'ERROR';

  const startEdit = (p: config.ProfileView) => {
    setHasExistingSecret(p.hasPassword || p.hasUuid);
    setEditing(
      new config.ProfileInput({
        id: p.id,
        name: p.name,
        regionTag: p.regionTag,
        expectedIp: p.expectedIp,
        strictIpMatch: p.strictIpMatch,
        protocol: p.protocol,
        server: p.server,
        port: p.port,
        username: p.username,
        password: '',
        clearPassword: false,
        cipher: p.cipher || 'aes-256-gcm',
        uuid: '',
        clearUuid: false,
        flow: p.flow,
        network: p.network || 'tcp',
        wsPath: p.wsPath,
        wsHost: p.wsHost,
        tls: p.tls,
        sni: p.sni,
        skipCertVerify: p.skipCertVerify,
        udp: p.udp,
        isDefault: p.isDefault,
      }),
    );
  };

  const handleSave = async (): Promise<config.ConfigView | null> => {
    if (!editing) return null;
    setSaving(true);
    try {
      const next = await SaveProfile(editing);
      onConfigUpdated(next);
      onNotify(t('静态 ISP 档案已保存'));
      setEditing(null);
      return next;
    } catch (err) {
      onNotify(String(err), true);
      return null;
    } finally {
      setSaving(false);
    }
  };

  const handleProbeAndLock = async () => {
    if (!editing) return;
    setProbing(true);
    try {
      const savedView = await SaveProfile(editing);
      onConfigUpdated(savedView);
      const existingIds = new Set(cfg.profiles.map((profile) => profile.id));
      const targetId = editing.id || savedView.profiles.find((profile) => !existingIds.has(profile.id))?.id;
      if (!targetId) {
        throw new Error(t('未能定位刚保存的档案 ID'));
      }
      const dash = await ProbeAndLockProfileIP(targetId);
      onDashboardUpdated(dash);
      const updated = dash.config.profiles.find((p) => p.id === targetId);
      if (updated) {
        startEdit(updated);
      }
      onNotify(t('已实测并锁定预期出口 IP：{0}', dash.gate?.ip?.measuredIp || updated?.expectedIp || ''));
    } catch (err) {
      onNotify(String(err), true);
    } finally {
      setProbing(false);
    }
  };

  const handleDelete = async (id: string) => {
    try {
      const next = await DeleteProfile(id);
      onConfigUpdated(next);
      if (editing?.id === id) setEditing(null);
      onNotify(t('已删除档案'));
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  const handleSelectActive = async (id: string) => {
    if (!canSwitch) {
      onNotify(t('请先断开当前通道再切换活跃档案'), true);
      return;
    }
    try {
      const next = await SetActiveProfile(id);
      onConfigUpdated(next);
    } catch (err) {
      onNotify(String(err), true);
    }
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center justify-between">
        <span className="text-xs font-medium text-warm-muted">
          {t('已保存档案（{0} 条）', cfg.profiles.length)}
        </span>
        <button
          type="button"
          onClick={() => {
            setHasExistingSecret(false);
            setEditing(emptyDraft());
          }}
          className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-white border border-warm-border text-xs font-medium hover:bg-stone-50"
        >
          <Plus className="w-3.5 h-3.5" />
          {t('新增档案')}
        </button>
      </div>

      {cfg.profiles.length === 0 && (
        <div className="rounded-xl bg-warm-panel border border-warm-border px-3 py-2 text-[11px] text-warm-muted leading-relaxed">
          {t('如果没有静态 ISP 节点，也可不新建档案，直接前往「前置订阅」选择')}{' '}
          <strong className="text-warm-ink">{t('「仅前置订阅直出（免 ISP）」')}</strong>{' '}
          {t('使用常规订阅隔离。')}
        </div>
      )}

      {cfg.profiles.length > 0 && (
        <div className="flex flex-col gap-2">
          {cfg.profiles.map((p) => {
            const active = p.id === cfg.activeProfileId;
            return (
              <div
                key={p.id}
                className={`rounded-xl border p-3 bg-white flex items-center justify-between gap-2 ${
                  active ? 'border-warm-primary/60 ring-1 ring-warm-primary/15' : 'border-warm-border'
                }`}
              >
                <button
                  type="button"
                  onClick={() => handleSelectActive(p.id)}
                  className="flex-1 text-left min-w-0"
                >
                  <div className="flex items-center gap-1.5">
                    {active && <Check className="w-3.5 h-3.5 text-warm-primary shrink-0" />}
                    <span className="text-xs font-semibold text-warm-ink truncate">{p.name}</span>
                    {p.regionTag && (
                      <span className="text-[10px] px-1.5 py-0.5 rounded bg-stone-100 text-warm-muted">
                        {t(p.regionTag)}
                      </span>
                    )}
                    <span className="text-[10px] uppercase px-1.5 py-0.5 rounded bg-stone-100 text-warm-muted">
                      {p.protocol}
                    </span>
                  </div>
                  <div className="text-[11px] text-warm-muted mt-1 font-mono truncate">
                    {p.server}:{p.port} {t('· 预期 IP：{0}', p.expectedIp || t('未锁定'))}
                  </div>
                </button>

                <div className="flex items-center gap-1 shrink-0">
                  <button
                    type="button"
                    onClick={() => startEdit(p)}
                    className="px-2 py-1 rounded-lg text-[11px] text-warm-ink hover:bg-stone-100"
                  >
                    {t('编辑')}
                  </button>
                  <button
                    type="button"
                    onClick={() => handleDelete(p.id)}
                    className="p-1.5 rounded-lg text-stone-400 hover:text-red-600 hover:bg-red-50"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {editing && (
        <div className="rounded-2xl bg-white border border-warm-border p-3.5 flex flex-col gap-2.5 text-xs">
          <div className="flex items-center justify-between pb-1 border-b border-warm-border">
            <span className="font-semibold text-warm-ink">
              {editing.id ? t('编辑静态 ISP 档案') : t('新建静态 ISP 档案')}
            </span>
            {cfg.profiles.length > 0 && (
              <button
                type="button"
                onClick={() => setEditing(null)}
                className="text-[11px] text-warm-muted hover:text-warm-ink"
              >
                {t('收起')}
              </button>
            )}
          </div>

          <div className="grid grid-cols-2 gap-2">
            <Field label={t('档案名称')}>
              <input
                value={editing.name}
                onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                placeholder={t('例如：台北专线')}
                className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs"
              />
            </Field>
            <Field label={t('地区标签')}>
              <input
                value={editing.regionTag}
                onChange={(e) => setEditing({ ...editing, regionTag: e.target.value })}
                placeholder={t('例如：台湾')}
                className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs"
              />
            </Field>
          </div>

          <div className="grid grid-cols-3 gap-2">
            <Field label={t('协议类型')}>
              <select
                value={editing.protocol}
                onChange={(e) => setEditing({ ...editing, protocol: e.target.value })}
                className="w-full rounded-lg border border-warm-border px-2 py-1.5 text-xs bg-white"
              >
                <option value="socks5">SOCKS5</option>
                <option value="http">HTTP</option>
                <option value="https">HTTPS</option>
                <option value="ss">Shadowsocks</option>
                <option value="vless">VLESS</option>
                <option value="vmess">VMess</option>
                <option value="trojan">Trojan</option>
              </select>
            </Field>
            <Field label={t('服务器地址')} className="col-span-2">
              <input
                value={editing.server}
                onChange={(e) => setEditing({ ...editing, server: e.target.value })}
                placeholder={t('IP 或域名')}
                className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs font-mono"
              />
            </Field>
          </div>

          <div className="grid grid-cols-3 gap-2">
            <Field label={t('端口')}>
              <input
                type="number"
                value={editing.port}
                onChange={(e) => setEditing({ ...editing, port: Number(e.target.value) || 0 })}
                className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs font-mono"
              />
            </Field>

            {(editing.protocol === 'socks5' || editing.protocol === 'http' || editing.protocol === 'https') && (
              <>
                <Field label={t('用户名（可选）')}>
                  <input
                    value={editing.username}
                    onChange={(e) => setEditing({ ...editing, username: e.target.value })}
                    className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs"
                  />
                </Field>
                <Field label={t('密码（DPAPI加密）')}>
                  <input
                    type="password"
                    value={editing.password}
                    onChange={(e) => setEditing({ ...editing, password: e.target.value })}
                    placeholder={hasExistingSecret ? t('已加密保存，留空不改') : t('输入密码')}
                    className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs"
                  />
                </Field>
              </>
            )}

            {editing.protocol === 'ss' && (
              <>
                <Field label={t('加密方式')}>
                  <input
                    value={editing.cipher}
                    onChange={(e) => setEditing({ ...editing, cipher: e.target.value })}
                    placeholder="aes-256-gcm"
                    className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs font-mono"
                  />
                </Field>
                <Field label={t('密码')}>
                  <input
                    type="password"
                    value={editing.password}
                    onChange={(e) => setEditing({ ...editing, password: e.target.value })}
                    placeholder={hasExistingSecret ? t('留空保持原密码') : t('输入密码')}
                    className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs"
                  />
                </Field>
              </>
            )}

            {editing.protocol === 'trojan' && (
              <Field label={t('Trojan 密码')} className="col-span-2">
                <input
                  type="password"
                  value={editing.password}
                  onChange={(e) => setEditing({ ...editing, password: e.target.value })}
                  placeholder={hasExistingSecret ? t('已加密保存，留空不改') : t('输入密码')}
                  className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs"
                />
              </Field>
            )}

            {(editing.protocol === 'vless' || editing.protocol === 'vmess') && (
              <Field label={t('UUID（DPAPI加密）')} className="col-span-2">
                <input
                  type="password"
                  value={editing.uuid}
                  onChange={(e) => setEditing({ ...editing, uuid: e.target.value })}
                  placeholder={hasExistingSecret ? t('已加密保存，留空不改') : 'xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx'}
                  className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs font-mono"
                />
              </Field>
            )}
          </div>

          <div className="grid grid-cols-2 gap-2 items-end">
            <Field label={t('预期固定出口 IP（可留空后一键实测锁定）')}>
              <input
                value={editing.expectedIp}
                onChange={(e) => setEditing({ ...editing, expectedIp: e.target.value })}
                placeholder={t('留空则先探后锁')}
                className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs font-mono"
              />
            </Field>
            <button
              type="button"
              disabled={probing}
              onClick={handleProbeAndLock}
              className="h-[30px] inline-flex items-center justify-center gap-1 rounded-lg bg-amber-50 hover:bg-amber-100 text-amber-800 border border-amber-200 font-medium px-2.5 transition-colors disabled:opacity-60"
            >
              {probing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Lock className="w-3.5 h-3.5" />}
              <span>{probing ? t('实测中...') : t('实测并一键锁定')}</span>
            </button>
          </div>

          <div className="flex flex-wrap gap-3 pt-1 text-[11.5px]">
            <label className="inline-flex items-center gap-1.5 cursor-pointer">
              <input
                type="checkbox"
                checked={editing.strictIpMatch}
                onChange={(e) => setEditing({ ...editing, strictIpMatch: e.target.checked })}
              />
              <span>{t('严格精确匹配出口 IP')}</span>
            </label>
            <label className="inline-flex items-center gap-1.5 cursor-pointer">
              <input
                type="checkbox"
                checked={editing.udp}
                onChange={(e) => setEditing({ ...editing, udp: e.target.checked })}
              />
              <span>{t('静态 ISP 支持 UDP（关闭则阻断 QUIC）')}</span>
            </label>
            <label className="inline-flex items-center gap-1.5 cursor-pointer">
              <input
                type="checkbox"
                checked={editing.tls}
                onChange={(e) => setEditing({ ...editing, tls: e.target.checked })}
              />
              <span>{t('启用 TLS')}</span>
            </label>
            <label className="inline-flex items-center gap-1.5 cursor-pointer">
              <input
                type="checkbox"
                checked={editing.isDefault}
                onChange={(e) => setEditing({ ...editing, isDefault: e.target.checked })}
              />
              <span>{t('设为默认档案')}</span>
            </label>
          </div>

          {editing.tls && (
            <div className="grid grid-cols-2 gap-2">
              <Field label={t('TLS SNI（可选）')}>
                <input
                  value={editing.sni}
                  onChange={(e) => setEditing({ ...editing, sni: e.target.value })}
                  className="w-full rounded-lg border border-warm-border px-2.5 py-1.5 text-xs font-mono"
                />
              </Field>
              <label className="inline-flex items-center gap-1.5 mt-4 cursor-pointer text-[11.5px]">
                <input
                  type="checkbox"
                  checked={editing.skipCertVerify}
                  onChange={(e) => setEditing({ ...editing, skipCertVerify: e.target.checked })}
                />
                <span>{t('跳过证书校验')}</span>
              </label>
            </div>
          )}

          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              disabled={saving}
              onClick={handleSave}
              className="px-4 py-1.5 rounded-full bg-warm-primary hover:bg-warm-primaryHover text-white font-medium transition-colors disabled:opacity-60"
            >
              {saving ? t('保存中...') : t('保存档案')}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

function Field({
  label,
  children,
  className = '',
}: {
  label: string;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <label className={`flex flex-col gap-1 ${className}`}>
      <span className="text-[11px] text-warm-muted">{label}</span>
      {children}
    </label>
  );
}
