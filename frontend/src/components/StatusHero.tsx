interface StatusHeroProps {
  status: string;
  profileName?: string;
  hasProfiles: boolean;
  subtitle?: string;
  compact?: boolean;
}

export function StatusHero({ status, profileName, hasProfiles, subtitle, compact = false }: StatusHeroProps) {
  const meta = resolveHeroMeta(status, profileName, hasProfiles, subtitle);

  return (
    <div className={`airlock-hero flex flex-col items-center text-center ${compact ? 'pt-0.5 pb-1' : 'pt-1 pb-2'}`}>
      <div
        className={`airlock-hero-icon relative ${
          compact ? 'w-14 h-14' : 'w-16 h-16'
        } rounded-2xl flex items-center justify-center border transition-all duration-300 ${meta.ringClass}`}
      >
        {meta.pulse && (
          <span className="absolute inset-0 rounded-2xl animate-ping opacity-20 bg-amber-400" />
        )}
        <svg
          viewBox="0 0 40 40"
          className={`${compact ? 'w-8 h-8' : 'w-9 h-9'} transition-colors duration-300 ${meta.iconClass}`}
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
        >
          {/* Minimal Airlock Arch Portal Icon */}
          <path
            d="M11 33V17C11 12.0294 15.0294 8 20 8C24.9706 8 29 12.0294 29 17V33"
            stroke="currentColor"
            strokeWidth="2.6"
            strokeLinecap="round"
          />
          <path
            d="M8 33H32"
            stroke="currentColor"
            strokeWidth="2.6"
            strokeLinecap="round"
          />
          <circle cx="24" cy="21" r="2.2" fill={meta.dotColor} />
        </svg>
      </div>

      <h1 className="airlock-hero-title mt-2.5 text-[20px] font-semibold tracking-tight text-warm-ink">
        {meta.title}
      </h1>
      <p className="mt-0.5 text-xs text-warm-muted max-w-[420px] truncate" title={meta.sub}>
        {meta.sub}
      </p>
    </div>
  );
}

function resolveHeroMeta(
  status: string,
  profileName: string | undefined,
  hasProfiles: boolean,
  subtitle?: string,
) {
  if (!hasProfiles) {
    return {
      title: '欢迎使用 Airlock',
      sub: '请先添加静态 ISP 专线档案或启用前置订阅直出以开启隔离入口',
      ringClass: 'bg-stone-100 border-warm-border',
      iconClass: 'text-stone-500',
      dotColor: '#A8A29E',
      pulse: false,
    };
  }

  const label = profileName || '专用入口';
  switch (status) {
    case 'CONNECTING':
      return {
        title: '正在连接',
        sub: subtitle || `${label}正在绑定物理网卡与链式代理`,
        ringClass: 'bg-amber-50 border-amber-200',
        iconClass: 'text-amber-700',
        dotColor: '#D97706',
        pulse: true,
      };
    case 'CHECKING':
      return {
        title: '正在检查',
        sub: subtitle || '正在校验出口 IP、DNS 与防绕行状态',
        ringClass: 'bg-amber-50 border-amber-200',
        iconClass: 'text-amber-700',
        dotColor: '#D97706',
        pulse: true,
      };
    case 'READY':
      return {
        title: '通道就绪',
        sub: subtitle || `${label}已连接，全部体检通过`,
        ringClass: 'bg-emerald-50 border-emerald-200',
        iconClass: 'text-emerald-700',
        dotColor: '#10B981',
        pulse: false,
      };
    case 'RUNNING':
      return {
        title: '已进入',
        sub: subtitle || `${label}已连接并持续保护中`,
        ringClass: 'bg-red-50 border-red-200',
        iconClass: 'text-warm-primary',
        dotColor: '#10B981',
        pulse: false,
      };
    case 'ENV_FROZEN':
      return {
        title: '此环境已冻结保护',
        sub: subtitle || '仅切断当前环境的外网通道与裸包，其他隔离环境不受影响',
        ringClass: 'bg-amber-50 border-amber-300',
        iconClass: 'text-amber-700',
        dotColor: '#F59E0B',
        pulse: false,
      };
    case 'FROZEN':
      return {
        title: '全局已冻结保护',
        sub: subtitle || '全部通道已断开并切断所有受控进程外网访问',
        ringClass: 'bg-orange-50 border-orange-300',
        iconClass: 'text-orange-700',
        dotColor: '#EA580C',
        pulse: false,
      };
    case 'ERROR':
      return {
        title: '检查未通过',
        sub: subtitle || '请检查前置节点、订阅或静态 ISP 配置',
        ringClass: 'bg-red-50 border-red-200',
        iconClass: 'text-red-600',
        dotColor: '#DC2626',
        pulse: false,
      };
    default:
      return {
        title: '未连接',
        sub: subtitle || `${label}待命，点击下方按钮开始检查`,
        ringClass: 'bg-stone-100 border-warm-border',
        iconClass: 'text-stone-500',
        dotColor: '#9CA3AF',
        pulse: false,
      };
  }
}
