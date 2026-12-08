export namespace browser {
	
	export class BrowserOption {
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new BrowserOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}

}

export namespace config {
	
	export class AppPreset {
	    presetKey: string;
	    name: string;
	    description: string;
	    kind: string;
	    defaultStartupCmd?: string;
	    checkSingleInstance: boolean;
	    shortcutKeywords?: string[];
	
	    static createFrom(source: any = {}) {
	        return new AppPreset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.presetKey = source["presetKey"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.kind = source["kind"];
	        this.defaultStartupCmd = source["defaultStartupCmd"];
	        this.checkSingleInstance = source["checkSingleInstance"];
	        this.shortcutKeywords = source["shortcutKeywords"];
	    }
	}
	export class AppSettings {
	    antigravityPath: string;
	    antigravityExtraArgs?: string;
	    customBrowserPath?: string;
	    useIsolatedDataDir: boolean;
	    isolatedDataDirPath?: string;
	    allowedChildProcesses?: string[];
	    allowedDomains?: string[];
	    physicalInterfaceMode: string;
	    manualInterfaceName?: string;
	    autoConnectOnLaunch: boolean;
	    heartbeatIntervalSec: number;
	    maskIpByDefault: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.antigravityPath = source["antigravityPath"];
	        this.antigravityExtraArgs = source["antigravityExtraArgs"];
	        this.customBrowserPath = source["customBrowserPath"];
	        this.useIsolatedDataDir = source["useIsolatedDataDir"];
	        this.isolatedDataDirPath = source["isolatedDataDirPath"];
	        this.allowedChildProcesses = source["allowedChildProcesses"];
	        this.allowedDomains = source["allowedDomains"];
	        this.physicalInterfaceMode = source["physicalInterfaceMode"];
	        this.manualInterfaceName = source["manualInterfaceName"];
	        this.autoConnectOnLaunch = source["autoConnectOnLaunch"];
	        this.heartbeatIntervalSec = source["heartbeatIntervalSec"];
	        this.maskIpByDefault = source["maskIpByDefault"];
	    }
	}
	export class NodeMeta {
	    name: string;
	    type: string;
	    server?: string;
	
	    static createFrom(source: any = {}) {
	        return new NodeMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.server = source["server"];
	    }
	}
	export class SubscriptionView {
	    upstreamMode: string;
	    hasUrl: boolean;
	    maskedUrl: string;
	    fetchMode: string;
	    autoUpdateHours: number;
	    dispatchMode: string;
	    regionFilterRegex: string;
	    manualNodeName: string;
	    hasManualNodeUri: boolean;
	    // Go type: time
	    lastUpdatedAt?: any;
	    cachedNodes: NodeMeta[];
	
	    static createFrom(source: any = {}) {
	        return new SubscriptionView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.upstreamMode = source["upstreamMode"];
	        this.hasUrl = source["hasUrl"];
	        this.maskedUrl = source["maskedUrl"];
	        this.fetchMode = source["fetchMode"];
	        this.autoUpdateHours = source["autoUpdateHours"];
	        this.dispatchMode = source["dispatchMode"];
	        this.regionFilterRegex = source["regionFilterRegex"];
	        this.manualNodeName = source["manualNodeName"];
	        this.hasManualNodeUri = source["hasManualNodeUri"];
	        this.lastUpdatedAt = this.convertValues(source["lastUpdatedAt"], null);
	        this.cachedNodes = this.convertValues(source["cachedNodes"], NodeMeta);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DomainRouteRule {
	    id: string;
	    name: string;
	    presetKey?: string;
	    domains: string[];
	    targetProfileId: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DomainRouteRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.presetKey = source["presetKey"];
	        this.domains = source["domains"];
	        this.targetProfileId = source["targetProfileId"];
	        this.enabled = source["enabled"];
	    }
	}
	export class TargetApp {
	    id: string;
	    name: string;
	    presetKey: string;
	    kind: string;
	    profileId?: string;
	    domainRoutes?: DomainRouteRule[];
	    exePath?: string;
	    extraArgs?: string;
	    workDir?: string;
	    startupCommand?: string;
	    useIsolatedDataDir: boolean;
	    isolatedDataDirPath?: string;
	    checkSingleInstance: boolean;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TargetApp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.presetKey = source["presetKey"];
	        this.kind = source["kind"];
	        this.profileId = source["profileId"];
	        this.domainRoutes = this.convertValues(source["domainRoutes"], DomainRouteRule);
	        this.exePath = source["exePath"];
	        this.extraArgs = source["extraArgs"];
	        this.workDir = source["workDir"];
	        this.startupCommand = source["startupCommand"];
	        this.useIsolatedDataDir = source["useIsolatedDataDir"];
	        this.isolatedDataDirPath = source["isolatedDataDirPath"];
	        this.checkSingleInstance = source["checkSingleInstance"];
	        this.enabled = source["enabled"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProfileView {
	    id: string;
	    name: string;
	    regionTag: string;
	    expectedIp: string;
	    strictIpMatch: boolean;
	    protocol: string;
	    server: string;
	    port: number;
	    username: string;
	    hasPassword: boolean;
	    cipher: string;
	    hasUuid: boolean;
	    flow: string;
	    network: string;
	    wsPath: string;
	    wsHost: string;
	    tls: boolean;
	    sni: string;
	    skipCertVerify: boolean;
	    udp: boolean;
	    isDefault: boolean;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    updatedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new ProfileView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.regionTag = source["regionTag"];
	        this.expectedIp = source["expectedIp"];
	        this.strictIpMatch = source["strictIpMatch"];
	        this.protocol = source["protocol"];
	        this.server = source["server"];
	        this.port = source["port"];
	        this.username = source["username"];
	        this.hasPassword = source["hasPassword"];
	        this.cipher = source["cipher"];
	        this.hasUuid = source["hasUuid"];
	        this.flow = source["flow"];
	        this.network = source["network"];
	        this.wsPath = source["wsPath"];
	        this.wsHost = source["wsHost"];
	        this.tls = source["tls"];
	        this.sni = source["sni"];
	        this.skipCertVerify = source["skipCertVerify"];
	        this.udp = source["udp"];
	        this.isDefault = source["isDefault"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConfigView {
	    version: number;
	    activeProfileId: string;
	    profiles: ProfileView[];
	    activeAppId: string;
	    targetApps: TargetApp[];
	    subscription: SubscriptionView;
	    settings: AppSettings;
	
	    static createFrom(source: any = {}) {
	        return new ConfigView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.activeProfileId = source["activeProfileId"];
	        this.profiles = this.convertValues(source["profiles"], ProfileView);
	        this.activeAppId = source["activeAppId"];
	        this.targetApps = this.convertValues(source["targetApps"], TargetApp);
	        this.subscription = this.convertValues(source["subscription"], SubscriptionView);
	        this.settings = this.convertValues(source["settings"], AppSettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DomainRoutePreset {
	    presetKey: string;
	    name: string;
	    description: string;
	    domains: string[];
	
	    static createFrom(source: any = {}) {
	        return new DomainRoutePreset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.presetKey = source["presetKey"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.domains = source["domains"];
	    }
	}
	
	
	export class ProfileInput {
	    id: string;
	    name: string;
	    regionTag: string;
	    expectedIp: string;
	    strictIpMatch: boolean;
	    protocol: string;
	    server: string;
	    port: number;
	    username: string;
	    password: string;
	    clearPassword: boolean;
	    cipher: string;
	    uuid: string;
	    clearUuid: boolean;
	    flow: string;
	    network: string;
	    wsPath: string;
	    wsHost: string;
	    tls: boolean;
	    sni: string;
	    skipCertVerify: boolean;
	    udp: boolean;
	    isDefault: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProfileInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.regionTag = source["regionTag"];
	        this.expectedIp = source["expectedIp"];
	        this.strictIpMatch = source["strictIpMatch"];
	        this.protocol = source["protocol"];
	        this.server = source["server"];
	        this.port = source["port"];
	        this.username = source["username"];
	        this.password = source["password"];
	        this.clearPassword = source["clearPassword"];
	        this.cipher = source["cipher"];
	        this.uuid = source["uuid"];
	        this.clearUuid = source["clearUuid"];
	        this.flow = source["flow"];
	        this.network = source["network"];
	        this.wsPath = source["wsPath"];
	        this.wsHost = source["wsHost"];
	        this.tls = source["tls"];
	        this.sni = source["sni"];
	        this.skipCertVerify = source["skipCertVerify"];
	        this.udp = source["udp"];
	        this.isDefault = source["isDefault"];
	    }
	}
	
	export class SubscriptionInput {
	    upstreamMode: string;
	    url: string;
	    clearUrl: boolean;
	    fetchMode: string;
	    autoUpdateHours: number;
	    dispatchMode: string;
	    regionFilterRegex: string;
	    manualNodeName: string;
	    manualNodeRawUri: string;
	    clearManualNodeUri: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SubscriptionInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.upstreamMode = source["upstreamMode"];
	        this.url = source["url"];
	        this.clearUrl = source["clearUrl"];
	        this.fetchMode = source["fetchMode"];
	        this.autoUpdateHours = source["autoUpdateHours"];
	        this.dispatchMode = source["dispatchMode"];
	        this.regionFilterRegex = source["regionFilterRegex"];
	        this.manualNodeName = source["manualNodeName"];
	        this.manualNodeRawUri = source["manualNodeRawUri"];
	        this.clearManualNodeUri = source["clearManualNodeUri"];
	    }
	}
	

}

export namespace logger {
	
	export class Entry {
	    // Go type: time
	    timestamp: any;
	    level: string;
	    module: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.timestamp = this.convertValues(source["timestamp"], null);
	        this.level = source["level"];
	        this.module = source["module"];
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace main {
	
	export class AppRuntimeInfo {
	    appId: string;
	    trackedCount: number;
	    frozen: boolean;
	    boundProfileId: string;
	    boundProfileName: string;
	    effectivePort: number;
	    activeDomainRuleCount: number;
	    gateReport?: probe.GateReport;
	    interceptedPackets: number;
	    blockedPackets: number;
	    needsReconnect: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppRuntimeInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appId = source["appId"];
	        this.trackedCount = source["trackedCount"];
	        this.frozen = source["frozen"];
	        this.boundProfileId = source["boundProfileId"];
	        this.boundProfileName = source["boundProfileName"];
	        this.effectivePort = source["effectivePort"];
	        this.activeDomainRuleCount = source["activeDomainRuleCount"];
	        this.gateReport = this.convertValues(source["gateReport"], probe.GateReport);
	        this.interceptedPackets = source["interceptedPackets"];
	        this.blockedPackets = source["blockedPackets"];
	        this.needsReconnect = source["needsReconnect"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DependencyItem {
	    name: string;
	    exists: boolean;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new DependencyItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.exists = source["exists"];
	        this.path = source["path"];
	    }
	}
	export class BootstrapStatus {
	    appVersion: string;
	    state: state.Snapshot;
	    configDir: string;
	    runtimeDir: string;
	    dependencies: DependencyItem[];
	    recentLogs: logger.Entry[];
	
	    static createFrom(source: any = {}) {
	        return new BootstrapStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appVersion = source["appVersion"];
	        this.state = this.convertValues(source["state"], state.Snapshot);
	        this.configDir = source["configDir"];
	        this.runtimeDir = source["runtimeDir"];
	        this.dependencies = this.convertValues(source["dependencies"], DependencyItem);
	        this.recentLogs = this.convertValues(source["recentLogs"], logger.Entry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DashboardState {
	    appVersion: string;
	    state: state.Snapshot;
	    config: config.ConfigView;
	    gate?: probe.GateReport;
	    physicalAdapter?: network.PhysicalAdapter;
	    activeFrontlineNode?: string;
	    elevatedShortcutEnabled: boolean;
	    browserDetectedName?: string;
	    // Go type: time
	    lastHeartbeatAt?: any;
	    recentLogs: logger.Entry[];
	    appRuntimes: Record<string, AppRuntimeInfo>;
	    interceptedPackets: number;
	    blockedPackets: number;
	
	    static createFrom(source: any = {}) {
	        return new DashboardState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appVersion = source["appVersion"];
	        this.state = this.convertValues(source["state"], state.Snapshot);
	        this.config = this.convertValues(source["config"], config.ConfigView);
	        this.gate = this.convertValues(source["gate"], probe.GateReport);
	        this.physicalAdapter = this.convertValues(source["physicalAdapter"], network.PhysicalAdapter);
	        this.activeFrontlineNode = source["activeFrontlineNode"];
	        this.elevatedShortcutEnabled = source["elevatedShortcutEnabled"];
	        this.browserDetectedName = source["browserDetectedName"];
	        this.lastHeartbeatAt = this.convertValues(source["lastHeartbeatAt"], null);
	        this.recentLogs = this.convertValues(source["recentLogs"], logger.Entry);
	        this.appRuntimes = this.convertValues(source["appRuntimes"], AppRuntimeInfo, true);
	        this.interceptedPackets = source["interceptedPackets"];
	        this.blockedPackets = source["blockedPackets"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class LaunchResult {
	    launched: boolean;
	    appId?: string;
	    appName?: string;
	    pid?: number;
	    conflicts?: process.ProcessBrief[];
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new LaunchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.launched = source["launched"];
	        this.appId = source["appId"];
	        this.appName = source["appName"];
	        this.pid = source["pid"];
	        this.conflicts = this.convertValues(source["conflicts"], process.ProcessBrief);
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SubscriptionRefreshResult {
	    nodeCount: number;
	    config: config.ConfigView;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new SubscriptionRefreshResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nodeCount = source["nodeCount"];
	        this.config = this.convertValues(source["config"], config.ConfigView);
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace network {
	
	export class PhysicalAdapter {
	    friendlyName: string;
	    description: string;
	    adapterGuid: string;
	    ifIndex: number;
	    ifType: number;
	    kind: string;
	    ipv4: string;
	    gateway: string;
	    effectiveMetric: number;
	    pnpInstanceId?: string;
	    isPreferred: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PhysicalAdapter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.friendlyName = source["friendlyName"];
	        this.description = source["description"];
	        this.adapterGuid = source["adapterGuid"];
	        this.ifIndex = source["ifIndex"];
	        this.ifType = source["ifType"];
	        this.kind = source["kind"];
	        this.ipv4 = source["ipv4"];
	        this.gateway = source["gateway"];
	        this.effectiveMetric = source["effectiveMetric"];
	        this.pnpInstanceId = source["pnpInstanceId"];
	        this.isPreferred = source["isPreferred"];
	    }
	}

}

export namespace probe {
	
	export class BypassCheckResult {
	    ok: boolean;
	    antigravityFound: boolean;
	    driverReady: boolean;
	    physicalNic: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new BypassCheckResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.antigravityFound = source["antigravityFound"];
	        this.driverReady = source["driverReady"];
	        this.physicalNic = source["physicalNic"];
	        this.message = source["message"];
	    }
	}
	export class DNSExit {
	    ip: string;
	    geo: string;
	    countryCode?: string;
	
	    static createFrom(source: any = {}) {
	        return new DNSExit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ip = source["ip"];
	        this.geo = source["geo"];
	        this.countryCode = source["countryCode"];
	    }
	}
	export class DNSCheckResult {
	    ok: boolean;
	    leakFree: boolean;
	    exits: DNSExit[];
	    source: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new DNSCheckResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.leakFree = source["leakFree"];
	        this.exits = this.convertValues(source["exits"], DNSExit);
	        this.source = source["source"];
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class TimezoneCompare {
	    localName: string;
	    localOffset: string;
	    exitIana: string;
	    exitLabel: string;
	    exitOffset: string;
	    sameOffset: boolean;
	    displaySummary: string;
	
	    static createFrom(source: any = {}) {
	        return new TimezoneCompare(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.localName = source["localName"];
	        this.localOffset = source["localOffset"];
	        this.exitIana = source["exitIana"];
	        this.exitLabel = source["exitLabel"];
	        this.exitOffset = source["exitOffset"];
	        this.sameOffset = source["sameOffset"];
	        this.displaySummary = source["displaySummary"];
	    }
	}
	export class IPCheckResult {
	    ok: boolean;
	    measuredIp: string;
	    expectedIp: string;
	    matched: boolean;
	    matchMode: string;
	    country: string;
	    countryCode: string;
	    region: string;
	    city: string;
	    isp: string;
	    timezone: string;
	    source: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new IPCheckResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.measuredIp = source["measuredIp"];
	        this.expectedIp = source["expectedIp"];
	        this.matched = source["matched"];
	        this.matchMode = source["matchMode"];
	        this.country = source["country"];
	        this.countryCode = source["countryCode"];
	        this.region = source["region"];
	        this.city = source["city"];
	        this.isp = source["isp"];
	        this.timezone = source["timezone"];
	        this.source = source["source"];
	        this.message = source["message"];
	    }
	}
	export class GateReport {
	    passed: boolean;
	    conclusion: string;
	    warningNote?: string;
	    // Go type: time
	    checkedAt: any;
	    ip: IPCheckResult;
	    dns: DNSCheckResult;
	    timezone: TimezoneCompare;
	    bypass: BypassCheckResult;
	    chainLatencyMs: number;
	
	    static createFrom(source: any = {}) {
	        return new GateReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.passed = source["passed"];
	        this.conclusion = source["conclusion"];
	        this.warningNote = source["warningNote"];
	        this.checkedAt = this.convertValues(source["checkedAt"], null);
	        this.ip = this.convertValues(source["ip"], IPCheckResult);
	        this.dns = this.convertValues(source["dns"], DNSCheckResult);
	        this.timezone = this.convertValues(source["timezone"], TimezoneCompare);
	        this.bypass = this.convertValues(source["bypass"], BypassCheckResult);
	        this.chainLatencyMs = source["chainLatencyMs"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace process {
	
	export class ProcessBrief {
	    pid: number;
	    parentPid: number;
	    exeName: string;
	    exePath: string;
	
	    static createFrom(source: any = {}) {
	        return new ProcessBrief(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pid = source["pid"];
	        this.parentPid = source["parentPid"];
	        this.exeName = source["exeName"];
	        this.exePath = source["exePath"];
	    }
	}
	export class ShellOption {
	    name: string;
	    path: string;
	    kind: string;
	
	    static createFrom(source: any = {}) {
	        return new ShellOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	    }
	}
	export class ShortcutInfo {
	    shortcutPath: string;
	    targetPath: string;
	    arguments: string;
	    workingDirectory?: string;
	
	    static createFrom(source: any = {}) {
	        return new ShortcutInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shortcutPath = source["shortcutPath"];
	        this.targetPath = source["targetPath"];
	        this.arguments = source["arguments"];
	        this.workingDirectory = source["workingDirectory"];
	    }
	}

}

export namespace state {
	
	export class Snapshot {
	    status: string;
	    prevStatus: string;
	    message: string;
	    errorCode?: string;
	    profileId?: string;
	    profileName?: string;
	    // Go type: time
	    updatedAt: any;
	    blockedPackets: number;
	    trackedPidCount: number;
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.prevStatus = source["prevStatus"];
	        this.message = source["message"];
	        this.errorCode = source["errorCode"];
	        this.profileId = source["profileId"];
	        this.profileName = source["profileName"];
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	        this.blockedPackets = source["blockedPackets"];
	        this.trackedPidCount = source["trackedPidCount"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

