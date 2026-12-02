export namespace ai {
	
	export class Provider {
	    id: string;
	    name: string;
	    command: string;
	    args: string[];
	    maxChars: number;
	    chunkChars: number;
	    installTip: string;
	
	    static createFrom(source: any = {}) {
	        return new Provider(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.command = source["command"];
	        this.args = source["args"];
	        this.maxChars = source["maxChars"];
	        this.chunkChars = source["chunkChars"];
	        this.installTip = source["installTip"];
	    }
	}
	export class Status {
	    id: string;
	    name: string;
	    command: string;
	    args: string[];
	    maxChars: number;
	    chunkChars: number;
	    installTip: string;
	    path: string;
	    available: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.command = source["command"];
	        this.args = source["args"];
	        this.maxChars = source["maxChars"];
	        this.chunkChars = source["chunkChars"];
	        this.installTip = source["installTip"];
	        this.path = source["path"];
	        this.available = source["available"];
	    }
	}
	export class Template {
	    id: string;
	    name: string;
	    description: string;
	    body: string;
	    custom: boolean;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new Template(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.body = source["body"];
	        this.custom = source["custom"];
	        this.path = source["path"];
	    }
	}

}

export namespace config {
	
	export class HistoryItem {
	    title: string;
	    url: string;
	    path: string;
	    provider: string;
	    source: string;
	    date: string;
	    driveLink?: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.url = source["url"];
	        this.path = source["path"];
	        this.provider = source["provider"];
	        this.source = source["source"];
	        this.date = source["date"];
	        this.driveLink = source["driveLink"];
	    }
	}
	export class Settings {
	    outputDir: string;
	    language: string;
	    useSubtitles: boolean;
	    keepAudio: boolean;
	    includeTranscript: boolean;
	    whisperModel: string;
	    provider: string;
	    template: string;
	    providers: ai.Provider[];
	    toolPaths: Record<string, string>;
	    driveEnabled: boolean;
	    driveFolder: string;
	    driveFolderId: string;
	    driveClientId: string;
	    driveClientSecret: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.outputDir = source["outputDir"];
	        this.language = source["language"];
	        this.useSubtitles = source["useSubtitles"];
	        this.keepAudio = source["keepAudio"];
	        this.includeTranscript = source["includeTranscript"];
	        this.whisperModel = source["whisperModel"];
	        this.provider = source["provider"];
	        this.template = source["template"];
	        this.providers = this.convertValues(source["providers"], ai.Provider);
	        this.toolPaths = source["toolPaths"];
	        this.driveEnabled = source["driveEnabled"];
	        this.driveFolder = source["driveFolder"];
	        this.driveFolderId = source["driveFolderId"];
	        this.driveClientId = source["driveClientId"];
	        this.driveClientSecret = source["driveClientSecret"];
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

export namespace installer {
	
	export class Method {
	    kind: string;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new Method(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.detail = source["detail"];
	    }
	}

}

export namespace main {
	
	export class DriveStatus {
	    enabled: boolean;
	    configured: boolean;
	    builtinClient: boolean;
	    loggedIn: boolean;
	    email: string;
	    folder: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new DriveStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.configured = source["configured"];
	        this.builtinClient = source["builtinClient"];
	        this.loggedIn = source["loggedIn"];
	        this.email = source["email"];
	        this.folder = source["folder"];
	        this.error = source["error"];
	    }
	}
	export class ToolStatus {
	    name: string;
	    path: string;
	    found: boolean;
	    install: installer.Method;
	    managed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ToolStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.found = source["found"];
	        this.install = this.convertValues(source["install"], installer.Method);
	        this.managed = source["managed"];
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
	export class EnvReport {
	    os: string;
	    arch: string;
	    threads: number;
	    tools: ToolStatus[];
	    models: tools.ModelInfo[];
	    providers: ai.Status[];
	    outputDir: string;
	
	    static createFrom(source: any = {}) {
	        return new EnvReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.os = source["os"];
	        this.arch = source["arch"];
	        this.threads = source["threads"];
	        this.tools = this.convertValues(source["tools"], ToolStatus);
	        this.models = this.convertValues(source["models"], tools.ModelInfo);
	        this.providers = this.convertValues(source["providers"], ai.Status);
	        this.outputDir = source["outputDir"];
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

export namespace tools {
	
	export class ModelInfo {
	    name: string;
	    path: string;
	    installed: boolean;
	    sizeHint: string;
	
	    static createFrom(source: any = {}) {
	        return new ModelInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.installed = source["installed"];
	        this.sizeHint = source["sizeHint"];
	    }
	}

}

