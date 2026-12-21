export namespace wails {
	
	export class AIChatSummaryDTO {
	    chatId: string;
	    sessionId: string;
	    connectionName?: string;
	    updatedAt: string;
	    preview: string;
	    messageCount: number;
	
	    static createFrom(source: any = {}) {
	        return new AIChatSummaryDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chatId = source["chatId"];
	        this.sessionId = source["sessionId"];
	        this.connectionName = source["connectionName"];
	        this.updatedAt = source["updatedAt"];
	        this.preview = source["preview"];
	        this.messageCount = source["messageCount"];
	    }
	}
	export class AIPairingDTO {
	    mcpRootEnabled: boolean;
	    endpointFile: string;
	    token: string;
	    snippet: string;
	
	    static createFrom(source: any = {}) {
	        return new AIPairingDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mcpRootEnabled = source["mcpRootEnabled"];
	        this.endpointFile = source["endpointFile"];
	        this.token = source["token"];
	        this.snippet = source["snippet"];
	    }
	}
	export class AISettingsDTO {
	    enabled: boolean;
	    dialect: string;
	    confirmationMode: string;
	    chatScope: string;
	    allowNewConnections: boolean;
	    mcpRootEnabled: boolean;
	    baseUrl: string;
	    model: string;
	    guardModel: string;
	    historyRetentionDays: number;
	    systemPrompt: string;
	    alwaysConfirmCommands: string[];
	
	    static createFrom(source: any = {}) {
	        return new AISettingsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.dialect = source["dialect"];
	        this.confirmationMode = source["confirmationMode"];
	        this.chatScope = source["chatScope"];
	        this.allowNewConnections = source["allowNewConnections"];
	        this.mcpRootEnabled = source["mcpRootEnabled"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.guardModel = source["guardModel"];
	        this.historyRetentionDays = source["historyRetentionDays"];
	        this.systemPrompt = source["systemPrompt"];
	        this.alwaysConfirmCommands = source["alwaysConfirmCommands"];
	    }
	}
	export class AIToolCallDTO {
	    id: string;
	    name: string;
	    argsJson: string;
	
	    static createFrom(source: any = {}) {
	        return new AIToolCallDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.argsJson = source["argsJson"];
	    }
	}
	export class AddGitHubRepositoryRequest {
	    url: string;
	    trusted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AddGitHubRepositoryRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.trusted = source["trusted"];
	    }
	}
	export class AgentForwardingDTO {
	    enabled: boolean;
	    identityIds: string[];
	    confirm: string;
	    windowMinutes: number;
	
	    static createFrom(source: any = {}) {
	        return new AgentForwardingDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.identityIds = source["identityIds"];
	        this.confirm = source["confirm"];
	        this.windowMinutes = source["windowMinutes"];
	    }
	}
	export class AppSettingsDTO {
	    lockoutEnabled: boolean;
	    lockoutIdleMinutes: number;
	    lockOnMinimize: boolean;
	    terminalFontFamily: string;
	    terminalFontSize: number;
	    terminalFontColor: string;
	    theme: string;
	    language: string;
	    uiScalePercent: number;
	    tabCloseButton: string;
	    pingEnabled: boolean;
	    pingMode: string;
	    pingIntervalSeconds: number;
	    pingIntervalMin: number;
	    maxConcurrentPings: number;
	    externalEditorPath: string;
	    transferSpeedLimitKbps: number;
	    connectionTimeoutSeconds: number;
	    maxConcurrentTransfers: number;
	    defaultUploadExistsAction: string;
	    defaultDownloadExistsAction: string;
	    sessionHotkeyCreate: string;
	    sessionHotkeyNext: string;
	    sessionHotkeyPrev: string;
	    sessionHotkeyClose: string;
	    localTerminalShellId: string;
	    localTerminalHotkey: string;
	    terminalSearchHotkey: string;
	    multiInputHotkey: string;
	    multiInputStopHotkey: string;
	    auditLogEnabled: boolean;
	    auditRetentionMode: string;
	    auditRetentionDays: number;
	    auditRetentionCount: number;
	    auditShowUsername: boolean;
	    auditShowConnection: boolean;
	    debugLogWindowEnabled: boolean;
	    debugLogLevel: string;
	    updateCheckOnStartup: boolean;
	    autoReconnect: boolean;
	    preserveTerminalContext: boolean;
	    aiEnabled: boolean;
	    aiDialect: string;
	    aiConfirmationMode: string;
	    aiChatScope: string;
	    aiAllowNewConnections: boolean;
	    aiMcpRootEnabled: boolean;
	    aiBaseUrl: string;
	    aiModel: string;
	    aiGuardModel: string;
	    aiHistoryRetentionDays: number;
	    aiSystemPrompt: string;
	    aiAlwaysConfirmCommands: string[];
	    aiKeySet: boolean;
	    aiKeyHint: string;
	
	    static createFrom(source: any = {}) {
	        return new AppSettingsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.lockoutEnabled = source["lockoutEnabled"];
	        this.lockoutIdleMinutes = source["lockoutIdleMinutes"];
	        this.lockOnMinimize = source["lockOnMinimize"];
	        this.terminalFontFamily = source["terminalFontFamily"];
	        this.terminalFontSize = source["terminalFontSize"];
	        this.terminalFontColor = source["terminalFontColor"];
	        this.theme = source["theme"];
	        this.language = source["language"];
	        this.uiScalePercent = source["uiScalePercent"];
	        this.tabCloseButton = source["tabCloseButton"];
	        this.pingEnabled = source["pingEnabled"];
	        this.pingMode = source["pingMode"];
	        this.pingIntervalSeconds = source["pingIntervalSeconds"];
	        this.pingIntervalMin = source["pingIntervalMin"];
	        this.maxConcurrentPings = source["maxConcurrentPings"];
	        this.externalEditorPath = source["externalEditorPath"];
	        this.transferSpeedLimitKbps = source["transferSpeedLimitKbps"];
	        this.connectionTimeoutSeconds = source["connectionTimeoutSeconds"];
	        this.maxConcurrentTransfers = source["maxConcurrentTransfers"];
	        this.defaultUploadExistsAction = source["defaultUploadExistsAction"];
	        this.defaultDownloadExistsAction = source["defaultDownloadExistsAction"];
	        this.sessionHotkeyCreate = source["sessionHotkeyCreate"];
	        this.sessionHotkeyNext = source["sessionHotkeyNext"];
	        this.sessionHotkeyPrev = source["sessionHotkeyPrev"];
	        this.sessionHotkeyClose = source["sessionHotkeyClose"];
	        this.localTerminalShellId = source["localTerminalShellId"];
	        this.localTerminalHotkey = source["localTerminalHotkey"];
	        this.terminalSearchHotkey = source["terminalSearchHotkey"];
	        this.multiInputHotkey = source["multiInputHotkey"];
	        this.multiInputStopHotkey = source["multiInputStopHotkey"];
	        this.auditLogEnabled = source["auditLogEnabled"];
	        this.auditRetentionMode = source["auditRetentionMode"];
	        this.auditRetentionDays = source["auditRetentionDays"];
	        this.auditRetentionCount = source["auditRetentionCount"];
	        this.auditShowUsername = source["auditShowUsername"];
	        this.auditShowConnection = source["auditShowConnection"];
	        this.debugLogWindowEnabled = source["debugLogWindowEnabled"];
	        this.debugLogLevel = source["debugLogLevel"];
	        this.updateCheckOnStartup = source["updateCheckOnStartup"];
	        this.autoReconnect = source["autoReconnect"];
	        this.preserveTerminalContext = source["preserveTerminalContext"];
	        this.aiEnabled = source["aiEnabled"];
	        this.aiDialect = source["aiDialect"];
	        this.aiConfirmationMode = source["aiConfirmationMode"];
	        this.aiChatScope = source["aiChatScope"];
	        this.aiAllowNewConnections = source["aiAllowNewConnections"];
	        this.aiMcpRootEnabled = source["aiMcpRootEnabled"];
	        this.aiBaseUrl = source["aiBaseUrl"];
	        this.aiModel = source["aiModel"];
	        this.aiGuardModel = source["aiGuardModel"];
	        this.aiHistoryRetentionDays = source["aiHistoryRetentionDays"];
	        this.aiSystemPrompt = source["aiSystemPrompt"];
	        this.aiAlwaysConfirmCommands = source["aiAlwaysConfirmCommands"];
	        this.aiKeySet = source["aiKeySet"];
	        this.aiKeyHint = source["aiKeyHint"];
	    }
	}
	export class AuditEntryDTO {
	    id: number;
	    timestamp: string;
	    category: string;
	    sessionId: string;
	    connectionId: string;
	    connectionName: string;
	    host: string;
	    username: string;
	    input: string;
	    redacted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AuditEntryDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.category = source["category"];
	        this.sessionId = source["sessionId"];
	        this.connectionId = source["connectionId"];
	        this.connectionName = source["connectionName"];
	        this.host = source["host"];
	        this.username = source["username"];
	        this.input = source["input"];
	        this.redacted = source["redacted"];
	    }
	}
	export class AuditSessionStateDTO {
	    logSecretsEnabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AuditSessionStateDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.logSecretsEnabled = source["logSecretsEnabled"];
	    }
	}
	export class ConflictInfoDTO {
	    size: number;
	    modTime: string;
	    isDir: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ConflictInfoDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.size = source["size"];
	        this.modTime = source["modTime"];
	        this.isDir = source["isDir"];
	    }
	}
	export class ForwardRuleDTO {
	    id: string;
	    kind: string;
	    bindAddress: string;
	    bindPort: number;
	    targetHost?: string;
	    targetPort?: number;
	    pluginId?: string;
	    providerId?: string;
	    enabled: boolean;
	    allowRemoteGateway?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ForwardRuleDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.bindAddress = source["bindAddress"];
	        this.bindPort = source["bindPort"];
	        this.targetHost = source["targetHost"];
	        this.targetPort = source["targetPort"];
	        this.pluginId = source["pluginId"];
	        this.providerId = source["providerId"];
	        this.enabled = source["enabled"];
	        this.allowRemoteGateway = source["allowRemoteGateway"];
	    }
	}
	export class JumpHopDTO {
	    id: string;
	    host: string;
	    port: number;
	    username: string;
	    authMethod: string;
	    keyAuth?: KeyAuthConfigDTO;
	    passAuth?: PassAuthConfigDTO;
	    pluginAuth?: PluginAuthConfigDTO;
	
	    static createFrom(source: any = {}) {
	        return new JumpHopDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.username = source["username"];
	        this.authMethod = source["authMethod"];
	        this.keyAuth = this.convertValues(source["keyAuth"], KeyAuthConfigDTO);
	        this.passAuth = this.convertValues(source["passAuth"], PassAuthConfigDTO);
	        this.pluginAuth = this.convertValues(source["pluginAuth"], PluginAuthConfigDTO);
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
	export class PluginAuthConfigDTO {
	    pluginId: string;
	    authMethodId: string;
	    fields?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new PluginAuthConfigDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.authMethodId = source["authMethodId"];
	        this.fields = source["fields"];
	    }
	}
	export class PassAuthConfigDTO {
	    passwordId: string;
	
	    static createFrom(source: any = {}) {
	        return new PassAuthConfigDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.passwordId = source["passwordId"];
	    }
	}
	export class KeyAuthConfigDTO {
	    identityIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new KeyAuthConfigDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.identityIds = source["identityIds"];
	    }
	}
	export class ConnectionUserDTO {
	    id: string;
	    username: string;
	    authMethod: string;
	    keyAuth?: KeyAuthConfigDTO;
	    passAuth?: PassAuthConfigDTO;
	    pluginAuth?: PluginAuthConfigDTO;
	    label?: string;
	    credentialSource?: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionUserDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.username = source["username"];
	        this.authMethod = source["authMethod"];
	        this.keyAuth = this.convertValues(source["keyAuth"], KeyAuthConfigDTO);
	        this.passAuth = this.convertValues(source["passAuth"], PassAuthConfigDTO);
	        this.pluginAuth = this.convertValues(source["pluginAuth"], PluginAuthConfigDTO);
	        this.label = source["label"];
	        this.credentialSource = source["credentialSource"];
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
	export class ConnectionDTO {
	    id: string;
	    folderId: string;
	    name: string;
	    host: string;
	    port: number;
	    order: number;
	    protocol?: string;
	    users?: ConnectionUserDTO[];
	    defaultUserId?: string;
	    tags?: string[];
	    jumpChain?: JumpHopDTO[];
	    pluginFields?: Record<string, string>;
	    storedSecretFields?: string[];
	    forwardRules?: ForwardRuleDTO[];
	    agentForwarding?: AgentForwardingDTO;
	    vaultId?: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.folderId = source["folderId"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.order = source["order"];
	        this.protocol = source["protocol"];
	        this.users = this.convertValues(source["users"], ConnectionUserDTO);
	        this.defaultUserId = source["defaultUserId"];
	        this.tags = source["tags"];
	        this.jumpChain = this.convertValues(source["jumpChain"], JumpHopDTO);
	        this.pluginFields = source["pluginFields"];
	        this.storedSecretFields = source["storedSecretFields"];
	        this.forwardRules = this.convertValues(source["forwardRules"], ForwardRuleDTO);
	        this.agentForwarding = this.convertValues(source["agentForwarding"], AgentForwardingDTO);
	        this.vaultId = source["vaultId"];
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
	export class FieldOptionDTO {
	    value: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new FieldOptionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = source["value"];
	        this.label = source["label"];
	    }
	}
	export class FieldValidationDTO {
	    minLength?: number;
	    maxLength?: number;
	    min?: number;
	    max?: number;
	    pattern?: string;
	    maxSizeBytes?: number;
	
	    static createFrom(source: any = {}) {
	        return new FieldValidationDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.minLength = source["minLength"];
	        this.maxLength = source["maxLength"];
	        this.min = source["min"];
	        this.max = source["max"];
	        this.pattern = source["pattern"];
	        this.maxSizeBytes = source["maxSizeBytes"];
	    }
	}
	export class FieldDefDTO {
	    id: string;
	    label: string;
	    type: string;
	    required: boolean;
	    default?: any;
	    placeholder?: string;
	    description?: string;
	    width?: string;
	    order: number;
	    validation?: FieldValidationDTO;
	    options?: FieldOptionDTO[];
	    dependsOn?: string;
	    secret: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FieldDefDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.type = source["type"];
	        this.required = source["required"];
	        this.default = source["default"];
	        this.placeholder = source["placeholder"];
	        this.description = source["description"];
	        this.width = source["width"];
	        this.order = source["order"];
	        this.validation = this.convertValues(source["validation"], FieldValidationDTO);
	        this.options = this.convertValues(source["options"], FieldOptionDTO);
	        this.dependsOn = source["dependsOn"];
	        this.secret = source["secret"];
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
	export class FieldGroupDTO {
	    id: string;
	    label: string;
	    order: number;
	    fields: FieldDefDTO[];
	
	    static createFrom(source: any = {}) {
	        return new FieldGroupDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.order = source["order"];
	        this.fields = this.convertValues(source["fields"], FieldDefDTO);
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
	export class ConnectionProtocolDTO {
	    id: string;
	    label: string;
	    defaultPort?: number;
	    icon?: string;
	    surface?: string;
	    remoteFs?: boolean;
	    fields?: FieldGroupDTO[];
	
	    static createFrom(source: any = {}) {
	        return new ConnectionProtocolDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.defaultPort = source["defaultPort"];
	        this.icon = source["icon"];
	        this.surface = source["surface"];
	        this.remoteFs = source["remoteFs"];
	        this.fields = this.convertValues(source["fields"], FieldGroupDTO);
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
	
	export class CredentialBindingDTO {
	    vault: string;
	    connection: string;
	    user: string;
	    identity?: string;
	    password?: string;
	    suspendedBy?: string;
	
	    static createFrom(source: any = {}) {
	        return new CredentialBindingDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vault = source["vault"];
	        this.connection = source["connection"];
	        this.user = source["user"];
	        this.identity = source["identity"];
	        this.password = source["password"];
	        this.suspendedBy = source["suspendedBy"];
	    }
	}
	export class DeployResultDTO {
	    added: boolean;
	    alreadyPresent: boolean;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new DeployResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.added = source["added"];
	        this.alreadyPresent = source["alreadyPresent"];
	        this.path = source["path"];
	    }
	}
	export class DetachRequestDTO {
	    tabId: string;
	    kind: string;
	    title: string;
	    snapshot: number[];
	    x: number;
	    y: number;
	    width: number;
	    height: number;
	
	    static createFrom(source: any = {}) {
	        return new DetachRequestDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tabId = source["tabId"];
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.snapshot = source["snapshot"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.width = source["width"];
	        this.height = source["height"];
	    }
	}
	export class DialogFieldOptionDTO {
	    value: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new DialogFieldOptionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = source["value"];
	        this.label = source["label"];
	    }
	}
	export class DialogFieldDTO {
	    id: string;
	    label: string;
	    type: string;
	    required: boolean;
	    placeholder?: string;
	    description?: string;
	    width?: string;
	    order: number;
	    dependsOn?: string;
	    options?: DialogFieldOptionDTO[];
	    minLength?: number;
	    maxLength?: number;
	    min?: number;
	    max?: number;
	    pattern?: string;
	
	    static createFrom(source: any = {}) {
	        return new DialogFieldDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.type = source["type"];
	        this.required = source["required"];
	        this.placeholder = source["placeholder"];
	        this.description = source["description"];
	        this.width = source["width"];
	        this.order = source["order"];
	        this.dependsOn = source["dependsOn"];
	        this.options = this.convertValues(source["options"], DialogFieldOptionDTO);
	        this.minLength = source["minLength"];
	        this.maxLength = source["maxLength"];
	        this.min = source["min"];
	        this.max = source["max"];
	        this.pattern = source["pattern"];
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
	
	export class DialogSectionDTO {
	    id: string;
	    label: string;
	    order: number;
	    fields: DialogFieldDTO[];
	
	    static createFrom(source: any = {}) {
	        return new DialogSectionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.order = source["order"];
	        this.fields = this.convertValues(source["fields"], DialogFieldDTO);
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
	export class DiscoveryActionDTO {
	    id: string;
	    label: string;
	    iconId?: string;
	    danger?: boolean;
	    confirm?: string;
	    multi?: boolean;
	    role?: string;
	
	    static createFrom(source: any = {}) {
	        return new DiscoveryActionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.iconId = source["iconId"];
	        this.danger = source["danger"];
	        this.confirm = source["confirm"];
	        this.multi = source["multi"];
	        this.role = source["role"];
	    }
	}
	export class DiscoveryTruncatedDTO {
	    shown: number;
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new DiscoveryTruncatedDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shown = source["shown"];
	        this.total = source["total"];
	    }
	}
	export class DiscoveryBranchDTO {
	    state: string;
	    error?: string;
	    truncated?: DiscoveryTruncatedDTO;
	
	    static createFrom(source: any = {}) {
	        return new DiscoveryBranchDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.error = source["error"];
	        this.truncated = this.convertValues(source["truncated"], DiscoveryTruncatedDTO);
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
	export class DiscoveryStatusDTO {
	    tone: string;
	    color?: string;
	    tooltip?: string;
	
	    static createFrom(source: any = {}) {
	        return new DiscoveryStatusDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tone = source["tone"];
	        this.color = source["color"];
	        this.tooltip = source["tooltip"];
	    }
	}
	export class DiscoveryNodeDTO {
	    id: string;
	    parentId: string;
	    kind: string;
	    label: string;
	    iconId?: string;
	    order: number;
	    status?: DiscoveryStatusDTO;
	    actions: DiscoveryActionDTO[];
	    defaultActionId?: string;
	
	    static createFrom(source: any = {}) {
	        return new DiscoveryNodeDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.parentId = source["parentId"];
	        this.kind = source["kind"];
	        this.label = source["label"];
	        this.iconId = source["iconId"];
	        this.order = source["order"];
	        this.status = this.convertValues(source["status"], DiscoveryStatusDTO);
	        this.actions = this.convertValues(source["actions"], DiscoveryActionDTO);
	        this.defaultActionId = source["defaultActionId"];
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
	export class DiscoveryPluginTreeDTO {
	    pluginId: string;
	    nodes: DiscoveryNodeDTO[];
	    branches: Record<string, DiscoveryBranchDTO>;
	
	    static createFrom(source: any = {}) {
	        return new DiscoveryPluginTreeDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.nodes = this.convertValues(source["nodes"], DiscoveryNodeDTO);
	        this.branches = this.convertValues(source["branches"], DiscoveryBranchDTO, true);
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
	export class DiscoverySnapshotDTO {
	    connectionId: string;
	    plugins: DiscoveryPluginTreeDTO[];
	
	    static createFrom(source: any = {}) {
	        return new DiscoverySnapshotDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connectionId = source["connectionId"];
	        this.plugins = this.convertValues(source["plugins"], DiscoveryPluginTreeDTO);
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
	
	
	export class DropPointDTO {
	    x: number;
	    y: number;
	    outside: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DropPointDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.x = source["x"];
	        this.y = source["y"];
	        this.outside = source["outside"];
	    }
	}
	export class EnableSyncRequest {
	    serverUrl: string;
	    identityKey: string;
	    username: string;
	    password: string;
	    invite: string;
	    register: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EnableSyncRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.serverUrl = source["serverUrl"];
	        this.identityKey = source["identityKey"];
	        this.username = source["username"];
	        this.password = source["password"];
	        this.invite = source["invite"];
	        this.register = source["register"];
	    }
	}
	export class EnableSyncResultDTO {
	    joinNeeded: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EnableSyncResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.joinNeeded = source["joinNeeded"];
	    }
	}
	export class ResolvedActionDTO {
	    target: string;
	    action: string;
	    newName?: string;
	
	    static createFrom(source: any = {}) {
	        return new ResolvedActionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.action = source["action"];
	        this.newName = source["newName"];
	    }
	}
	export class PlannedFileDTO {
	    source: string;
	    target: string;
	    size: number;
	    srcModTime: string;
	    conflict?: ConflictInfoDTO;
	
	    static createFrom(source: any = {}) {
	        return new PlannedFileDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.target = source["target"];
	        this.size = source["size"];
	        this.srcModTime = source["srcModTime"];
	        this.conflict = this.convertValues(source["conflict"], ConflictInfoDTO);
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
	export class TransferPlanDTO {
	    kind: string;
	    opID: string;
	    destDir: string;
	    dirs: string[];
	    files: PlannedFileDTO[];
	
	    static createFrom(source: any = {}) {
	        return new TransferPlanDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.opID = source["opID"];
	        this.destDir = source["destDir"];
	        this.dirs = source["dirs"];
	        this.files = this.convertValues(source["files"], PlannedFileDTO);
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
	export class ExecutePlanDTO {
	    plan: TransferPlanDTO;
	    resolutions: ResolvedActionDTO[];
	
	    static createFrom(source: any = {}) {
	        return new ExecutePlanDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.plan = this.convertValues(source["plan"], TransferPlanDTO);
	        this.resolutions = this.convertValues(source["resolutions"], ResolvedActionDTO);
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
	export class FetchGitHubPluginsRequest {
	    url: string;
	    forceRefresh: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FetchGitHubPluginsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.forceRefresh = source["forceRefresh"];
	    }
	}
	
	
	
	
	export class FolderDTO {
	    id: string;
	    name: string;
	    parentId: string;
	    order: number;
	    vaultId?: string;
	
	    static createFrom(source: any = {}) {
	        return new FolderDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.parentId = source["parentId"];
	        this.order = source["order"];
	        this.vaultId = source["vaultId"];
	    }
	}
	
	export class GitHubReleaseSummaryDTO {
	    tag: string;
	    name: string;
	    publishedAt: string;
	    prerelease: boolean;
	    platformSupported: boolean;
	    platforms: PlatformInfoDTO[];
	
	    static createFrom(source: any = {}) {
	        return new GitHubReleaseSummaryDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tag = source["tag"];
	        this.name = source["name"];
	        this.publishedAt = source["publishedAt"];
	        this.prerelease = source["prerelease"];
	        this.platformSupported = source["platformSupported"];
	        this.platforms = this.convertValues(source["platforms"], PlatformInfoDTO);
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
	export class PlatformInfoDTO {
	    os: string;
	    arch: string;
	    assetName: string;
	
	    static createFrom(source: any = {}) {
	        return new PlatformInfoDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.os = source["os"];
	        this.arch = source["arch"];
	        this.assetName = source["assetName"];
	    }
	}
	export class GitHubPluginMetadataDTO {
	    repositoryUrl: string;
	    id: string;
	    name: string;
	    version: string;
	    description: string;
	    author: string;
	    license: string;
	    platforms: PlatformInfoDTO[];
	    availableReleases: GitHubReleaseSummaryDTO[];
	    latestRelease: string;
	    prerelease: boolean;
	    publishedAt: string;
	    readme: string;
	    platformSupported: boolean;
	    installed: boolean;
	    installedVersion: string;
	    installedReleaseTag: string;
	
	    static createFrom(source: any = {}) {
	        return new GitHubPluginMetadataDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repositoryUrl = source["repositoryUrl"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.description = source["description"];
	        this.author = source["author"];
	        this.license = source["license"];
	        this.platforms = this.convertValues(source["platforms"], PlatformInfoDTO);
	        this.availableReleases = this.convertValues(source["availableReleases"], GitHubReleaseSummaryDTO);
	        this.latestRelease = source["latestRelease"];
	        this.prerelease = source["prerelease"];
	        this.publishedAt = source["publishedAt"];
	        this.readme = source["readme"];
	        this.platformSupported = source["platformSupported"];
	        this.installed = source["installed"];
	        this.installedVersion = source["installedVersion"];
	        this.installedReleaseTag = source["installedReleaseTag"];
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
	export class GitHubPluginListDTO {
	    repositoryUrl: string;
	    plugins: GitHubPluginMetadataDTO[];
	
	    static createFrom(source: any = {}) {
	        return new GitHubPluginListDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repositoryUrl = source["repositoryUrl"];
	        this.plugins = this.convertValues(source["plugins"], GitHubPluginMetadataDTO);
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
	
	export class GitHubPluginPreviewResponseDTO {
	    repositoryUrl: string;
	    repositoryTrusted: boolean;
	    id: string;
	    name: string;
	    version: string;
	    description: string;
	    author: string;
	    license: string;
	    currentPlatform: string;
	    platformSupported: boolean;
	    supportedPlatforms: string[];
	    latestRelease: string;
	    releaseTag: string;
	    prerelease: boolean;
	    publishedDate: string;
	    readme: string;
	    requiresSecretAccess: boolean;
	    requiresAuthProviderAccess: boolean;
	    requiresTunnelProviderAccess: boolean;
	    multiSessionWarning: boolean;
	    arbitraryNetworkWarning: boolean;
	    execAccessWarning: boolean;
	    unsignedPlugin: boolean;
	    untrustedSource: boolean;
	    compatible: boolean;
	    compatibilityIssues: string[];
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new GitHubPluginPreviewResponseDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repositoryUrl = source["repositoryUrl"];
	        this.repositoryTrusted = source["repositoryTrusted"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.description = source["description"];
	        this.author = source["author"];
	        this.license = source["license"];
	        this.currentPlatform = source["currentPlatform"];
	        this.platformSupported = source["platformSupported"];
	        this.supportedPlatforms = source["supportedPlatforms"];
	        this.latestRelease = source["latestRelease"];
	        this.releaseTag = source["releaseTag"];
	        this.prerelease = source["prerelease"];
	        this.publishedDate = source["publishedDate"];
	        this.readme = source["readme"];
	        this.requiresSecretAccess = source["requiresSecretAccess"];
	        this.requiresAuthProviderAccess = source["requiresAuthProviderAccess"];
	        this.requiresTunnelProviderAccess = source["requiresTunnelProviderAccess"];
	        this.multiSessionWarning = source["multiSessionWarning"];
	        this.arbitraryNetworkWarning = source["arbitraryNetworkWarning"];
	        this.execAccessWarning = source["execAccessWarning"];
	        this.unsignedPlugin = source["unsignedPlugin"];
	        this.untrustedSource = source["untrustedSource"];
	        this.compatible = source["compatible"];
	        this.compatibilityIssues = source["compatibilityIssues"];
	        this.warnings = source["warnings"];
	    }
	}
	
	export class GitHubRepositoryDTO {
	    url: string;
	    owner: string;
	    repo: string;
	    displayName: string;
	    addedAt: string;
	    lastFetchedAt?: string;
	    trusted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new GitHubRepositoryDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.owner = source["owner"];
	        this.repo = source["repo"];
	        this.displayName = source["displayName"];
	        this.addedAt = source["addedAt"];
	        this.lastFetchedAt = source["lastFetchedAt"];
	        this.trusted = source["trusted"];
	    }
	}
	export class IdentityDTO {
	    id: string;
	    comment: string;
	    keyType: string;
	    bits?: number;
	    publicKey?: string;
	    fingerprint?: string;
	    encrypted: boolean;
	    policy?: string;
	    cachePolicy?: string;
	    cacheTtlSeconds?: number;
	    allowPlugins: boolean;
	    allowForwarding: boolean;
	    nonExportable: boolean;
	    migrationPending: boolean;
	    createdAt?: string;
	    source?: string;
	
	    static createFrom(source: any = {}) {
	        return new IdentityDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.comment = source["comment"];
	        this.keyType = source["keyType"];
	        this.bits = source["bits"];
	        this.publicKey = source["publicKey"];
	        this.fingerprint = source["fingerprint"];
	        this.encrypted = source["encrypted"];
	        this.policy = source["policy"];
	        this.cachePolicy = source["cachePolicy"];
	        this.cacheTtlSeconds = source["cacheTtlSeconds"];
	        this.allowPlugins = source["allowPlugins"];
	        this.allowForwarding = source["allowForwarding"];
	        this.nonExportable = source["nonExportable"];
	        this.migrationPending = source["migrationPending"];
	        this.createdAt = source["createdAt"];
	        this.source = source["source"];
	    }
	}
	
	
	export class KeyOptionsDTO {
	    cachePolicy: string;
	    cacheTtlSeconds: number;
	    allowPlugins: boolean;
	    allowForwarding: boolean;
	    nonExportable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new KeyOptionsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cachePolicy = source["cachePolicy"];
	        this.cacheTtlSeconds = source["cacheTtlSeconds"];
	        this.allowPlugins = source["allowPlugins"];
	        this.allowForwarding = source["allowForwarding"];
	        this.nonExportable = source["nonExportable"];
	    }
	}
	export class KeyUsageDTO {
	    connectionId: string;
	    connectionName: string;
	    username: string;
	    hop?: string;
	
	    static createFrom(source: any = {}) {
	        return new KeyUsageDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connectionId = source["connectionId"];
	        this.connectionName = source["connectionName"];
	        this.username = source["username"];
	        this.hop = source["hop"];
	    }
	}
	export class KnownHostDTO {
	    host: string;
	    keyType: string;
	    fingerprint: string;
	
	    static createFrom(source: any = {}) {
	        return new KnownHostDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.keyType = source["keyType"];
	        this.fingerprint = source["fingerprint"];
	    }
	}
	export class LocalNodeDTO {
	    name: string;
	    path: string;
	    isDir: boolean;
	    size: number;
	    modTime?: string;
	    mode?: string;
	    owner?: string;
	
	    static createFrom(source: any = {}) {
	        return new LocalNodeDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.isDir = source["isDir"];
	        this.size = source["size"];
	        this.modTime = source["modTime"];
	        this.mode = source["mode"];
	        this.owner = source["owner"];
	    }
	}
	export class LocalTerminalDTO {
	    id: string;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new LocalTerminalDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	    }
	}
	export class LocaleInfoDTO {
	    code: string;
	    name: string;
	    builtin: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LocaleInfoDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.builtin = source["builtin"];
	    }
	}
	export class LocaleMessagesDTO {
	    code: string;
	    name: string;
	    messages: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new LocaleMessagesDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.messages = source["messages"];
	    }
	}
	export class MessageDTO {
	    role: string;
	    content: string;
	    toolCallId?: string;
	    toolName?: string;
	    toolCalls?: AIToolCallDTO[];
	
	    static createFrom(source: any = {}) {
	        return new MessageDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.content = source["content"];
	        this.toolCallId = source["toolCallId"];
	        this.toolName = source["toolName"];
	        this.toolCalls = this.convertValues(source["toolCalls"], AIToolCallDTO);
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
	export class PendingKeyDTO {
	    id: string;
	    comment: string;
	    keyType: string;
	
	    static createFrom(source: any = {}) {
	        return new PendingKeyDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.comment = source["comment"];
	        this.keyType = source["keyType"];
	    }
	}
	export class MigrationPlanDTO {
	    required: boolean;
	    keys: PendingKeyDTO[];
	
	    static createFrom(source: any = {}) {
	        return new MigrationPlanDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.required = source["required"];
	        this.keys = this.convertValues(source["keys"], PendingKeyDTO);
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
	export class MigrationReportDTO {
	    fromVersion: number;
	    toVersion: number;
	    converted: string[];
	    skipped: string[];
	    backupPath: string;
	    recoveryKey?: string;
	
	    static createFrom(source: any = {}) {
	        return new MigrationReportDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fromVersion = source["fromVersion"];
	        this.toVersion = source["toVersion"];
	        this.converted = source["converted"];
	        this.skipped = source["skipped"];
	        this.backupPath = source["backupPath"];
	        this.recoveryKey = source["recoveryKey"];
	    }
	}
	export class NodeDetailsDTO {
	    sections: DialogSectionDTO[];
	    values: Record<string, string>;
	    editable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NodeDetailsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sections = this.convertValues(source["sections"], DialogSectionDTO);
	        this.values = source["values"];
	        this.editable = source["editable"];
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
	
	export class PeerTrustDTO {
	    scope: string;
	    subject: string;
	    fingerprint: string;
	    addedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new PeerTrustDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.scope = source["scope"];
	        this.subject = source["subject"];
	        this.fingerprint = source["fingerprint"];
	        this.addedAt = source["addedAt"];
	    }
	}
	
	export class PingResultDTO {
	    connectionId: string;
	    reachable: boolean;
	    latencyMs: number;
	
	    static createFrom(source: any = {}) {
	        return new PingResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connectionId = source["connectionId"];
	        this.reachable = source["reachable"];
	        this.latencyMs = source["latencyMs"];
	    }
	}
	
	
	
	export class PluginAuthMethodDTO {
	    pluginId: string;
	    id: string;
	    label: string;
	    kind: string;
	    fields?: FieldGroupDTO[];
	
	    static createFrom(source: any = {}) {
	        return new PluginAuthMethodDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.id = source["id"];
	        this.label = source["label"];
	        this.kind = source["kind"];
	        this.fields = this.convertValues(source["fields"], FieldGroupDTO);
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
	export class PluginCommandDTO {
	    pluginId: string;
	    id: string;
	    fullId: string;
	    title: string;
	    category?: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginCommandDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.id = source["id"];
	        this.fullId = source["fullId"];
	        this.title = source["title"];
	        this.category = source["category"];
	    }
	}
	export class PluginTunnelProviderDTO {
	    pluginId: string;
	    id: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginTunnelProviderDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.id = source["id"];
	        this.label = source["label"];
	    }
	}
	export class PluginStatusBarDTO {
	    pluginId: string;
	    id: string;
	    text: string;
	    tooltip?: string;
	    priority?: number;
	
	    static createFrom(source: any = {}) {
	        return new PluginStatusBarDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.id = source["id"];
	        this.text = source["text"];
	        this.tooltip = source["tooltip"];
	        this.priority = source["priority"];
	    }
	}
	export class PluginViewDTO {
	    pluginId: string;
	    id: string;
	    fullId: string;
	    location: string;
	    title: string;
	    type?: string;
	    entry?: string;
	    assetUrl: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginViewDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.id = source["id"];
	        this.fullId = source["fullId"];
	        this.location = source["location"];
	        this.title = source["title"];
	        this.type = source["type"];
	        this.entry = source["entry"];
	        this.assetUrl = source["assetUrl"];
	    }
	}
	export class PluginContributionsDTO {
	    commands: PluginCommandDTO[];
	    views: PluginViewDTO[];
	    statusBar: PluginStatusBarDTO[];
	    authMethods: PluginAuthMethodDTO[];
	    tunnelProviders: PluginTunnelProviderDTO[];
	
	    static createFrom(source: any = {}) {
	        return new PluginContributionsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.commands = this.convertValues(source["commands"], PluginCommandDTO);
	        this.views = this.convertValues(source["views"], PluginViewDTO);
	        this.statusBar = this.convertValues(source["statusBar"], PluginStatusBarDTO);
	        this.authMethods = this.convertValues(source["authMethods"], PluginAuthMethodDTO);
	        this.tunnelProviders = this.convertValues(source["tunnelProviders"], PluginTunnelProviderDTO);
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
	export class PluginDTO {
	    id: string;
	    name: string;
	    version: string;
	    description: string;
	    source: string;
	    state: string;
	    requiresSecretAccess: boolean;
	    signed: boolean;
	    enabled: boolean;
	    onDemand?: boolean;
	    sandboxMode?: string;
	    discoveryIcons?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new PluginDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.description = source["description"];
	        this.source = source["source"];
	        this.state = source["state"];
	        this.requiresSecretAccess = source["requiresSecretAccess"];
	        this.signed = source["signed"];
	        this.enabled = source["enabled"];
	        this.onDemand = source["onDemand"];
	        this.sandboxMode = source["sandboxMode"];
	        this.discoveryIcons = source["discoveryIcons"];
	    }
	}
	export class PluginInstallPreviewDTO {
	    id: string;
	    name: string;
	    version: string;
	    description: string;
	    signed: boolean;
	    signatureVerified: boolean;
	    checksumPresent: boolean;
	    requiresSecretAccess: boolean;
	    requiresAuthProviderAccess: boolean;
	    requiresTunnelProviderAccess: boolean;
	    multiSessionWarning: boolean;
	    arbitraryNetworkWarning: boolean;
	    execAccessWarning: boolean;
	    unsignedWarning: boolean;
	    untrustedSignatureWarning: boolean;
	    permissions: string[];
	
	    static createFrom(source: any = {}) {
	        return new PluginInstallPreviewDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.description = source["description"];
	        this.signed = source["signed"];
	        this.signatureVerified = source["signatureVerified"];
	        this.checksumPresent = source["checksumPresent"];
	        this.requiresSecretAccess = source["requiresSecretAccess"];
	        this.requiresAuthProviderAccess = source["requiresAuthProviderAccess"];
	        this.requiresTunnelProviderAccess = source["requiresTunnelProviderAccess"];
	        this.multiSessionWarning = source["multiSessionWarning"];
	        this.arbitraryNetworkWarning = source["arbitraryNetworkWarning"];
	        this.execAccessWarning = source["execAccessWarning"];
	        this.unsignedWarning = source["unsignedWarning"];
	        this.untrustedSignatureWarning = source["untrustedSignatureWarning"];
	        this.permissions = source["permissions"];
	    }
	}
	export class PluginPingResultDTO {
	    pluginId: string;
	    result: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new PluginPingResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.result = source["result"];
	    }
	}
	export class PluginPublisherKeyPairDTO {
	    publicKey: string;
	    privateKey: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginPublisherKeyPairDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.publicKey = source["publicKey"];
	        this.privateKey = source["privateKey"];
	    }
	}
	export class PluginSettingsDTO {
	    trustedPublisherKeys: string[];
	    requireSignedPlugins: boolean;
	    allowUnsandboxedFallback: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingsDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.trustedPublisherKeys = source["trustedPublisherKeys"];
	        this.requireSignedPlugins = source["requireSignedPlugins"];
	        this.allowUnsandboxedFallback = source["allowUnsandboxedFallback"];
	    }
	}
	export class PluginSettingsSaveResultDTO {
	    saved: boolean;
	    reauthRequired: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingsSaveResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.saved = source["saved"];
	        this.reauthRequired = source["reauthRequired"];
	    }
	}
	export class PluginSourceDTO {
	    id: string;
	    kind: string;
	    displayName: string;
	    trusted: boolean;
	    removable: boolean;
	    available: boolean;
	    unavailableReason?: string;
	    addedAt?: string;
	    lastFetchedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginSourceDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.displayName = source["displayName"];
	        this.trusted = source["trusted"];
	        this.removable = source["removable"];
	        this.available = source["available"];
	        this.unavailableReason = source["unavailableReason"];
	        this.addedAt = source["addedAt"];
	        this.lastFetchedAt = source["lastFetchedAt"];
	    }
	}
	
	
	
	export class PuTTYSessionDTO {
	    name: string;
	    hostName: string;
	    port: number;
	    userName: string;
	
	    static createFrom(source: any = {}) {
	        return new PuTTYSessionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.hostName = source["hostName"];
	        this.port = source["port"];
	        this.userName = source["userName"];
	    }
	}
	export class RecoveryKeyDTO {
	    key: string;
	
	    static createFrom(source: any = {}) {
	        return new RecoveryKeyDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	    }
	}
	export class RemoteNodeDTO {
	    path: string;
	    name: string;
	    isDir: boolean;
	    size: number;
	    modTime: string;
	    mode?: string;
	    owner?: string;
	    group?: string;
	
	    static createFrom(source: any = {}) {
	        return new RemoteNodeDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.isDir = source["isDir"];
	        this.size = source["size"];
	        this.modTime = source["modTime"];
	        this.mode = source["mode"];
	        this.owner = source["owner"];
	        this.group = source["group"];
	    }
	}
	
	export class SSHConfigHostDTO {
	    alias: string;
	    hostName: string;
	    port: number;
	    user: string;
	    keyCount: number;
	    jumpAliases: string[];
	    duplicate: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SSHConfigHostDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.alias = source["alias"];
	        this.hostName = source["hostName"];
	        this.port = source["port"];
	        this.user = source["user"];
	        this.keyCount = source["keyCount"];
	        this.jumpAliases = source["jumpAliases"];
	        this.duplicate = source["duplicate"];
	    }
	}
	export class SSHConfigImportResultDTO {
	    connections: ConnectionDTO[];
	    importedKeys: number;
	    failedKeys: number;
	    skippedAliases: string[];
	
	    static createFrom(source: any = {}) {
	        return new SSHConfigImportResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connections = this.convertValues(source["connections"], ConnectionDTO);
	        this.importedKeys = source["importedKeys"];
	        this.failedKeys = source["failedKeys"];
	        this.skippedAliases = source["skippedAliases"];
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
	export class SSHConfigNoticeDTO {
	    kind: string;
	    target: string;
	
	    static createFrom(source: any = {}) {
	        return new SSHConfigNoticeDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.target = source["target"];
	    }
	}
	export class SSHConfigPreviewDTO {
	    path: string;
	    hosts: SSHConfigHostDTO[];
	    keyFileCount: number;
	    notices: SSHConfigNoticeDTO[];
	
	    static createFrom(source: any = {}) {
	        return new SSHConfigPreviewDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.hosts = this.convertValues(source["hosts"], SSHConfigHostDTO);
	        this.keyFileCount = source["keyFileCount"];
	        this.notices = this.convertValues(source["notices"], SSHConfigNoticeDTO);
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
	export class SessionEmbedDTO {
	    uiUrl: string;
	    tunnelUrl: string;
	    sandbox: string[];
	
	    static createFrom(source: any = {}) {
	        return new SessionEmbedDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uiUrl = source["uiUrl"];
	        this.tunnelUrl = source["tunnelUrl"];
	        this.sandbox = source["sandbox"];
	    }
	}
	export class SessionDTO {
	    sessionId: string;
	    connectionId: string;
	    connectionName: string;
	    protocol?: string;
	    surface?: string;
	    state: string;
	    errorMessage: string;
	    connectionLost: boolean;
	    embed?: SessionEmbedDTO;
	
	    static createFrom(source: any = {}) {
	        return new SessionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.connectionId = source["connectionId"];
	        this.connectionName = source["connectionName"];
	        this.protocol = source["protocol"];
	        this.surface = source["surface"];
	        this.state = source["state"];
	        this.errorMessage = source["errorMessage"];
	        this.connectionLost = source["connectionLost"];
	        this.embed = this.convertValues(source["embed"], SessionEmbedDTO);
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
	
	export class SetGitHubRepositoryTrustRequest {
	    url: string;
	    trusted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SetGitHubRepositoryTrustRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.trusted = source["trusted"];
	    }
	}
	export class ShellOptionDTO {
	    id: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new ShellOptionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	    }
	}
	export class SyncConflictDTO {
	    id: string;
	    recordType: string;
	    itemKey: string;
	    itemName?: string;
	    path: string[];
	    pathNames: string[];
	    secret: boolean;
	    local?: string;
	    remote?: string;
	    atUnixMilli: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncConflictDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.recordType = source["recordType"];
	        this.itemKey = source["itemKey"];
	        this.itemName = source["itemName"];
	        this.path = source["path"];
	        this.pathNames = source["pathNames"];
	        this.secret = source["secret"];
	        this.local = source["local"];
	        this.remote = source["remote"];
	        this.atUnixMilli = source["atUnixMilli"];
	    }
	}
	export class SyncDeviceDTO {
	    id: string;
	    name: string;
	    platform: string;
	    createdUnixMilli: number;
	    revoked: boolean;
	    current: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SyncDeviceDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.platform = source["platform"];
	        this.createdUnixMilli = source["createdUnixMilli"];
	        this.revoked = source["revoked"];
	        this.current = source["current"];
	    }
	}
	export class SyncHeldDTO {
	    vault: string;
	    record: string;
	    type: string;
	    key: string;
	    name?: string;
	    reason: string;
	    pending: boolean;
	    atUnixMilli: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncHeldDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vault = source["vault"];
	        this.record = source["record"];
	        this.type = source["type"];
	        this.key = source["key"];
	        this.name = source["name"];
	        this.reason = source["reason"];
	        this.pending = source["pending"];
	        this.atUnixMilli = source["atUnixMilli"];
	    }
	}
	export class SyncPluginDataDTO {
	    pluginId: string;
	    name: string;
	    enabled: boolean;
	    waiting: number;
	    files: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncPluginDataDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.name = source["name"];
	        this.enabled = source["enabled"];
	        this.waiting = source["waiting"];
	        this.files = source["files"];
	    }
	}
	export class SyncPluginInstallRequest {
	    pluginId: string;
	    secret: boolean;
	    auth: boolean;
	    tunnel: boolean;
	    multiSession: boolean;
	    network: boolean;
	    exec: boolean;
	    acceptDifferent: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SyncPluginInstallRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.secret = source["secret"];
	        this.auth = source["auth"];
	        this.tunnel = source["tunnel"];
	        this.multiSession = source["multiSession"];
	        this.network = source["network"];
	        this.exec = source["exec"];
	        this.acceptDifferent = source["acceptDifferent"];
	    }
	}
	export class SyncPluginInstallResultDTO {
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncPluginInstallResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	    }
	}
	export class SyncPluginOfferDTO {
	    pluginId: string;
	    version: string;
	    state: string;
	    repo?: string;
	    tag?: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncPluginOfferDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pluginId = source["pluginId"];
	        this.version = source["version"];
	        this.state = source["state"];
	        this.repo = source["repo"];
	        this.tag = source["tag"];
	    }
	}
	export class SyncServerProbeDTO {
	    identityKey: string;
	    fingerprint: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncServerProbeDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.identityKey = source["identityKey"];
	        this.fingerprint = source["fingerprint"];
	    }
	}
	export class SyncStatusDTO {
	    enabled: boolean;
	    running: boolean;
	    state: string;
	    message?: string;
	    held: number;
	    quarantined: number;
	    conflicts?: number;
	    serverUrl?: string;
	    username?: string;
	    fingerprint?: string;
	    rekeyPending?: boolean;
	    joinPending?: boolean;
	    newDevices?: SyncDeviceDTO[];
	    accountFingerprint?: string;
	    stopReason?: string;
	    applied?: number;
	    vaultsChanged?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SyncStatusDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.running = source["running"];
	        this.state = source["state"];
	        this.message = source["message"];
	        this.held = source["held"];
	        this.quarantined = source["quarantined"];
	        this.conflicts = source["conflicts"];
	        this.serverUrl = source["serverUrl"];
	        this.username = source["username"];
	        this.fingerprint = source["fingerprint"];
	        this.rekeyPending = source["rekeyPending"];
	        this.joinPending = source["joinPending"];
	        this.newDevices = this.convertValues(source["newDevices"], SyncDeviceDTO);
	        this.accountFingerprint = source["accountFingerprint"];
	        this.stopReason = source["stopReason"];
	        this.applied = source["applied"];
	        this.vaultsChanged = source["vaultsChanged"];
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
	export class SyncTrashItemDTO {
	    record: string;
	    type: string;
	    key: string;
	    name?: string;
	    deletedUnixMilli: number;
	    purgeUnixMilli: number;
	    restorable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SyncTrashItemDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.record = source["record"];
	        this.type = source["type"];
	        this.key = source["key"];
	        this.name = source["name"];
	        this.deletedUnixMilli = source["deletedUnixMilli"];
	        this.purgeUnixMilli = source["purgeUnixMilli"];
	        this.restorable = source["restorable"];
	    }
	}
	export class TeamDTO {
	    vault: string;
	    name: string;
	    role: string;
	
	    static createFrom(source: any = {}) {
	        return new TeamDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vault = source["vault"];
	        this.name = source["name"];
	        this.role = source["role"];
	    }
	}
	export class TeamInvitationDTO {
	    vault: string;
	    name: string;
	    role: string;
	    inviter: string;
	    inviterFingerprint: string;
	    inviterUsername: string;
	    inviterKnown: boolean;
	    inviterVerified: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TeamInvitationDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vault = source["vault"];
	        this.name = source["name"];
	        this.role = source["role"];
	        this.inviter = source["inviter"];
	        this.inviterFingerprint = source["inviterFingerprint"];
	        this.inviterUsername = source["inviterUsername"];
	        this.inviterKnown = source["inviterKnown"];
	        this.inviterVerified = source["inviterVerified"];
	    }
	}
	export class TeamInviteRequest {
	    vault: string;
	    username: string;
	    fingerprint: string;
	    role: string;
	    verified: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TeamInviteRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vault = source["vault"];
	        this.username = source["username"];
	        this.fingerprint = source["fingerprint"];
	        this.role = source["role"];
	        this.verified = source["verified"];
	    }
	}
	export class TeamInviteeDTO {
	    username: string;
	    fingerprint: string;
	    known: boolean;
	    verified: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TeamInviteeDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.username = source["username"];
	        this.fingerprint = source["fingerprint"];
	        this.known = source["known"];
	        this.verified = source["verified"];
	    }
	}
	export class TeamMemberDTO {
	    account: string;
	    username: string;
	    fingerprint: string;
	    role: string;
	    verified: boolean;
	    current: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TeamMemberDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.account = source["account"];
	        this.username = source["username"];
	        this.fingerprint = source["fingerprint"];
	        this.role = source["role"];
	        this.verified = source["verified"];
	        this.current = source["current"];
	    }
	}
	
	export class UnlockResultDTO {
	    method: string;
	    recoveryKey?: string;
	
	    static createFrom(source: any = {}) {
	        return new UnlockResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.method = source["method"];
	        this.recoveryKey = source["recoveryKey"];
	    }
	}
	export class UpdateStatusDTO {
	    currentVersion: string;
	    latestVersion: string;
	    releaseUrl: string;
	    updateAvailable: boolean;
	    checked: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UpdateStatusDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currentVersion = source["currentVersion"];
	        this.latestVersion = source["latestVersion"];
	        this.releaseUrl = source["releaseUrl"];
	        this.updateAvailable = source["updateAvailable"];
	        this.checked = source["checked"];
	    }
	}
	export class VersionInfoDTO {
	    appVersion: string;
	    coreVersion: string;
	    pluginApiVersion: string;
	
	    static createFrom(source: any = {}) {
	        return new VersionInfoDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appVersion = source["appVersion"];
	        this.coreVersion = source["coreVersion"];
	        this.pluginApiVersion = source["pluginApiVersion"];
	    }
	}

}

