export namespace core {
	
	export class APIChange {
	    module: string;
	    pkg: string;
	    name: string;
	    before: string;
	    after: string;
	
	    static createFrom(source: any = {}) {
	        return new APIChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.module = source["module"];
	        this.pkg = source["pkg"];
	        this.name = source["name"];
	        this.before = source["before"];
	        this.after = source["after"];
	    }
	}
	export class CILog {
	    step: string;
	    lines: string[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new CILog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.step = source["step"];
	        this.lines = source["lines"];
	        this.total = source["total"];
	    }
	}
	export class StackEntry {
	    id: string;
	    title: string;
	    branch: string;
	
	    static createFrom(source: any = {}) {
	        return new StackEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.branch = source["branch"];
	    }
	}
	export class EdgeView {
	    from: string;
	    to: string;
	    via?: string;
	    kind?: string;
	
	    static createFrom(source: any = {}) {
	        return new EdgeView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.via = source["via"];
	        this.kind = source["kind"];
	    }
	}
	export class PinView {
	    module: string;
	    upstream: string;
	    dir: string;
	    rev: string;
	    applied: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new PinView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.module = source["module"];
	        this.upstream = source["upstream"];
	        this.dir = source["dir"];
	        this.rev = source["rev"];
	        this.applied = source["applied"];
	        this.error = source["error"];
	    }
	}
	export class CheckLink {
	    name: string;
	    url: string;
	    rerunnable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CheckLink(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.url = source["url"];
	        this.rerunnable = source["rerunnable"];
	    }
	}
	export class PRView {
	    number: number;
	    url: string;
	    state: string;
	    draft: boolean;
	    review: string;
	    pass: number;
	    fail: number;
	    pending: number;
	    failing: string[];
	    failedChecks: CheckLink[];
	    mergeSha?: string;
	
	    static createFrom(source: any = {}) {
	        return new PRView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.number = source["number"];
	        this.url = source["url"];
	        this.state = source["state"];
	        this.draft = source["draft"];
	        this.review = source["review"];
	        this.pass = source["pass"];
	        this.fail = source["fail"];
	        this.pending = source["pending"];
	        this.failing = source["failing"];
	        this.failedChecks = this.convertValues(source["failedChecks"], CheckLink);
	        this.mergeSha = source["mergeSha"];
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
	export class LegView {
	    repo: string;
	    name: string;
	    dir: string;
	    lang: string;
	    branch: string;
	    current: string;
	    onBranch: boolean;
	    base: string;
	    baseRef: string;
	    level: number;
	    ahead: number;
	    behind: number;
	    dirty: number;
	    localError?: string;
	    pr?: PRView;
	    prError?: string;
	    pins?: PinView[];
	    blockers: string[];
	    conflicts?: string[];
	    parentPart?: string;
	
	    static createFrom(source: any = {}) {
	        return new LegView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.name = source["name"];
	        this.dir = source["dir"];
	        this.lang = source["lang"];
	        this.branch = source["branch"];
	        this.current = source["current"];
	        this.onBranch = source["onBranch"];
	        this.base = source["base"];
	        this.baseRef = source["baseRef"];
	        this.level = source["level"];
	        this.ahead = source["ahead"];
	        this.behind = source["behind"];
	        this.dirty = source["dirty"];
	        this.localError = source["localError"];
	        this.pr = this.convertValues(source["pr"], PRView);
	        this.prError = source["prError"];
	        this.pins = this.convertValues(source["pins"], PinView);
	        this.blockers = source["blockers"];
	        this.conflicts = source["conflicts"];
	        this.parentPart = source["parentPart"];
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
	export class ChangeView {
	    id: string;
	    title: string;
	    ticket: string;
	    branch: string;
	    titlePrefix: string;
	    body: string;
	    reviewers: string[];
	    legs: LegView[];
	    edges: EdgeView[];
	    graphError?: string;
	    blocked: number;
	    worktrees: boolean;
	    stack: StackEntry[];
	    remote: boolean;
	    // Go type: time
	    remoteAt: any;
	    // Go type: time
	    checkedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new ChangeView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.ticket = source["ticket"];
	        this.branch = source["branch"];
	        this.titlePrefix = source["titlePrefix"];
	        this.body = source["body"];
	        this.reviewers = source["reviewers"];
	        this.legs = this.convertValues(source["legs"], LegView);
	        this.edges = this.convertValues(source["edges"], EdgeView);
	        this.graphError = source["graphError"];
	        this.blocked = source["blocked"];
	        this.worktrees = source["worktrees"];
	        this.stack = this.convertValues(source["stack"], StackEntry);
	        this.remote = source["remote"];
	        this.remoteAt = this.convertValues(source["remoteAt"], null);
	        this.checkedAt = this.convertValues(source["checkedAt"], null);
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
	
	export class Conflict {
	    path: string;
	    commit: string;
	
	    static createFrom(source: any = {}) {
	        return new Conflict(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.commit = source["commit"];
	    }
	}
	
	export class FileDiff {
	    path: string;
	    added: number;
	    deleted: number;
	    patch: string;
	    binary: boolean;
	    tooLarge: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FileDiff(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.added = source["added"];
	        this.deleted = source["deleted"];
	        this.patch = source["patch"];
	        this.binary = source["binary"];
	        this.tooLarge = source["tooLarge"];
	    }
	}
	
	
	
	
	export class Use {
	    file: string;
	    line: number;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new Use(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.file = source["file"];
	        this.line = source["line"];
	        this.text = source["text"];
	    }
	}

}

export namespace gh {
	
	export class Comment {
	    author: string;
	    body: string;
	    url: string;
	    // Go type: time
	    at: any;
	    diffHunk: string;
	
	    static createFrom(source: any = {}) {
	        return new Comment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.author = source["author"];
	        this.body = source["body"];
	        this.url = source["url"];
	        this.at = this.convertValues(source["at"], null);
	        this.diffHunk = source["diffHunk"];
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
	export class Reviewer {
	    login: string;
	    name: string;
	    team: boolean;
	    recent: number;
	
	    static createFrom(source: any = {}) {
	        return new Reviewer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.login = source["login"];
	        this.name = source["name"];
	        this.team = source["team"];
	        this.recent = source["recent"];
	    }
	}
	export class Thread {
	    id: string;
	    path: string;
	    line: number;
	    outdated: boolean;
	    resolved: boolean;
	    canReply: boolean;
	    canResolve: boolean;
	    comments: Comment[];
	
	    static createFrom(source: any = {}) {
	        return new Thread(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.line = source["line"];
	        this.outdated = source["outdated"];
	        this.resolved = source["resolved"];
	        this.canReply = source["canReply"];
	        this.canResolve = source["canResolve"];
	        this.comments = this.convertValues(source["comments"], Comment);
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
	
	export class Account {
	    login: string;
	    name: string;
	    avatarUrl: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new Account(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.login = source["login"];
	        this.name = source["name"];
	        this.avatarUrl = source["avatarUrl"];
	        this.error = source["error"];
	    }
	}
	export class AlsoBuild {
	    when: string;
	    build: string;
	
	    static createFrom(source: any = {}) {
	        return new AlsoBuild(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.when = source["when"];
	        this.build = source["build"];
	    }
	}
	export class AppIcon {
	    id: string;
	    name: string;
	    svg: string;
	
	    static createFrom(source: any = {}) {
	        return new AppIcon(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.svg = source["svg"];
	    }
	}
	export class Attachment {
	    name: string;
	    data: string;
	
	    static createFrom(source: any = {}) {
	        return new Attachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.data = source["data"];
	    }
	}
	export class BranchInfo {
	    name: string;
	    local: boolean;
	    remote: boolean;
	    ahead: number;
	    current: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BranchInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.local = source["local"];
	        this.remote = source["remote"];
	        this.ahead = source["ahead"];
	        this.current = source["current"];
	    }
	}
	export class Busy {
	    change: string;
	    what: string;
	
	    static createFrom(source: any = {}) {
	        return new Busy(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.change = source["change"];
	        this.what = source["what"];
	    }
	}
	export class ChangeSummary {
	    id: string;
	    checkedOut: boolean;
	    worktrees: boolean;
	    title: string;
	    stackTitle: string;
	    legs: number;
	    blocked: number;
	    failing: number;
	    remote: boolean;
	    merged: boolean;
	    parent: string;
	    part: number;
	    headline: string;
	    tone: string;
	    // Go type: time
	    created: any;
	
	    static createFrom(source: any = {}) {
	        return new ChangeSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.checkedOut = source["checkedOut"];
	        this.worktrees = source["worktrees"];
	        this.title = source["title"];
	        this.stackTitle = source["stackTitle"];
	        this.legs = source["legs"];
	        this.blocked = source["blocked"];
	        this.failing = source["failing"];
	        this.remote = source["remote"];
	        this.merged = source["merged"];
	        this.parent = source["parent"];
	        this.part = source["part"];
	        this.headline = source["headline"];
	        this.tone = source["tone"];
	        this.created = this.convertValues(source["created"], null);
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
	export class CheckEvent {
	    change: string;
	    leg: string;
	    name: string;
	    state: string;
	    ms: number;
	    output: string;
	
	    static createFrom(source: any = {}) {
	        return new CheckEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.change = source["change"];
	        this.leg = source["leg"];
	        this.name = source["name"];
	        this.state = source["state"];
	        this.ms = source["ms"];
	        this.output = source["output"];
	    }
	}
	export class CleanItem {
	    id: string;
	    title: string;
	    ready: boolean;
	    reason: string;
	    switches: string[];
	    worktrees: string[];
	    branches: string[];
	    kept: string[];
	    files: string[];
	    dir: string;
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new CleanItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.ready = source["ready"];
	        this.reason = source["reason"];
	        this.switches = source["switches"];
	        this.worktrees = source["worktrees"];
	        this.branches = source["branches"];
	        this.kept = source["kept"];
	        this.files = source["files"];
	        this.dir = source["dir"];
	        this.warnings = source["warnings"];
	    }
	}
	export class CleanResult {
	    id: string;
	    ok: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new CleanResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.ok = source["ok"];
	        this.message = source["message"];
	    }
	}
	export class DeviceCode {
	    userCode: string;
	    verificationUri: string;
	    deviceCode: string;
	    interval: number;
	    expiresIn: number;
	
	    static createFrom(source: any = {}) {
	        return new DeviceCode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.userCode = source["userCode"];
	        this.verificationUri = source["verificationUri"];
	        this.deviceCode = source["deviceCode"];
	        this.interval = source["interval"];
	        this.expiresIn = source["expiresIn"];
	    }
	}
	export class EditorApp {
	    id: string;
	    name: string;
	    path: string;
	    installed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EditorApp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.installed = source["installed"];
	    }
	}
	export class HistoryEntry {
	    // Go type: time
	    at: any;
	    text: string;
	    tone: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = this.convertValues(source["at"], null);
	        this.text = source["text"];
	        this.tone = source["tone"];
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
	export class ImpactConsumer {
	    repo: string;
	    dir: string;
	    uses: core.Use[];
	    inChange: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ImpactConsumer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.dir = source["dir"];
	        this.uses = this.convertValues(source["uses"], core.Use);
	        this.inChange = source["inChange"];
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
	export class InboxItem {
	    repo: string;
	    number: number;
	    title: string;
	    url: string;
	    author: string;
	    draft: boolean;
	    // Go type: time
	    updatedAt: any;
	    changeId: string;
	
	    static createFrom(source: any = {}) {
	        return new InboxItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.number = source["number"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.author = source["author"];
	        this.draft = source["draft"];
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	        this.changeId = source["changeId"];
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
	export class Inbox {
	    review: InboxItem[];
	    mine: InboxItem[];
	    reviewError: string;
	    mineError: string;
	    blocked: string[];
	    // Go type: time
	    fetchedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Inbox(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.review = this.convertValues(source["review"], InboxItem);
	        this.mine = this.convertValues(source["mine"], InboxItem);
	        this.reviewError = source["reviewError"];
	        this.mineError = source["mineError"];
	        this.blocked = source["blocked"];
	        this.fetchedAt = this.convertValues(source["fetchedAt"], null);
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
	
	export class JiraAccount {
	    email: string;
	    hasToken: boolean;
	
	    static createFrom(source: any = {}) {
	        return new JiraAccount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.email = source["email"];
	        this.hasToken = source["hasToken"];
	    }
	}
	export class JiraSettings {
	    email: string;
	    site: string;
	    onPRs: string;
	    onMerged: string;
	
	    static createFrom(source: any = {}) {
	        return new JiraSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.email = source["email"];
	        this.site = source["site"];
	        this.onPRs = source["onPRs"];
	        this.onMerged = source["onMerged"];
	    }
	}
	export class JiraTicket {
	    key: string;
	    url: string;
	    summary: string;
	    type: string;
	    status: string;
	    priority: string;
	    assignee: string;
	    reporter: string;
	    updated: string;
	    description: string;
	    error: string;
	    noAccess: boolean;
	
	    static createFrom(source: any = {}) {
	        return new JiraTicket(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.url = source["url"];
	        this.summary = source["summary"];
	        this.type = source["type"];
	        this.status = source["status"];
	        this.priority = source["priority"];
	        this.assignee = source["assignee"];
	        this.reporter = source["reporter"];
	        this.updated = source["updated"];
	        this.description = source["description"];
	        this.error = source["error"];
	        this.noAccess = source["noAccess"];
	    }
	}
	export class LegDiff {
	    leg: string;
	    level: number;
	    files: core.FileDiff[];
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new LegDiff(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leg = source["leg"];
	        this.level = source["level"];
	        this.files = this.convertValues(source["files"], core.FileDiff);
	        this.error = source["error"];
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
	export class LegImpact {
	    leg: string;
	    changes: core.APIChange[];
	    checked: number;
	    consumers: ImpactConsumer[];
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new LegImpact(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leg = source["leg"];
	        this.changes = this.convertValues(source["changes"], core.APIChange);
	        this.checked = source["checked"];
	        this.consumers = this.convertValues(source["consumers"], ImpactConsumer);
	        this.error = source["error"];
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
	export class LegResult {
	    leg: string;
	    ok: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new LegResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leg = source["leg"];
	        this.ok = source["ok"];
	        this.message = source["message"];
	    }
	}
	export class LegThreads {
	    leg: string;
	    pr: number;
	    url: string;
	    title: string;
	    threads: gh.Thread[];
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new LegThreads(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leg = source["leg"];
	        this.pr = source["pr"];
	        this.url = source["url"];
	        this.title = source["title"];
	        this.threads = this.convertValues(source["threads"], gh.Thread);
	        this.error = source["error"];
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
	export class NotifyStatus {
	    available: boolean;
	    allowed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NotifyStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.allowed = source["allowed"];
	    }
	}
	export class PRDraft {
	    title: string;
	    body: string;
	    reviewers: string;
	
	    static createFrom(source: any = {}) {
	        return new PRDraft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.body = source["body"];
	        this.reviewers = source["reviewers"];
	    }
	}
	export class PlanItem {
	    repo: string;
	    name: string;
	    level: number;
	    action: string;
	    ready: boolean;
	    note: string;
	    error: string;
	    dirty: number;
	    url: string;
	
	    static createFrom(source: any = {}) {
	        return new PlanItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.name = source["name"];
	        this.level = source["level"];
	        this.action = source["action"];
	        this.ready = source["ready"];
	        this.note = source["note"];
	        this.error = source["error"];
	        this.dirty = source["dirty"];
	        this.url = source["url"];
	    }
	}
	export class PRPreview {
	    title: string;
	    items: PlanItem[];
	
	    static createFrom(source: any = {}) {
	        return new PRPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.items = this.convertValues(source["items"], PlanItem);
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
	export class PRRequest {
	    title: string;
	    body: string;
	    reviewers: string[];
	    draft: boolean;
	    ready: boolean;
	    forceWithLease: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PRRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.body = source["body"];
	        this.reviewers = source["reviewers"];
	        this.draft = source["draft"];
	        this.ready = source["ready"];
	        this.forceWithLease = source["forceWithLease"];
	    }
	}
	export class PinItem {
	    leg: string;
	    module: string;
	    rev: string;
	    status: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new PinItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leg = source["leg"];
	        this.module = source["module"];
	        this.rev = source["rev"];
	        this.status = source["status"];
	        this.message = source["message"];
	    }
	}
	
	export class TestPR {
	    repo: string;
	    branch: string;
	    number: number;
	    url: string;
	    draft: boolean;
	    author: string;
	    updated: string;
	    pass: number;
	    fail: number;
	    pending: number;
	    merged: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TestPR(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.branch = source["branch"];
	        this.number = source["number"];
	        this.url = source["url"];
	        this.draft = source["draft"];
	        this.author = source["author"];
	        this.updated = source["updated"];
	        this.pass = source["pass"];
	        this.fail = source["fail"];
	        this.pending = source["pending"];
	        this.merged = source["merged"];
	    }
	}
	export class PlanRepo {
	    name: string;
	    branch: string;
	    cloned: boolean;
	    current: string;
	    dirty: number;
	    pr?: TestPR;
	    testing: string;
	
	    static createFrom(source: any = {}) {
	        return new PlanRepo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.branch = source["branch"];
	        this.cloned = source["cloned"];
	        this.current = source["current"];
	        this.dirty = source["dirty"];
	        this.pr = this.convertValues(source["pr"], TestPR);
	        this.testing = source["testing"];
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
	export class QueueItem {
	    key: string;
	    url: string;
	    summary: string;
	    status: string;
	    type: string;
	    priority: string;
	    assignee: string;
	    updated: string;
	    statusSince: string;
	    prs: TestPR[];
	    prsLoaded: boolean;
	
	    static createFrom(source: any = {}) {
	        return new QueueItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.url = source["url"];
	        this.summary = source["summary"];
	        this.status = source["status"];
	        this.type = source["type"];
	        this.priority = source["priority"];
	        this.assignee = source["assignee"];
	        this.updated = source["updated"];
	        this.statusSince = source["statusSince"];
	        this.prs = this.convertValues(source["prs"], TestPR);
	        this.prsLoaded = source["prsLoaded"];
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
	export class RaiseRequest {
	    threadId: string;
	    path: string;
	    line: number;
	    author: string;
	    body: string;
	    url: string;
	
	    static createFrom(source: any = {}) {
	        return new RaiseRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.threadId = source["threadId"];
	        this.path = source["path"];
	        this.line = source["line"];
	        this.author = source["author"];
	        this.body = source["body"];
	        this.url = source["url"];
	    }
	}
	export class RepoChanges {
	    repo: string;
	    commits: testrun.Commit[];
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new RepoChanges(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.commits = this.convertValues(source["commits"], testrun.Commit);
	        this.error = source["error"];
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
	export class RepoInfo {
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new RepoInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}
	export class RootInfo {
	    path: string;
	    repos: number;
	    blocked: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RootInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.repos = source["repos"];
	        this.blocked = source["blocked"];
	    }
	}
	export class TesterSettings {
	    statuses: string[];
	    cloneMissing: boolean;
	    alsoBuild: AlsoBuild[];
	
	    static createFrom(source: any = {}) {
	        return new TesterSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.statuses = source["statuses"];
	        this.cloneMissing = source["cloneMissing"];
	        this.alsoBuild = this.convertValues(source["alsoBuild"], AlsoBuild);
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
	export class Settings {
	    theme: string;
	    appIcon: string;
	    keys: Record<string, string>;
	    editors: Record<string, string>;
	    mergeMethod: string;
	    draftPRs: boolean;
	    triage: triage.Config;
	    jira: JiraSettings;
	    mode: string;
	    tester: TesterSettings;
	    roots: string[];
	    notify: Record<string, boolean>;
	    setupSeen: boolean;
	    autoUpdate: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.theme = source["theme"];
	        this.appIcon = source["appIcon"];
	        this.keys = source["keys"];
	        this.editors = source["editors"];
	        this.mergeMethod = source["mergeMethod"];
	        this.draftPRs = source["draftPRs"];
	        this.triage = this.convertValues(source["triage"], triage.Config);
	        this.jira = this.convertValues(source["jira"], JiraSettings);
	        this.mode = source["mode"];
	        this.tester = this.convertValues(source["tester"], TesterSettings);
	        this.roots = source["roots"];
	        this.notify = source["notify"];
	        this.setupSeen = source["setupSeen"];
	        this.autoUpdate = source["autoUpdate"];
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
	export class SetupItem {
	    id: string;
	    title: string;
	    detail: string;
	    ok: boolean;
	    required: boolean;
	    fix?: string;
	
	    static createFrom(source: any = {}) {
	        return new SetupItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.detail = source["detail"];
	        this.ok = source["ok"];
	        this.required = source["required"];
	        this.fix = source["fix"];
	    }
	}
	export class ShareRepo {
	    name: string;
	    branch: string;
	    pr?: number;
	    url?: string;
	
	    static createFrom(source: any = {}) {
	        return new ShareRepo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.branch = source["branch"];
	        this.pr = source["pr"];
	        this.url = source["url"];
	    }
	}
	export class Share {
	    v: number;
	    id: string;
	    title?: string;
	    ticket?: string;
	    from?: string;
	    note?: string;
	    repos: ShareRepo[];
	
	    static createFrom(source: any = {}) {
	        return new Share(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.v = source["v"];
	        this.id = source["id"];
	        this.title = source["title"];
	        this.ticket = source["ticket"];
	        this.from = source["from"];
	        this.note = source["note"];
	        this.repos = this.convertValues(source["repos"], ShareRepo);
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
	export class ShareLinks {
	    web: string;
	    app: string;
	
	    static createFrom(source: any = {}) {
	        return new ShareLinks(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.web = source["web"];
	        this.app = source["app"];
	    }
	}
	
	export class SharedChange {
	    key: string;
	    share: Share;
	
	    static createFrom(source: any = {}) {
	        return new SharedChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.share = this.convertValues(source["share"], Share);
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
	export class StartItem {
	    repo: string;
	    ok: boolean;
	    existing: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new StartItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.ok = source["ok"];
	        this.existing = source["existing"];
	        this.message = source["message"];
	    }
	}
	export class StartRepo {
	    name: string;
	    branch: string;
	
	    static createFrom(source: any = {}) {
	        return new StartRepo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.branch = source["branch"];
	    }
	}
	export class StartRequest {
	    id: string;
	    title: string;
	    repos: string[];
	    worktrees: boolean;
	    ticket: string;
	    parent: string;
	    branches: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new StartRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.repos = source["repos"];
	        this.worktrees = source["worktrees"];
	        this.ticket = source["ticket"];
	        this.parent = source["parent"];
	        this.branches = source["branches"];
	    }
	}
	export class SyncPreview {
	    leg: string;
	    commands: string[];
	    skip: string;
	    conflicts: core.Conflict[];
	
	    static createFrom(source: any = {}) {
	        return new SyncPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leg = source["leg"];
	        this.commands = source["commands"];
	        this.skip = source["skip"];
	        this.conflicts = this.convertValues(source["conflicts"], core.Conflict);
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
	export class TestFinish {
	    steps: testrun.Step[];
	    done: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TestFinish(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steps = this.convertValues(source["steps"], testrun.Step);
	        this.done = source["done"];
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
	
	export class TestStartRequest {
	    key: string;
	    title: string;
	    url: string;
	    repos: StartRepo[];
	    setAside: boolean;
	    checks: testrun.Check[];
	
	    static createFrom(source: any = {}) {
	        return new TestStartRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.repos = this.convertValues(source["repos"], StartRepo);
	        this.setAside = source["setAside"];
	        this.checks = this.convertValues(source["checks"], testrun.Check);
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
	export class TesterPlan {
	    ticket: JiraTicket;
	    repos: PlanRepo[];
	    cloneRoot: string;
	    error: string;
	    checklist: testrun.Check[];
	    last?: testrun.Record;
	    changes: RepoChanges[];
	    share?: Share;
	
	    static createFrom(source: any = {}) {
	        return new TesterPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ticket = this.convertValues(source["ticket"], JiraTicket);
	        this.repos = this.convertValues(source["repos"], PlanRepo);
	        this.cloneRoot = source["cloneRoot"];
	        this.error = source["error"];
	        this.checklist = this.convertValues(source["checklist"], testrun.Check);
	        this.last = this.convertValues(source["last"], testrun.Record);
	        this.changes = this.convertValues(source["changes"], RepoChanges);
	        this.share = this.convertValues(source["share"], Share);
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
	export class TesterQueue {
	    items: QueueItem[];
	    statuses: string[];
	    setup: string;
	    error: string;
	    at: string;
	    loading: boolean;
	    prError: string;
	
	    static createFrom(source: any = {}) {
	        return new TesterQueue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], QueueItem);
	        this.statuses = source["statuses"];
	        this.setup = source["setup"];
	        this.error = source["error"];
	        this.at = source["at"];
	        this.loading = source["loading"];
	        this.prError = source["prError"];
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
	
	export class TrainLeg {
	    repo: string;
	    name: string;
	    level: number;
	    pr: number;
	    url: string;
	    merged: boolean;
	    problems: string[];
	
	    static createFrom(source: any = {}) {
	        return new TrainLeg(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.name = source["name"];
	        this.level = source["level"];
	        this.pr = source["pr"];
	        this.url = source["url"];
	        this.merged = source["merged"];
	        this.problems = source["problems"];
	    }
	}
	export class TrainPlan {
	    legs: TrainLeg[];
	    toMerge: number;
	    blocked: number;
	    running: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TrainPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.legs = this.convertValues(source["legs"], TrainLeg);
	        this.toMerge = source["toMerge"];
	        this.blocked = source["blocked"];
	        this.running = source["running"];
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
	export class Unpushed {
	    leg: string;
	    noBranch: boolean;
	    commits: number;
	    dirty: number;
	
	    static createFrom(source: any = {}) {
	        return new Unpushed(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.leg = source["leg"];
	        this.noBranch = source["noBranch"];
	        this.commits = source["commits"];
	        this.dirty = source["dirty"];
	    }
	}
	export class Update {
	    version: string;
	    url: string;
	    newer: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Update(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.url = source["url"];
	        this.newer = source["newer"];
	    }
	}
	export class VerdictOption {
	    id: string;
	    name: string;
	    to: string;
	    outcome: string;
	
	    static createFrom(source: any = {}) {
	        return new VerdictOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.to = source["to"];
	        this.outcome = source["outcome"];
	    }
	}
	export class VerdictRequest {
	    key: string;
	    id: string;
	    note: string;
	    withChecks: boolean;
	    files: Attachment[];
	
	    static createFrom(source: any = {}) {
	        return new VerdictRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.id = source["id"];
	        this.note = source["note"];
	        this.withChecks = source["withChecks"];
	        this.files = this.convertValues(source["files"], Attachment);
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
	export class VerdictResult {
	    message: string;
	    problems: string[];
	
	    static createFrom(source: any = {}) {
	        return new VerdictResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.message = source["message"];
	        this.problems = source["problems"];
	    }
	}

}

export namespace testrun {
	
	export class BuildTarget {
	    repo: string;
	    dir: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new BuildTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.dir = source["dir"];
	        this.name = source["name"];
	    }
	}
	export class Check {
	    group?: string;
	    text: string;
	    done: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Check(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.group = source["group"];
	        this.text = source["text"];
	        this.done = source["done"];
	    }
	}
	export class Commit {
	    sha: string;
	    subject: string;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new Commit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sha = source["sha"];
	        this.subject = source["subject"];
	        this.at = this.convertValues(source["at"], null);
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
	export class Tested {
	    name: string;
	    branch: string;
	    sha: string;
	
	    static createFrom(source: any = {}) {
	        return new Tested(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.branch = source["branch"];
	        this.sha = source["sha"];
	    }
	}
	export class Record {
	    key: string;
	    title: string;
	    url: string;
	    result: string;
	    verdict?: string;
	    to?: string;
	    note?: string;
	    // Go type: time
	    started: any;
	    // Go type: time
	    at: any;
	    checks?: number;
	    checked?: number;
	    repos?: Tested[];
	
	    static createFrom(source: any = {}) {
	        return new Record(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.result = source["result"];
	        this.verdict = source["verdict"];
	        this.to = source["to"];
	        this.note = source["note"];
	        this.started = this.convertValues(source["started"], null);
	        this.at = this.convertValues(source["at"], null);
	        this.checks = source["checks"];
	        this.checked = source["checked"];
	        this.repos = this.convertValues(source["repos"], Tested);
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
	export class Repo {
	    name: string;
	    dir: string;
	    branch?: string;
	    stash?: string;
	    earlier?: string;
	    left?: string;
	    from?: string;
	    tested?: string;
	    workspaces?: string[];
	    goClean?: string[];
	
	    static createFrom(source: any = {}) {
	        return new Repo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.dir = source["dir"];
	        this.branch = source["branch"];
	        this.stash = source["stash"];
	        this.earlier = source["earlier"];
	        this.left = source["left"];
	        this.from = source["from"];
	        this.tested = source["tested"];
	        this.workspaces = source["workspaces"];
	        this.goClean = source["goClean"];
	    }
	}
	export class RepoStatus {
	    name: string;
	    branch: string;
	    onBranch: boolean;
	    current: string;
	    behind: number;
	    new: string[];
	    dirty: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new RepoStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.branch = source["branch"];
	        this.onBranch = source["onBranch"];
	        this.current = source["current"];
	        this.behind = source["behind"];
	        this.new = source["new"];
	        this.dirty = source["dirty"];
	        this.error = source["error"];
	    }
	}
	export class Verdict {
	    name: string;
	    to: string;
	    outcome: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new Verdict(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.to = source["to"];
	        this.outcome = source["outcome"];
	        this.note = source["note"];
	    }
	}
	export class Session {
	    key: string;
	    title: string;
	    url: string;
	    // Go type: time
	    started: any;
	    repos: Repo[];
	    verdict?: Verdict;
	    checks?: Check[];
	    done?: Tested[];
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.started = this.convertValues(source["started"], null);
	        this.repos = this.convertValues(source["repos"], Repo);
	        this.verdict = this.convertValues(source["verdict"], Verdict);
	        this.checks = this.convertValues(source["checks"], Check);
	        this.done = this.convertValues(source["done"], Tested);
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
	export class State {
	    sessions: Session[];
	    current?: Session;
	    history: Record[];
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessions = this.convertValues(source["sessions"], Session);
	        this.current = this.convertValues(source["current"], Session);
	        this.history = this.convertValues(source["history"], Record);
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
	export class Step {
	    repo: string;
	    done: boolean;
	    ok: boolean;
	    message: string;
	    sha: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new Step(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.done = source["done"];
	        this.ok = source["ok"];
	        this.message = source["message"];
	        this.sha = source["sha"];
	        this.reason = source["reason"];
	    }
	}
	

}

export namespace triage {
	
	export class Config {
	    enabled: boolean;
	    url: string;
	    model: string;
	    minConfidence: number;
	    retries: number;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.url = source["url"];
	        this.model = source["model"];
	        this.minConfidence = source["minConfidence"];
	        this.retries = source["retries"];
	    }
	}

}

