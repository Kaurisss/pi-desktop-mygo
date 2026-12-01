import * as crypto from "node:crypto";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import type { ThinkingLevel } from "@earendil-works/pi-agent-core";
import type { AuthEvent, AuthInteraction, AuthPrompt, ImageContent, Model } from "@earendil-works/pi-ai";
import {
	type AgentSession,
	type AgentSessionEvent,
	createAgentSession,
	DefaultResourceLoader,
	detectSupportedImageMimeTypeFromFile,
	type ExtensionUIDialogOptions,
	type ExtensionUIContext,
	getAgentDir,
	ModelRuntime,
	SessionManager,
	SettingsManager,
} from "@earendil-works/pi-coding-agent";
import {
	type AttachmentInfo,
	type BridgeEvent,
	type CommandInfo,
	type ExtensionUIRequestPayload,
	MIN_CLIENT_PROTOCOL,
	type ModelInfo,
	type PiConfig,
	type PiResources,
	PROTOCOL_VERSION,
	type ProviderAuthInfo,
	type QueuedPromptInfo,
	type SessionDetail,
	type SessionState,
	type SessionSummary,
	type StatisticsInfo,
	type StatusEntry,
	type UsageInfo,
	type WidgetEntry,
} from "./protocol.js";
import {
	branchEntriesToDetail,
	extractUserText,
	extractToolText,
	formatModelKey,
	normalizeToolArgs,
	parseModelKey,
	sessionInfoToSummary,
} from "./session-convert.js";

interface DesktopMeta {
	pinned: Record<string, boolean>;
}

interface PendingUIResponse {
	clientKey: string;
	sessionId: string;
	resolve: (response: { value?: string; confirmed?: boolean; cancelled?: boolean }) => void;
	reject: (err: Error) => void;
}

interface SessionSlot {
	clientKey: string;
	workspace: string;
	ephemeral: boolean;
	seededLeafId: string;
	ephemeralTurns: number;
	session: AgentSession;
	resourceLoader: DefaultResourceLoader;
	unsubscribe: () => void;
	runId: string;
	userItemId?: string;
	runStartedAt: number;
	turnStartedAt: number;
	firstTokenAt: number;
	rounds: number;
	seq: number;
	aborted: boolean;
	statuses: Map<string, string>;
	widgets: Map<string, { lines: string[]; placement?: string }>;
}

interface AttachmentRecord {
	info: AttachmentInfo;
	filePath: string;
}

const MAX_ACTIVE_SLOTS = 8;
const MAX_ATTACHMENTS = 10;
const MAX_ATTACHMENT_BYTES = 24_000_000;
const ATTACHMENT_LIMIT_MESSAGE = "最多 10 个附件，总大小不能超过 24 MB";

const BUILTIN_COMMANDS: CommandInfo[] = [
	{ name: "tree", usage: "/tree", summary: "浏览会话树", source: "builtin" },
	{ name: "settings", usage: "/settings", summary: "打开设置", source: "builtin" },
	{ name: "new", usage: "/new", summary: "新建会话", source: "builtin" },
	{ name: "compact", usage: "/compact [说明]", summary: "压缩当前上下文", source: "builtin" },
	{ name: "model", usage: "/model [provider/id]", summary: "切换当前模型", source: "builtin" },
	{ name: "thinking", usage: "/thinking <level>", summary: "调整思考强度", source: "builtin" },
	{ name: "steer", usage: "/steer <消息>", summary: "运行中插入引导消息（立即纠偏）", source: "builtin" },
	{ name: "follow", usage: "/follow <消息>", summary: "排队后续消息（回合结束后发送）", source: "builtin" },
	{ name: "queue", usage: "/queue [clear]", summary: "查看或清空消息队列", source: "builtin" },
	{ name: "name", usage: "/name <标题>", summary: "重命名当前会话", source: "builtin" },
	{ name: "reload", usage: "/reload", summary: "重新加载扩展、技能和提示模板", source: "builtin" },
	{ name: "sessions", usage: "/sessions", summary: "搜索并切换历史会话", source: "builtin" },
	{ name: "cls", usage: "/cls", summary: "清空当前视图", source: "builtin" },
	{ name: "help", usage: "/help", summary: "查看可用命令", source: "builtin" },
];

export class PiRouter {
	private readonly agentDir: string;
	private readonly metaPath: string;
	private readonly emitEvent: (event: BridgeEvent) => void;
	private modelRuntime!: ModelRuntime;
	private globalSettings!: SettingsManager;
	private slots = new Map<string, SessionSlot>();
	private slotLocks = new Map<string, Promise<void>>();
	private slotCloseEpoch = new Map<string, number>();
	private closedEphemeralKeys = new Set<string>();
	private routerDisposed = false;
	private sessionIdToSlotKey = new Map<string, string>();
	private sessionFilesById = new Map<string, string>();
	private slotLru: string[] = [];
	private pendingUI = new Map<string, PendingUIResponse>();
	private activeAuthAbort = new Map<string, AbortController>();
	private attachments = new Map<string, AttachmentRecord>();
	private attachmentsDir: string | null = null;
	private meta: DesktopMeta = { pinned: {} };
	private runSeq = 0;
	private sessionWatcher: fs.FSWatcher | null = null;
	private sessionWatchTimer: ReturnType<typeof setTimeout> | null = null;

	constructor(emitEvent: (event: BridgeEvent) => void) {
		this.agentDir = getAgentDir();
		this.metaPath = path.join(this.agentDir, "desktop-meta.json");
		this.emitEvent = emitEvent;
	}

	async init(): Promise<void> {
		this.loadMeta();
		this.globalSettings = SettingsManager.create(process.cwd(), this.agentDir);
		this.modelRuntime = await ModelRuntime.create({
			allowModelNetwork: false,
		});
		this.startSessionWatcher();
	}

	private startSessionWatcher(): void {
		const sessionsDir = path.join(this.agentDir, "sessions");
		try {
			fs.mkdirSync(sessionsDir, { recursive: true });
			this.sessionWatcher = fs.watch(sessionsDir, { recursive: true }, () => {
				if (this.sessionWatchTimer) clearTimeout(this.sessionWatchTimer);
				this.sessionWatchTimer = setTimeout(() => {
					this.sessionWatchTimer = null;
					this.emitEvent({ event: "sessions_changed" });
				}, 300);
			});
			this.sessionWatcher.on("error", () => {});
		} catch {
			// Recursive fs.watch may not be available on all platforms; OnFocus refresh covers fallback.
		}
	}

	async dispose(): Promise<void> {
		this.routerDisposed = true;
		if (this.sessionWatchTimer) {
			clearTimeout(this.sessionWatchTimer);
			this.sessionWatchTimer = null;
		}
		if (this.sessionWatcher) {
			this.sessionWatcher.close();
			this.sessionWatcher = null;
		}
		for (const ctrl of this.activeAuthAbort.values()) {
			ctrl.abort();
		}
		this.activeAuthAbort.clear();
		for (const pending of this.pendingUI.values()) {
			pending.resolve({ cancelled: true });
		}
		this.pendingUI.clear();
		for (const slot of this.slots.values()) {
			slot.unsubscribe();
			slot.session.dispose();
		}
		this.slots.clear();
		this.attachments.clear();
		if (this.attachmentsDir) {
			try {
				fs.rmSync(this.attachmentsDir, { recursive: true, force: true });
			} catch {
				// Best-effort cleanup of temp managed attachments directory.
			}
			this.attachmentsDir = null;
		}
		if (this.modelRuntime) {
			await this.modelRuntime.settleCredentialWrites().catch(() => {});
		}
	}

	async handle(method: string, rawParams?: Record<string, unknown>): Promise<unknown> {
		const params = rawParams ?? {};
		const clientKey = asString(params.clientKey) || "default";
		const workspace = this.resolveWorkspace(asString(params.workspace));
		const sessionId = asString(params.sessionId);
		const parentRef =
			asString(params.parentClientKey) || asString(params.parentSessionId)
				? {
						clientKey: asString(params.parentClientKey),
						sessionId: asString(params.parentSessionId),
					}
				: undefined;

		switch (method) {
			case "initialize":
				return this.cmdInitialize(clientKey, workspace, sessionId);
			case "listSessions":
				return this.listSessions();
			case "selectSession":
				return this.cmdSelectSession(clientKey, workspace, sessionId);
			case "getSession":
				return this.cmdGetSession(clientKey, workspace, sessionId);
			case "resetSession":
				return this.cmdResetSession(clientKey, workspace, Boolean(params.ephemeral), parentRef);
			case "closeSlot":
				this.closeSlot(clientKey);
				return { ok: true };
			case "renameSession":
				return this.cmdRenameSession(asString(params.sessionId) || sessionId, asString(params.title));
			case "deleteSession":
				return this.cmdDeleteSession(asString(params.sessionId) || sessionId);
			case "pinSession":
				return this.cmdPinSession(asString(params.sessionId) || sessionId, Boolean(params.pinned));
			case "forkSession":
				return this.cmdForkSession(clientKey, workspace, sessionId, asString(params.entryId));
			case "getSessionTree": {
				const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined, false, parentRef);
				const sm = slot.session.sessionManager;
				type TreeNode = ReturnType<typeof sm.getTree>[number];
				const nodes: { id: string; depth: number; role: string; label: string; active: boolean }[] = [];
				const hidden = new Set(["usage", "label", "context_edit", "custom", "model_change", "thinking_level_change", "session_info"]);
				const activePath = new Set(sm.getBranch().map((entry) => entry.id));
				let leafId = sm.getLeafId() ?? "";
				const visibleChildren = (branch: TreeNode[]): TreeNode[] => {
					const visible: TreeNode[] = [];
					const pending = branch.slice().reverse();
					while (pending.length > 0) {
						const node = pending.pop()!;
						if (hidden.has(node.entry.type)) {
							for (let i = node.children.length - 1; i >= 0; i--) pending.push(node.children[i]!);
						} else {
							visible.push(node);
						}
					}
					return visible;
				};
				const pending: { node: TreeNode; depth: number; indent: boolean }[] = [];
				const pushBranch = (branch: TreeNode[], depth: number, indent: boolean) => {
					branch.sort((a, b) => Number(activePath.has(b.entry.id)) - Number(activePath.has(a.entry.id)));
					for (let i = branch.length - 1; i >= 0; i--) {
						pending.push({ node: branch[i]!, depth, indent: indent && i === 0 });
					}
				};
				pushBranch(visibleChildren(sm.getTree()), 0, false);
				while (pending.length > 0) {
					const { node, depth, indent } = pending.pop()!;
					const entry = node.entry;
					const children = visibleChildren(node.children);
					const message = entry.type === "message" ? entry.message : undefined;
					const role = message?.role ?? entry.type;
					const text = (message && "content" in message ? extractUserText(message.content) : "").trim().split(/\r?\n/, 1)[0];
					const active = activePath.has(entry.id);
					if (message?.role === "assistant" && !active && !text && message.stopReason !== "aborted" && !message.errorMessage) {
						pushBranch(children, depth, indent);
						continue;
					}
					if (active) leafId = entry.id;
					nodes.push({ id: entry.id, depth, role, label: (node.label || text).slice(0, 180), active });
					const fork = children.length > 1;
					pushBranch(children, depth + (fork || indent ? 1 : 0), fork);
				}
				return { nodes, leafId };
			}
			case "switchTree":
			case "navigateTree":
				return this.cmdNavigateTree(
					clientKey,
					workspace,
					sessionId,
					asString(params.entryId),
					Boolean(params.summarize),
					method === "navigateTree",
					parentRef,
				);
			case "getState":
				return this.cmdGetState(clientKey, workspace, sessionId, parentRef);
			case "listModels":
				return this.listModels();
			case "setModel":
				return this.cmdSetModel(clientKey, workspace, sessionId, asString(params.model), Boolean(params.persist), parentRef);
			case "setThinkingLevel":
				return this.cmdSetThinkingLevel(clientKey, workspace, sessionId, asString(params.level), Boolean(params.persist), parentRef);
			case "setAutoCompaction":
				return this.cmdSetAutoCompaction(clientKey, workspace, sessionId, Boolean(params.enabled));
			case "setQueueModes":
				return this.cmdSetQueueModes(clientKey, workspace, sessionId, asString(params.steeringMode), asString(params.followUpMode));
			case "sendPrompt":
				return this.cmdSendPrompt(clientKey, workspace, sessionId, params, parentRef);
			case "enqueuePrompt":
				return this.cmdEnqueuePrompt(clientKey, workspace, sessionId, params);
			case "listQueue":
				return this.cmdListQueue(clientKey, sessionId);
			case "clearQueue":
				return this.cmdClearQueue(clientKey, sessionId);
			case "cancelTurn":
				return this.cmdCancelTurn(clientKey, sessionId);
			case "compactSession":
				return this.cmdCompactSession(clientKey, workspace, sessionId, asString(params.customInstructions));
			case "runSlash":
				return this.cmdRunSlash(clientKey, workspace, sessionId, asString(params.text), parentRef);
			case "getPiConfig":
				return this.getPiConfig(clientKey, workspace);
			case "setProviderApiKey":
				return this.cmdSetProviderApiKey(clientKey, workspace, asString(params.providerId), asString(params.apiKey));
			case "loginProviderOAuth":
				return this.cmdLoginProviderOAuth(clientKey, workspace, asString(params.providerId));
			case "logoutProvider":
				return this.cmdLogoutProvider(clientKey, workspace, asString(params.providerId));
			case "reloadResources":
				return this.cmdReloadResources(clientKey, workspace, sessionId, parentRef);
			case "respondExtensionUI":
				return this.cmdRespondExtensionUI(params);
			case "importAttachments":
				return this.cmdImportAttachments(params.paths, params.existingAssetIds);
			case "attachmentPath":
				return this.cmdAttachmentPath(clientKey, sessionId, asString(params.assetId));
			default:
				throw new Error(`Unsupported method: ${method}`);
		}
	}

	private resolveWorkspace(raw: string): string {
		const trimmed = raw.trim();
		if (trimmed && fs.existsSync(trimmed)) {
			return path.resolve(trimmed);
		}
		return os.homedir();
	}

	private loadMeta(): void {
		try {
			if (fs.existsSync(this.metaPath)) {
				const parsed = JSON.parse(fs.readFileSync(this.metaPath, "utf8")) as Partial<DesktopMeta>;
				this.meta = { pinned: parsed.pinned ?? {} };
			}
		} catch {
			this.meta = { pinned: {} };
		}
	}

	private saveMeta(): void {
		try {
			fs.mkdirSync(path.dirname(this.metaPath), { recursive: true });
			fs.writeFileSync(this.metaPath, JSON.stringify(this.meta, null, 2), "utf8");
		} catch (err) {
			this.log(`Failed to persist desktop meta: ${errorMessage(err)}`);
		}
	}

	private log(text: string): void {
		this.emitEvent({ event: "log", text });
	}

	private touchSlot(clientKey: string): void {
		const current = this.slots.get(clientKey);
		if (current?.ephemeral) {
			// Ephemeral side-chat slots live only in memory and must survive until explicitly closed.
			this.slotLru = this.slotLru.filter((k) => k !== clientKey);
			return;
		}
		this.slotLru = this.slotLru.filter((k) => k !== clientKey);
		this.slotLru.push(clientKey);
		while (this.slotLru.length > MAX_ACTIVE_SLOTS) {
			const candidateKey = this.slotLru.find((k) => {
				if (k === clientKey) return false;
				const slot = this.slots.get(k);
				return slot && !slot.ephemeral && !slot.session.isStreaming && !slot.session.isCompacting;
			});
			if (!candidateKey) break;
			this.disposeSlot(candidateKey);
		}
	}

	private isSlotClosed(clientKey: string, startEpoch: number): boolean {
		return (
			this.routerDisposed ||
			this.closedEphemeralKeys.has(clientKey) ||
			(this.slotCloseEpoch.get(clientKey) ?? 0) !== startEpoch
		);
	}

	private invalidateSlot(clientKey: string): void {
		this.slotCloseEpoch.set(clientKey, (this.slotCloseEpoch.get(clientKey) ?? 0) + 1);
		for (const [id, pending] of Array.from(this.pendingUI.entries())) {
			if (pending.clientKey === clientKey) {
				this.emitExtensionUI(pending.clientKey, pending.sessionId, { id, method: "closeDialog" });
				pending.resolve({ cancelled: true });
			}
		}
		const slot = this.slots.get(clientKey);
		if (slot?.session.isStreaming) {
			void slot.session.abort().catch(() => {});
		}
		this.disposeSlot(clientKey);
	}

	private closeSlot(clientKey: string): void {
		if (isSideChatKey(clientKey)) {
			this.closedEphemeralKeys.add(clientKey);
		}
		this.invalidateSlot(clientKey);
	}

	private disposeSlot(clientKey: string): void {
		const slot = this.slots.get(clientKey);
		if (!slot) return;
		this.slots.delete(clientKey);
		this.slotLru = this.slotLru.filter((k) => k !== clientKey);
		const sid = slot.session.sessionId;
		if (this.sessionIdToSlotKey.get(sid) === clientKey) {
			this.sessionIdToSlotKey.delete(sid);
		}
		slot.unsubscribe();
		slot.session.dispose();
	}

	private findSlot(clientKey: string, sessionId?: string): SessionSlot | undefined {
		const byClient = this.slots.get(clientKey);
		if (byClient && (!sessionId || byClient.session.sessionId === sessionId)) {
			return byClient;
		}
		if (sessionId) {
			const mappedKey = this.sessionIdToSlotKey.get(sessionId);
			if (mappedKey) {
				const mapped = this.slots.get(mappedKey);
				if (mapped) return mapped;
			}
		}
		return byClient;
	}

	private async loadParentBranchSnapshot(
		parentRef: { clientKey: string; sessionId: string } | undefined,
		workspace: string,
	): Promise<{ entries: ReturnType<SessionManager["getBranch"]>; leafId: string; sessionFile?: string }> {
		if (!parentRef) {
			return { entries: [], leafId: "" };
		}
		let parentSm: SessionManager | undefined;
		if (parentRef.clientKey) {
			const byKey = this.slots.get(parentRef.clientKey);
			if (byKey && (!parentRef.sessionId || byKey.session.sessionId === parentRef.sessionId)) {
				parentSm = byKey.session.sessionManager;
			}
		}
		if (!parentSm && parentRef.sessionId) {
			const mappedKey = this.sessionIdToSlotKey.get(parentRef.sessionId);
			const byId = mappedKey ? this.slots.get(mappedKey) : undefined;
			if (byId) {
				parentSm = byId.session.sessionManager;
			}
		}
		if (!parentSm && parentRef.sessionId) {
			const filePath = await this.findSessionFile(parentRef.sessionId, workspace);
			if (filePath && fs.existsSync(filePath)) {
				parentSm = SessionManager.open(filePath);
			}
		}
		if (!parentSm) {
			return { entries: [], leafId: "" };
		}
		const branch = parentSm.getBranch();
		const leafId = parentSm.getLeafId() ?? "";
		return {
			entries: structuredClone(branch),
			leafId,
			sessionFile: parentSm.getSessionFile(),
		};
	}

	private async withSlotLock<T>(clientKey: string, fn: () => Promise<T>): Promise<T> {
		const prev = this.slotLocks.get(clientKey) ?? Promise.resolve();
		let release!: () => void;
		const gate = new Promise<void>((resolve) => {
			release = resolve;
		});
		const tail = prev.then(() => gate);
		this.slotLocks.set(clientKey, tail);
		await prev;
		try {
			return await fn();
		} finally {
			release();
			if (this.slotLocks.get(clientKey) === tail) {
				this.slotLocks.delete(clientKey);
			}
		}
	}

	private async ensureSlot(
		clientKey: string,
		workspace: string,
		sessionId?: string,
		ephemeral = false,
		parentRef?: { clientKey: string; sessionId: string },
	): Promise<SessionSlot> {
		return this.withSlotLock(clientKey, () =>
			this.ensureSlotLocked(clientKey, workspace, sessionId, ephemeral, parentRef),
		);
	}

	private async ensureSlotLocked(
		clientKey: string,
		workspace: string,
		sessionId?: string,
		ephemeral = false,
		parentRef?: { clientKey: string; sessionId: string },
	): Promise<SessionSlot> {
		const isEphemeral = ephemeral || isSideChatKey(clientKey);
		const closeEpoch = this.slotCloseEpoch.get(clientKey) ?? 0;
		const assertOpen = (dispose?: () => void) => {
			if (this.isSlotClosed(clientKey, closeEpoch)) {
				dispose?.();
				throw new Error("会话已关闭");
			}
		};
		assertOpen();
		let parentSnapshot: { entries: ReturnType<SessionManager["getBranch"]>; leafId: string; sessionFile?: string } | undefined;
		let preservedModel: Model<any> | undefined;
		let preservedThinking: ThinkingLevel | undefined;

		const existing = this.slots.get(clientKey);
		if (existing) {
			const sameWorkspace = path.resolve(existing.workspace) === path.resolve(workspace);
			const sameSession = isEphemeral || !sessionId || existing.session.sessionId === sessionId;
			let needsReseed = false;
			if (isEphemeral && existing.ephemeral && existing.ephemeralTurns === 0 && !existing.session.isStreaming && parentRef) {
				parentSnapshot = await this.loadParentBranchSnapshot(parentRef, workspace);
				assertOpen();
				if (parentSnapshot.leafId !== existing.seededLeafId) {
					needsReseed = true;
					preservedModel = existing.session.model;
					preservedThinking = existing.session.thinkingLevel;
				}
			}
			if (sameWorkspace && sameSession && existing.ephemeral === isEphemeral && !needsReseed) {
				this.touchSlot(clientKey);
				return existing;
			}
			if (!existing.session.isStreaming) {
				this.disposeSlot(clientKey);
			}
		}

		if (sessionId && !isEphemeral) {
			const otherKey = this.sessionIdToSlotKey.get(sessionId);
			if (otherKey && this.slots.has(otherKey)) {
				const slot = this.slots.get(otherKey)!;
				if (otherKey !== clientKey) {
					this.slots.delete(otherKey);
					slot.clientKey = clientKey;
					this.slots.set(clientKey, slot);
					this.sessionIdToSlotKey.set(sessionId, clientKey);
				}
				this.touchSlot(clientKey);
				return slot;
			}
		}

		let sessionManager: SessionManager;
		let seededLeafId = "";
		if (isEphemeral) {
			if (!parentSnapshot && parentRef) {
				parentSnapshot = await this.loadParentBranchSnapshot(parentRef, workspace);
				assertOpen();
			}
			if (parentSnapshot && parentSnapshot.entries.length > 0) {
				seededLeafId = parentSnapshot.leafId;
				sessionManager = SessionManager.inMemory(
					workspace,
					parentSnapshot.sessionFile ? { parentSession: parentSnapshot.sessionFile } : undefined,
					parentSnapshot.entries,
				);
			} else {
				sessionManager = SessionManager.inMemory(workspace);
			}
		} else if (sessionId) {
			const filePath = await this.findSessionFile(sessionId, workspace);
			assertOpen();
			if (filePath && fs.existsSync(filePath)) {
				sessionManager = SessionManager.open(filePath);
				const header = sessionManager.getHeader();
				if (header?.cwd && fs.existsSync(header.cwd)) {
					workspace = header.cwd;
				}
			} else {
				sessionManager = SessionManager.create(workspace);
			}
		} else {
			sessionManager = SessionManager.create(workspace);
		}

		const settingsManager = SettingsManager.create(workspace, this.agentDir);
		const resourceLoader = new DefaultResourceLoader({
			cwd: workspace,
			agentDir: this.agentDir,
			settingsManager,
			packageCommandOutput: "capture",
		});
		await resourceLoader.reload();
		assertOpen();

		const { session } = await createAgentSession({
			cwd: workspace,
			agentDir: this.agentDir,
			modelRuntime: this.modelRuntime,
			sessionManager,
			settingsManager,
			resourceLoader,
		});
		assertOpen(() => session.dispose());
		if (preservedModel) {
			await session.setModel(preservedModel, { persist: false });
			assertOpen(() => session.dispose());
		}
		if (preservedThinking) {
			session.setThinkingLevel(preservedThinking, { persist: false });
		}

		const slot: SessionSlot = {
			clientKey,
			workspace,
			ephemeral: isEphemeral,
			seededLeafId,
			ephemeralTurns: 0,
			session,
			resourceLoader,
			unsubscribe: () => {},
			runId: "",
			runStartedAt: 0,
			turnStartedAt: 0,
			firstTokenAt: 0,
			rounds: 0,
			seq: 0,
			aborted: false,
			statuses: new Map(),
			widgets: new Map(),
		};

		slot.unsubscribe = session.subscribe((event) => this.handleSessionEvent(slot, event));
		await session.bindExtensions({
			uiContext: this.createExtensionUIContext(slot),
			mode: "rpc",
			onError: (err) => {
				this.log(`Extension error (${err.extensionPath}): ${err.error}`);
				this.emitEvent({
					event: "warning",
					clientKey: slot.clientKey,
					sessionId: slot.session.sessionId,
					text: `扩展错误：${err.error}`,
				});
			},
		});
		assertOpen(() => {
			slot.unsubscribe();
			slot.session.dispose();
		});

		const concurrent = this.slots.get(clientKey);
		if (concurrent && concurrent !== slot) {
			this.disposeSlot(clientKey);
		}
		this.slots.set(clientKey, slot);
		if (session.sessionId && !isEphemeral) {
			this.sessionIdToSlotKey.set(session.sessionId, clientKey);
			const file = session.sessionFile;
			if (file) this.sessionFilesById.set(session.sessionId, file);
		}
		this.touchSlot(clientKey);
		return slot;
	}

	private createExtensionUIContext(slot: SessionSlot): ExtensionUIContext {
		const requestDialog = <T>(
			opts: ExtensionUIDialogOptions | undefined,
			defaultValue: T,
			payload: Omit<ExtensionUIRequestPayload, "id">,
			parse: (r: { value?: string; confirmed?: boolean; cancelled?: boolean }) => T,
		): Promise<T> => {
			if (opts?.signal?.aborted) return Promise.resolve(defaultValue);
			const id = crypto.randomUUID();
			return new Promise<T>((resolve, reject) => {
				let timer: ReturnType<typeof setTimeout> | undefined;
				const cleanup = () => {
					if (timer) clearTimeout(timer);
					opts?.signal?.removeEventListener("abort", onAbort);
					this.pendingUI.delete(id);
				};
				const onAbort = () => {
					cleanup();
					this.emitExtensionUI(slot.clientKey, slot.session.sessionId, {
						id,
						method: "closeDialog",
					});
					resolve(defaultValue);
				};
				opts?.signal?.addEventListener("abort", onAbort, { once: true });
				if (opts?.timeout && opts.timeout > 0) {
					timer = setTimeout(() => {
						cleanup();
						this.emitExtensionUI(slot.clientKey, slot.session.sessionId, {
							id,
							method: "closeDialog",
						});
						resolve(defaultValue);
					}, opts.timeout);
				}
				this.pendingUI.set(id, {
					clientKey: slot.clientKey,
					sessionId: slot.session.sessionId,
					resolve: (resp) => {
						cleanup();
						resolve(parse(resp));
					},
					reject: (err) => {
						cleanup();
						reject(err);
					},
				});
				this.emitExtensionUI(slot.clientKey, slot.session.sessionId, { id, ...payload });
			});
		};

		return {
			select: (title, options, opts) =>
				requestDialog(
					opts,
					undefined,
					{
						method: "select",
						title,
						options: options.map((opt) => ({ value: opt, label: opt })),
					},
					(r) => (r.cancelled ? undefined : r.value),
				),
			confirm: (title, message, opts) =>
				requestDialog(
					opts,
					false,
					{ method: "confirm", title, message },
					(r) => (r.cancelled ? false : Boolean(r.confirmed)),
				),
			input: (title, placeholder, opts) =>
				requestDialog(
					opts,
					undefined,
					{ method: "input", title, placeholder },
					(r) => (r.cancelled ? undefined : r.value),
				),
			editor: (title, prefill) =>
				requestDialog(
					undefined,
					undefined,
					{ method: "editor", title, prefill },
					(r) => (r.cancelled ? undefined : r.value),
				),
			notify: (message, type) => {
				this.emitExtensionUI(slot.clientKey, slot.session.sessionId, {
					id: crypto.randomUUID(),
					method: "notify",
					message,
					notifyType: type ?? "info",
				});
			},
			onTerminalInput: () => () => {},
			setStatus: (key, text) => {
				if (text === undefined || text === "") {
					slot.statuses.delete(key);
				} else {
					slot.statuses.set(key, text);
				}
				this.emitExtensionUI(slot.clientKey, slot.session.sessionId, {
					id: crypto.randomUUID(),
					method: "setStatus",
					statusKey: key,
					statusText: text ?? "",
				});
			},
			setWorkingMessage: () => {},
			setWorkingVisible: () => {},
			setWorkingIndicator: () => {},
			setHiddenThinkingLabel: () => {},
			setWidget: (key, content, options) => {
				if (content === undefined || Array.isArray(content)) {
					if (content === undefined || content.length === 0) {
						slot.widgets.delete(key);
					} else {
						slot.widgets.set(key, { lines: content, placement: options?.placement });
					}
					this.emitExtensionUI(slot.clientKey, slot.session.sessionId, {
						id: crypto.randomUUID(),
						method: "setWidget",
						widgetKey: key,
						widgetLines: content ?? [],
						widgetPlacement: options?.placement,
					});
				}
			},
			setFooter: () => {},
			setHeader: () => {},
			setTitle: (title) => {
				this.emitExtensionUI(slot.clientKey, slot.session.sessionId, {
					id: crypto.randomUUID(),
					method: "setTitle",
					title,
				});
			},
			custom: async <T>() => undefined as T,
			pasteToEditor: (text) => {
				this.emitExtensionUI(slot.clientKey, slot.session.sessionId, {
					id: crypto.randomUUID(),
					method: "set_editor_text",
					text,
				});
			},
			setEditorText: (text) => {
				this.emitExtensionUI(slot.clientKey, slot.session.sessionId, {
					id: crypto.randomUUID(),
					method: "set_editor_text",
					text,
				});
			},
			getEditorText: () => "",
			addAutocompleteProvider: () => {},
			setEditorComponent: () => {},
			getEditorComponent: () => undefined,
			theme: {} as ExtensionUIContext["theme"],
			getAllThemes: () => [],
			getTheme: () => undefined,
			setTheme: () => ({ success: false, error: "Desktop manages themes natively" }),
			getToolsExpanded: () => false,
			setToolsExpanded: () => {},
		};
	}

	private emitExtensionUI(clientKey: string, sessionId: string, request: ExtensionUIRequestPayload): void {
		this.emitEvent({
			event: "extension_ui_request",
			clientKey,
			sessionId,
			request,
		});
	}

	private handleSessionEvent(slot: SessionSlot, event: AgentSessionEvent): void {
		const sessionId = slot.session.sessionId;
		const runId = slot.runId;
		const clientKey = slot.clientKey;
		const nowIso = new Date().toISOString();

		const emitAgentEvent = (type: string, data: Record<string, unknown>) => {
			slot.seq++;
			this.emitEvent({
				event: "agent_event",
				clientKey,
				sessionId,
				runId,
				item: {
					seq: slot.seq,
					type,
					timestamp: nowIso,
					data,
				},
			});
		};

		switch (event.type) {
			case "agent_start": {
				if (!slot.runId) this.startRun(slot);
				break;
			}
			case "turn_start": {
				slot.rounds++;
				slot.turnStartedAt = Date.now();
				slot.firstTokenAt = 0;
				emitAgentEvent("round_start", { round: slot.rounds });
				break;
			}
			case "message_update": {
				const ae = event.assistantMessageEvent;
				if (!ae) break;
				if (ae.type === "thinking_delta" && ae.delta) {
					if (!slot.firstTokenAt) slot.firstTokenAt = Date.now();
					this.emitEvent({
						event: "reasoning_delta",
						clientKey,
						sessionId,
						runId,
						text: ae.delta,
					});
				} else if (ae.type === "text_delta" && ae.delta) {
					if (!slot.firstTokenAt) slot.firstTokenAt = Date.now();
					this.emitEvent({
						event: "text_delta",
						clientKey,
						sessionId,
						runId,
						text: ae.delta,
					});
				}
				break;
			}
			case "message_end": {
				const msg = event.message as unknown as Record<string, unknown>;
				if (msg.role === "user" && slot.userItemId) {
					const itemId = slot.userItemId;
					slot.userItemId = undefined;
					// SessionManager appends the user entry synchronously after _emit() returns.
					queueMicrotask(() => {
						if (this.slots.get(clientKey) !== slot || slot.session.sessionId !== sessionId) return;
						const entry = slot.session.sessionManager.getLeafEntry();
						if (entry?.type === "message" && entry.message === event.message) {
							emitAgentEvent("user_entry", { item_id: itemId, entry_id: entry.id });
						}
					});
				}
				if (msg.role === "assistant") {
					const content = Array.isArray(msg.content) ? msg.content : [];
					const textParts: string[] = [];
					const reasoningParts: string[] = [];
					const toolCallIds: string[] = [];
					const toolCalls: string[] = [];
					for (const part of content) {
						if (!part || typeof part !== "object") continue;
						const p = part as Record<string, unknown>;
						if (p.type === "text" && typeof p.text === "string") {
							textParts.push(p.text);
						} else if (p.type === "thinking" && typeof p.thinking === "string") {
							reasoningParts.push(p.thinking);
						} else if (p.type === "toolCall") {
							if (typeof p.id === "string") toolCallIds.push(p.id);
							if (typeof p.name === "string") toolCalls.push(p.name);
						}
					}
					emitAgentEvent("assistant_message", {
						text: textParts.join(""),
						reasoning: reasoningParts.join("\n"),
						tool_call_ids: toolCallIds,
						tool_calls: toolCalls,
					});

					const usage = msg.usage as Record<string, unknown> | undefined;
					if (usage) {
						const u: UsageInfo = {
							input_tokens: asNumber(usage.input),
							output_tokens: asNumber(usage.output),
							cache_read_tokens: asNumber(usage.cacheRead),
							cache_write_tokens: asNumber(usage.cacheWrite),
							available: true,
						};
						this.emitEvent({
							event: "usage_delta",
							clientKey,
							sessionId,
							runId,
							usage: u,
						});
					}
				}
				break;
			}
			case "tool_execution_start": {
				emitAgentEvent("tool_call_start", {
					call_id: event.toolCallId,
					name: event.toolName,
					arguments: normalizeToolArgs(event.toolName, event.args),
				});
				break;
			}
			case "tool_execution_update": {
				emitAgentEvent("tool_output", {
					call_id: event.toolCallId,
					name: event.toolName,
					output_preview: extractToolText(event.partialResult),
				});
				break;
			}
			case "tool_execution_end": {
				const output = extractToolText(event.result);
				emitAgentEvent("tool_call_result", {
					call_id: event.toolCallId,
					name: event.toolName,
					success: !event.isError,
					output_detail: output,
					error: event.isError ? output : "",
				});
				break;
			}
			case "queue_update": {
				this.emitEvent({
					event: "queue_changed",
					clientKey,
					sessionId,
					runId,
				});
				break;
			}
			case "compaction_start": {
				emitAgentEvent("compaction_start", { reason: event.reason });
				break;
			}
			case "compaction_end": {
				if (!event.aborted && !event.errorMessage) {
					emitAgentEvent("context_compacted", {
						reason: event.reason,
						tokensBefore: event.result?.tokensBefore ?? 0,
					});
				} else if (event.errorMessage) {
					this.emitEvent({
						event: "warning",
						clientKey,
						sessionId,
						text: `上下文压缩失败：${event.errorMessage}`,
					});
				}
				break;
			}
			case "auto_retry_start": {
				emitAgentEvent("provider_retry", {
					next_attempt: event.attempt,
					max_attempts: event.maxAttempts,
					delay_s: Math.round((event.delayMs / 1000) * 10) / 10,
					reset_output: true,
					error: event.errorMessage,
				});
				break;
			}
			case "agent_settled": {
				const finishedRunId = slot.runId;
				const wasAborted = event.aborted || slot.aborted;
				slot.runId = "";
				slot.userItemId = undefined;
				slot.aborted = false;
				const file = slot.session.sessionFile;
				if (file && sessionId) {
					this.sessionFilesById.set(sessionId, file);
				}
				this.emitEvent({
					event: "run_done",
					clientKey,
					sessionId,
					runId: finishedRunId,
					result: {
						exit_reason: wasAborted ? "cancelled" : "completed",
					},
				});
				break;
			}
		}
	}

	private async findSessionFile(sessionId: string, workspace?: string): Promise<string | undefined> {
		const cached = this.sessionFilesById.get(sessionId);
		if (cached && fs.existsSync(cached)) return cached;

		if (workspace) {
			const direct = SessionManager.findById(workspace, sessionId);
			if (direct && fs.existsSync(direct)) {
				this.sessionFilesById.set(sessionId, direct);
				return direct;
			}
		}
		const all = await SessionManager.listAll();
		for (const info of all) {
			this.sessionFilesById.set(info.id, info.path);
			if (info.id === sessionId) return info.path;
		}
		return undefined;
	}

	private async listSessions(): Promise<SessionSummary[]> {
		const infos = await SessionManager.listAll();
		const summaries: SessionSummary[] = [];
		for (const info of infos) {
			this.sessionFilesById.set(info.id, info.path);
			let model = "";
			let provider = "";
			const activeKey = this.sessionIdToSlotKey.get(info.id);
			const slot = activeKey ? this.slots.get(activeKey) : undefined;
			if (slot?.session.model) {
				provider = slot.session.model.provider;
				model = formatModelKey(provider, slot.session.model.id);
			}
			const summary = sessionInfoToSummary(info, Boolean(this.meta.pinned[info.id]), model, provider);
			if (slot?.session.isStreaming) {
				summary.status = "running";
			}
			summaries.push(summary);
		}
		summaries.sort((a, b) => b.updated_at.localeCompare(a.updated_at));
		return summaries;
	}

	private listModels(): ModelInfo[] {
		const available = this.modelRuntime.getAvailableSnapshot();
		const availableSet = new Set(available.map((m) => formatModelKey(m.provider, m.id)));
		const all = this.modelRuntime.getModels();
		const list = all.map((m): ModelInfo => {
			const id = formatModelKey(m.provider, m.id);
			const inputs = Array.isArray(m.input) ? m.input : ["text"];
			const status = this.modelRuntime.getProviderAuthStatus(m.provider);
			return {
				id,
				name: m.name || m.id,
				modelId: m.id,
				provider: m.provider,
				available: availableSet.has(id) || this.modelRuntime.hasConfiguredAuth(m.provider) || Boolean(status.configured),
				supportsEffort: Boolean(m.reasoning),
				contextWindow: m.contextWindow || 200000,
				capabilities: {
					images: inputs.includes("image"),
					pdf: false,
					audio: false,
					video: false,
				},
			};
		});
		list.sort((a, b) => {
			if (a.available !== b.available) return a.available ? -1 : 1;
			if (a.provider !== b.provider) return a.provider.localeCompare(b.provider);
			return a.name.localeCompare(b.name);
		});
		return list;
	}

	private buildCommands(slot?: SessionSlot): CommandInfo[] {
		const cmds: CommandInfo[] = [...BUILTIN_COMMANDS];
		const seen = new Set(cmds.map((c) => c.name));
		if (slot) {
			const runner = slot.session.extensionRunner;
			for (const cmd of runner.getRegisteredCommands()) {
				const name = cmd.invocationName;
				if (seen.has(name)) continue;
				seen.add(name);
				cmds.push({
					name,
					usage: `/${name}`,
					summary: cmd.description || "Pi 扩展命令",
					source: "extension",
				});
			}
			for (const tpl of slot.session.promptTemplates) {
				if (seen.has(tpl.name)) continue;
				seen.add(tpl.name);
				cmds.push({
					name: tpl.name,
					usage: `/${tpl.name}`,
					summary: tpl.description || "Pi Prompt 模板",
					source: "prompt",
				});
			}
			const skills = slot.session.settingsManager.getEnableSkillCommands() ? slot.resourceLoader.getSkills().skills : [];
			for (const skill of skills) {
				const name = `skill:${skill.name}`;
				if (seen.has(name)) continue;
				seen.add(name);
				cmds.push({
					name,
					usage: `/${name}`,
					summary: skill.description || "Pi Skill",
					source: "skill",
				});
			}
		}
		return cmds;
	}

	private buildResources(loader?: DefaultResourceLoader): PiResources {
		if (!loader) {
			return { extensions: [], skills: [], prompts: [], contextFiles: [], diagnostics: [] };
		}
		const extRes = loader.getExtensions();
		const skillRes = loader.getSkills();
		const promptRes = loader.getPrompts();
		const ctxRes = loader.getAgentsFiles();

		const diagnostics = [
			...extRes.errors.map((e) => ({ type: "error", message: e.error, path: e.path })),
			...skillRes.diagnostics.map((d) => ({ type: d.type, message: d.message, path: d.path ?? "" })),
			...promptRes.diagnostics.map((d) => ({ type: d.type, message: d.message, path: d.path ?? "" })),
		];

		return {
			extensions: extRes.extensions.map((ext) => ({
				name: path.basename(ext.path),
				path: ext.resolvedPath || ext.path,
				source: ext.path.startsWith("builtin:") ? "builtin" : "local",
				tools: Array.from(ext.tools.keys()),
				commands: Array.from(ext.commands.keys()),
			})),
			skills: skillRes.skills.map((s) => ({
				name: s.name,
				description: s.description || "",
				path: s.filePath || "",
				source: s.sourceInfo?.scope ?? "user",
			})),
			prompts: promptRes.prompts.map((p) => ({
				name: p.name,
				description: p.description || "",
				path: p.filePath || "",
			})),
			contextFiles: ctxRes.agentsFiles.map((f) => f.path),
			diagnostics,
		};
	}

	private buildProviders(): ProviderAuthInfo[] {
		const providers = this.modelRuntime.getProviders();
		const list = providers.map((prov): ProviderAuthInfo => {
			const status = this.modelRuntime.getProviderAuthStatus(prov.id);
			const models = prov.getModels();
			return {
				id: prov.id,
				name: prov.name || prov.id,
				configured: Boolean(status.configured),
				source: status.source ?? "",
				label: status.label ?? "",
				isOAuth: this.modelRuntime.isUsingOAuth(prov.id),
				hasApiKeyAuth: Boolean(prov.auth?.apiKey),
				hasOAuthAuth: Boolean(prov.auth?.oauth),
				oauthLabel: prov.auth?.oauth?.loginLabel || prov.auth?.oauth?.name || "",
				modelCount: models.length,
			};
		});
		list.sort((a, b) => {
			if (a.configured !== b.configured) return a.configured ? -1 : 1;
			return a.name.localeCompare(b.name);
		});
		return list;
	}

	private buildState(slot: SessionSlot): SessionState {
		const session = slot.session;
		const model = session.model;
		const modelKey = model ? formatModelKey(model.provider, model.id) : "";
		const stats = session.getSessionStats();
		const ctxUsage = session.getContextUsage();
		const contextWindow = ctxUsage?.contextWindow ?? model?.contextWindow ?? 200000;
		const contextTokens = ctxUsage?.tokens ?? 0;
		let systemTokens = 0;
		let toolTokens = 0;
		let messageTokens = 0;
		if (contextTokens > 0) {
			const rawSystem = session.systemPrompt ? Math.ceil(session.systemPrompt.length / 4) : 0;
			const activeNames = new Set(session.getActiveToolNames());
			let toolChars = 0;
			for (const tool of session.getAllTools()) {
				if (!activeNames.has(tool.name)) continue;
				toolChars += tool.name.length + (tool.description?.length ?? 0);
				if (tool.parameters) {
					try {
						toolChars += JSON.stringify(tool.parameters).length;
					} catch {
						toolChars += 120;
					}
				}
			}
			const rawTools = toolChars > 0 ? Math.ceil(toolChars / 4) : 0;
			systemTokens = Math.min(contextTokens, rawSystem);
			toolTokens = Math.min(Math.max(0, contextTokens - systemTokens), rawTools);
			messageTokens = Math.max(0, contextTokens - systemTokens - toolTokens);
		}

		const usage: UsageInfo = {
			input_tokens: stats.tokens.input,
			output_tokens: stats.tokens.output,
			cache_read_tokens: stats.tokens.cacheRead,
			cache_write_tokens: stats.tokens.cacheWrite,
			available: stats.tokens.total > 0 || stats.assistantMessages > 0,
		};

		const statistics: StatisticsInfo = {
			toolCalls: stats.toolCalls,
			requests: stats.assistantMessages,
			modelSeconds: 0,
			samples: [],
			cost: stats.cost > 0 ? stats.cost : undefined,
		};

		const statusItems: StatusEntry[] = Array.from(slot.statuses.entries()).map(([key, text]) => ({
			key,
			text,
		}));
		const widgets: WidgetEntry[] = Array.from(slot.widgets.entries()).map(([key, w]) => ({
			key,
			lines: w.lines,
			placement: w.placement,
		}));

		return {
			protocolVersion: PROTOCOL_VERSION,
			runId: slot.runId,
			running: session.isStreaming,
			compacting: session.isCompacting,
			phase: session.isStreaming ? "running" : session.isCompacting ? "compacting" : "idle",
			model: modelKey,
			provider: model?.provider ?? "",
			activeModel: modelKey,
			defaultEffort: session.settingsManager.getDefaultThinkingLevel() ?? "off",
			effort: session.thinkingLevel,
			availableEfforts: model ? session.getAvailableThinkingLevels() : [],
			commands: this.buildCommands(slot),
			steeringMode: session.steeringMode,
			followUpMode: session.followUpMode,
			autoCompaction: session.autoCompactionEnabled,
			sessionId: session.sessionId,
			sessionFile: session.sessionFile ?? "",
			leafId: session.sessionManager.getLeafId() ?? "",
			rounds: slot.rounds,
			contextTokens,
			contextWindow,
			contextReserve:
				model?.maxTokens && contextWindow > 0
					? Math.min(Math.max(0, contextWindow - contextTokens), model.maxTokens)
					: 0,
			branch: "",
			contextBreakdown: {
				system: systemTokens,
				tools: toolTokens,
				messages: messageTokens,
			},
			usage,
			statistics,
			statusItems,
			widgets,
		};
	}

	private async getPiConfig(clientKey: string, workspace: string): Promise<PiConfig> {
		const slot = this.slots.get(clientKey);
		const settings = slot?.session.settingsManager ?? this.globalSettings;
		let loader = slot?.resourceLoader;
		if (!loader) {
			loader = new DefaultResourceLoader({
				cwd: workspace,
				agentDir: this.agentDir,
				settingsManager: settings,
				packageCommandOutput: "capture",
			});
			await loader.reload();
		}
		return {
			agentDir: this.agentDir,
			defaultProvider: settings.getDefaultProvider() ?? "",
			defaultModel: settings.getDefaultModel() ?? "",
			autoCompaction: settings.getCompactionEnabled(),
			steeringMode: settings.getSteeringMode(),
			followUpMode: settings.getFollowUpMode(),
			providers: this.buildProviders(),
			resources: this.buildResources(loader),
		};
	}

	private async cmdInitialize(clientKey: string, workspace: string, sessionId: string) {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined);
		const sessions = await this.listSessions();
		const models = this.listModels();
		const commands = this.buildCommands(slot);
		const piConfig = await this.getPiConfig(clientKey, workspace);
		return {
			protocolVersion: PROTOCOL_VERSION,
			minClientProtocol: MIN_CLIENT_PROTOCOL,
			capabilities: ["messageQueue", "fork", "extensionUI"],
			agentDir: this.agentDir,
			sessions,
			models,
			commands,
			piConfig,
			state: this.buildState(slot),
		};
	}

	private async cmdSelectSession(clientKey: string, workspace: string, sessionId: string): Promise<SessionState> {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined);
		return this.buildState(slot);
	}

	private async cmdGetSession(clientKey: string, workspace: string, sessionId: string): Promise<SessionDetail> {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined);
		return this.buildSessionDetail(slot);
	}

	private buildSessionDetail(slot: SessionSlot): SessionDetail {
		const sm = slot.session.sessionManager;
		const entries = sm.getBranch();
		const header = sm.getHeader();
		const sid = sm.getSessionId();
		const model = slot.session.model;
		const name = sm.getSessionName();
		let firstUser = "";
		for (const e of entries) {
			if (e.type === "message" && (e.message as { role?: string }).role === "user") {
				const content = (e.message as { content?: unknown }).content;
				if (typeof content === "string") {
					firstUser = content;
					break;
				}
				if (Array.isArray(content)) {
					const textBlock = content.find((b) => b && typeof b === "object" && (b as { type?: string }).type === "text") as { text?: string } | undefined;
					if (textBlock?.text) {
						firstUser = textBlock.text;
						break;
					}
				}
			}
		}
		const summary: SessionSummary = {
			session_id: sid,
			title: name || firstUser.split(/\r?\n/)[0]?.trim().slice(0, 72) || "新建任务",
			workspace: sm.getCwd() || slot.workspace,
			provider: model?.provider ?? "",
			model: model ? formatModelKey(model.provider, model.id) : "",
			status: slot.session.isStreaming ? "running" : "idle",
			created_at: header?.timestamp || new Date().toISOString(),
			updated_at: entries.length > 0 ? entries[entries.length - 1]!.timestamp : new Date().toISOString(),
			pinned: Boolean(this.meta.pinned[sid]),
			custom_title: Boolean(name),
			session_file: sm.getSessionFile(),
		};
		return branchEntriesToDetail(summary, entries);
	}

	private async cmdResetSession(
		clientKey: string,
		workspace: string,
		ephemeral = false,
		parentRef?: { clientKey: string; sessionId: string },
	): Promise<SessionState> {
		const slot = await this.withSlotLock(clientKey, async () => {
			this.invalidateSlot(clientKey);
			return this.ensureSlotLocked(clientKey, workspace, undefined, ephemeral, parentRef);
		});
		return this.buildState(slot);
	}

	private async cmdRenameSession(sessionId: string, title: string): Promise<SessionSummary[]> {
		const trimmed = title.trim();
		if (!sessionId || !trimmed) {
			throw new Error("会话 ID 和标题不能为空");
		}
		const activeKey = this.sessionIdToSlotKey.get(sessionId);
		const slot = activeKey ? this.slots.get(activeKey) : undefined;
		if (slot && slot.session.sessionId === sessionId) {
			slot.session.setSessionName(trimmed);
		} else {
			const file = await this.findSessionFile(sessionId);
			if (!file) throw new Error(`找不到会话：${sessionId}`);
			const sm = SessionManager.open(file);
			sm.appendSessionInfo(trimmed);
		}
		return this.listSessions();
	}

	private async cmdDeleteSession(sessionId: string): Promise<SessionSummary[]> {
		if (!sessionId) throw new Error("缺少 sessionId");
		const activeKey = this.sessionIdToSlotKey.get(sessionId);
		if (activeKey) {
			const slot = this.slots.get(activeKey);
			if (slot?.session.isStreaming) {
				await slot.session.abort().catch(() => {});
			}
			this.disposeSlot(activeKey);
		}
		const file = await this.findSessionFile(sessionId);
		if (file && fs.existsSync(file)) {
			fs.unlinkSync(file);
		}
		this.sessionFilesById.delete(sessionId);
		if (this.meta.pinned[sessionId]) {
			delete this.meta.pinned[sessionId];
			this.saveMeta();
		}
		return this.listSessions();
	}

	private async cmdPinSession(sessionId: string, pinned: boolean): Promise<SessionSummary[]> {
		if (!sessionId) throw new Error("缺少 sessionId");
		if (pinned) {
			this.meta.pinned[sessionId] = true;
		} else {
			delete this.meta.pinned[sessionId];
		}
		this.saveMeta();
		return this.listSessions();
	}

	private async cmdForkSession(
		clientKey: string,
		workspace: string,
		sessionId: string,
		entryId: string,
	) {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined);
		if (slot.session.isStreaming) {
			throw new Error("当前会话正在运行，结束后才能分叉");
		}
		const sm = slot.session.sessionManager;
		const target = entryId ? sm.getEntry(entryId) : sm.getLeafEntry();
		if (!target) {
			throw new Error("找不到可分叉的消息节点");
		}
		let selectedText = "";
		if (target.type === "message" && (target.message as { role?: string }).role === "user") {
			const content = (target.message as { content?: unknown }).content;
			if (typeof content === "string") selectedText = content;
			else if (Array.isArray(content)) {
				selectedText = content
					.filter((b): b is { type: string; text: string } => Boolean(b && typeof b === "object" && (b as { type?: string }).type === "text"))
					.map((b) => b.text)
					.join("\n");
			}
		}

		// Fork to the parent of a user message (so user can edit & resend from that point),
		// or to the entry itself if it has no parent or isn't a user message.
		const branchLeafId =
			target.type === "message" && (target.message as { role?: string }).role === "user" && target.parentId
				? target.parentId
				: target.id;
		const newFile = sm.createBranchedSession(branchLeafId);
		if (!newFile) {
			throw new Error("当前会话尚未持久化，无法创建分叉会话");
		}

		const forkedSm = SessionManager.open(newFile);
		const newSessionId = forkedSm.getSessionId();
		this.sessionFilesById.set(newSessionId, newFile);

		const newClientKey = newSessionId;
		const forkedSlot = await this.ensureSlot(newClientKey, slot.workspace, newSessionId);
		const detail = await this.cmdGetSession(newClientKey, forkedSlot.workspace, newSessionId);
		const sessions = await this.listSessions();
		return {
			session: detail.summary,
			state: this.buildState(forkedSlot),
			detail,
			sessions,
			selectedText,
		};
	}

	private async cmdNavigateTree(
		clientKey: string,
		workspace: string,
		sessionId: string,
		entryId: string,
		summarize: boolean,
		editOnly: boolean,
		parentRef?: { clientKey: string; sessionId: string },
	) {
		return this.withSlotLock(clientKey, async () => {
			const slot = await this.ensureSlotLocked(clientKey, workspace, sessionId || undefined, Boolean(parentRef), parentRef);
			if (slot.session.isStreaming) {
				throw new Error("当前会话正在运行，结束后才能编辑并重发");
			}
			const sm = slot.session.sessionManager;
			const target = editOnly ? sm.getBranch().find((entry) => entry.id === entryId) : sm.getEntry(entryId);
			if (!target || (editOnly && (target.type !== "message" || target.message.role !== "user"))) {
				throw new Error("找不到可回退的消息节点");
			}
			const result = await slot.session.navigateTree(target.id, { summarize });
			if (slot.ephemeral && !result.cancelled) {
				// Prevent a subsequent sendPrompt from re-seeding the side-chat from its parent.
				slot.ephemeralTurns = Math.max(1, slot.ephemeralTurns);
			}
			return {
				cancelled: result.cancelled,
				leafId: sm.getLeafId() ?? "",
				editorText: result.editorText ?? "",
				detail: editOnly || result.cancelled ? undefined : this.buildSessionDetail(slot),
				state: this.buildState(slot),
			};
		});
	}

	private async cmdGetState(
		clientKey: string,
		workspace: string,
		sessionId: string,
		parentRef?: { clientKey: string; sessionId: string },
	): Promise<SessionState> {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined, false, parentRef);
		return this.buildState(slot);
	}

	private resolveModelObject(modelKey: string): Model<any> | undefined {
		const exact = this.modelRuntime.getModels().find((m) => formatModelKey(m.provider, m.id) === modelKey);
		if (exact) return exact;
		const { provider, modelId } = parseModelKey(modelKey);
		if (provider) {
			const found = this.modelRuntime.getModel(provider, modelId);
			if (found) return found;
		}
		return this.modelRuntime.getModels().find((m) => m.id === modelId || m.id === modelKey);
	}

	private async cmdSetModel(
		clientKey: string,
		workspace: string,
		sessionId: string,
		modelKey: string,
		persist: boolean,
		parentRef?: { clientKey: string; sessionId: string },
	): Promise<SessionState> {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined, false, parentRef);
		const model = this.resolveModelObject(modelKey);
		if (!model) {
			throw new Error(`未找到模型：${modelKey}`);
		}
		await slot.session.setModel(model, { persist: persist && !slot.ephemeral });
		return this.buildState(slot);
	}

	private async cmdSetThinkingLevel(
		clientKey: string,
		workspace: string,
		sessionId: string,
		level: string,
		persist: boolean,
		parentRef?: { clientKey: string; sessionId: string },
	): Promise<SessionState> {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined, false, parentRef);
		const levels = slot.session.model ? slot.session.getAvailableThinkingLevels() : [];
		const selected = levels.find((candidate) => candidate.toLowerCase() === level.trim().toLowerCase());
		if (!selected) throw new Error(`不支持的思考强度 ${level}。可用档位：${levels.join(", ") || "无"}`);
		slot.session.setThinkingLevel(selected, { persist: persist && !slot.ephemeral });
		return this.buildState(slot);
	}

	private async cmdSetAutoCompaction(
		clientKey: string,
		workspace: string,
		sessionId: string,
		enabled: boolean,
	): Promise<SessionState> {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined);
		slot.session.setAutoCompactionEnabled(enabled);
		return this.buildState(slot);
	}

	private async cmdSetQueueModes(
		clientKey: string,
		workspace: string,
		sessionId: string,
		steeringMode: string,
		followUpMode: string,
	): Promise<SessionState> {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined);
		if (steeringMode === "all" || steeringMode === "one-at-a-time") {
			slot.session.setSteeringMode(steeringMode);
		}
		if (followUpMode === "all" || followUpMode === "one-at-a-time") {
			slot.session.setFollowUpMode(followUpMode);
		}
		return this.buildState(slot);
	}

	private extractHistoricalImage(
		assetId: string,
		slot?: SessionSlot,
	): { data: string; mimeType: string; bytes: Buffer; ext: string } | null {
		const match = /^([^:]+):(.+)-img-(\d+)$/.exec(assetId);
		if (!slot || !match || match[1] !== slot.session.sessionId) return null;
		const entryId = match[2];
		const targetIdx = Number.parseInt(match[3], 10);
		if (!entryId || !Number.isFinite(targetIdx) || targetIdx < 1) return null;
		const entry = slot.session.sessionManager.getEntry(entryId);
		if (entry?.type !== "message" || entry.message.role !== "user") return null;
		const content = entry.message.content;
		if (!Array.isArray(content)) return null;
		let imgIdx = 0;
		for (const part of content) {
			if (!part || part.type !== "image") continue;
			imgIdx++;
			if (imgIdx !== targetIdx || typeof part.data !== "string") continue;
			const mimeType = typeof part.mimeType === "string" && part.mimeType ? part.mimeType : "image/png";
			const ext =
				mimeType === "image/jpeg"
					? ".jpg"
					: mimeType === "image/webp"
						? ".webp"
						: mimeType === "image/gif"
							? ".gif"
							: ".png";
			return {
				data: part.data,
				mimeType,
				bytes: Buffer.from(part.data, "base64"),
				ext,
			};
		}
		return null;
	}

	private loadImagesFromAttachments(rawAttachments: unknown, slot: SessionSlot): ImageContent[] {
		if (!Array.isArray(rawAttachments)) return [];
		const images: ImageContent[] = [];
		for (const item of rawAttachments) {
			if (!item || typeof item !== "object") continue;
			const assetId = asString((item as Record<string, unknown>).asset_id);
			const rec = this.attachments.get(assetId);
			if (rec && rec.info.kind === "image" && fs.existsSync(rec.filePath)) {
				const data = fs.readFileSync(rec.filePath).toString("base64");
				images.push({
					type: "image",
					data,
					mimeType: rec.info.mime_type || "image/png",
				});
				continue;
			}
			const hist = this.extractHistoricalImage(assetId, slot);
			if (hist) {
				images.push({
					type: "image",
					data: hist.data,
					mimeType: hist.mimeType,
				});
			}
		}
		return images;
	}

	private async cmdSendPrompt(
		clientKey: string,
		workspace: string,
		sessionId: string,
		params: Record<string, unknown>,
		parentRef?: { clientKey: string; sessionId: string },
	) {
		const text = asString(params.text);
		if (!text.trim()) throw new Error("消息内容不能为空");

		const slot = await this.withSlotLock(clientKey, async () => {
			const s = await this.ensureSlotLocked(
				clientKey,
				workspace,
				sessionId || undefined,
				Boolean(params.ephemeral),
				parentRef,
			);
			if (!params.literal && text.startsWith("/")) {
				const name = text.split(/\s+/, 1)[0]!.slice(1);
				const command = this.buildCommands(s).find((candidate) => candidate.name === name);
				if (command?.source !== "prompt" && command?.source !== "skill") {
					throw new Error(`当前会话不支持该提示词命令：/${name}`);
				}
			}
			const requestedModel = asString(params.model);
			if (requestedModel) {
				const currentKey = s.session.model
					? formatModelKey(s.session.model.provider, s.session.model.id)
					: "";
				if (requestedModel !== currentKey) {
					const targetModel = this.resolveModelObject(requestedModel);
					if (targetModel) {
						await s.session.setModel(targetModel, { persist: false });
					}
				}
			}
			const requestedEffort = asString(params.effort);
			if (s.ephemeral && requestedEffort && s.session.model) {
				const selected = s.session.getAvailableThinkingLevels().find((level) => level === requestedEffort);
				if (selected && selected !== s.session.thinkingLevel) s.session.setThinkingLevel(selected, { persist: false });
			}
			if (this.slots.get(clientKey) !== s) {
				throw new Error("会话已关闭");
			}
			return s;
		});

		const images = this.loadImagesFromAttachments(params.attachments, slot);
		return this.submitPrompt(slot, text, !params.literal, images, asString(params.userItemId));
	}

	private startRun(slot: SessionSlot): string {
		const runId = `run-${++this.runSeq}`;
		slot.runId = runId;
		slot.runStartedAt = Date.now();
		slot.aborted = false;
		this.emitEvent({ event: "run_started", clientKey: slot.clientKey, sessionId: slot.session.sessionId, runId });
		return runId;
	}

	private submitPrompt(
		slot: SessionSlot,
		text: string,
		expandPromptTemplates: boolean,
		images: ImageContent[] = [],
		userItemId = "",
		streamingBehavior?: "steer" | "followUp",
	) {
		return new Promise<{ disposition: string; sessionId: string; runId: string }>((resolve, reject) => {
			let accepted = false;
			let runId = "";
			void slot.session.prompt(text, {
				images: images.length > 0 ? images : undefined,
				expandPromptTemplates,
				streamingBehavior,
				preflightResult: (disposition) => {
					accepted = true;
					if (disposition === "started") {
						if (slot.ephemeral) slot.ephemeralTurns++;
						slot.userItemId = userItemId;
						runId = this.startRun(slot);
					}
					resolve({ disposition, sessionId: slot.session.sessionId, runId });
				},
			}).catch((err) => {
				if (!accepted) {
					reject(err);
				} else if (runId && slot.runId === runId) {
					slot.runId = "";
					slot.userItemId = undefined;
					this.emitEvent({
						event: "run_error", clientKey: slot.clientKey, sessionId: slot.session.sessionId, runId,
						error: errorMessage(err), result: { exit_reason: "provider_error", error: errorMessage(err) },
					});
				}
			});
		});
	}

	private async cmdEnqueuePrompt(
		clientKey: string,
		workspace: string,
		sessionId: string,
		params: Record<string, unknown>,
	) {
		const text = asString(params.text).trim();
		if (!text) throw new Error("队列消息不能为空");
		const mode = asString(params.mode) === "followUp" ? "followUp" : "steer";
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined);
		const images = this.loadImagesFromAttachments(params.attachments, slot);
		if (params.literal) {
			await this.submitPrompt(slot, text, false, images, "", mode);
		} else if (mode === "followUp") {
			await slot.session.followUp(text, images.length > 0 ? images : undefined);
		} else {
			await slot.session.steer(text, images.length > 0 ? images : undefined);
		}
		this.emitEvent({
			event: "queue_changed",
			clientKey: slot.clientKey,
			sessionId: slot.session.sessionId,
			runId: slot.runId,
		});
		return { ok: true };
	}

	private cmdListQueue(clientKey: string, sessionId: string): QueuedPromptInfo[] {
		const slot = this.findSlot(clientKey, sessionId);
		if (!slot) return [];
		const items: QueuedPromptInfo[] = [];
		slot.session.getSteeringMessages().forEach((text, i) => {
			items.push({ id: `steer-${i}`, mode: "steer", text });
		});
		slot.session.getFollowUpMessages().forEach((text, i) => {
			items.push({ id: `follow-${i}`, mode: "followUp", text });
		});
		return items;
	}

	private cmdClearQueue(clientKey: string, sessionId: string) {
		const slot = this.findSlot(clientKey, sessionId);
		if (slot) {
			slot.session.clearQueue();
			this.emitEvent({
				event: "queue_changed",
				clientKey: slot.clientKey,
				sessionId: slot.session.sessionId,
				runId: slot.runId,
			});
		}
		return { ok: true };
	}

	private async cmdCancelTurn(clientKey: string, sessionId: string) {
		const slot = this.findSlot(clientKey, sessionId);
		if (slot) {
			slot.aborted = true;
			await slot.session.abort();
		}
		return { ok: true };
	}

	private async cmdCompactSession(
		clientKey: string,
		workspace: string,
		sessionId: string,
		customInstructions: string,
	): Promise<SessionState> {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined);
		await slot.session.compact(customInstructions || undefined);
		return this.buildState(slot);
	}

	private async cmdRunSlash(
		clientKey: string,
		workspace: string,
		sessionId: string,
		text: string,
		parentRef?: { clientKey: string; sessionId: string },
	) {
		const trimmed = text.trim();
		const parts = trimmed.split(/\s+/);
		const cmd = (parts[0] || "").toLowerCase();
		const arg = trimmed.slice(parts[0]?.length ?? 0).trim();
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined, false, parentRef);

		switch (cmd) {
			case "/compact": {
				const res = await slot.session.compact(arg || undefined);
				return {
					action: "notice",
					message: `上下文已压缩（压缩前约 ${res.tokensBefore} tokens）。`,
					sessionId: slot.session.sessionId,
					state: this.buildState(slot),
				};
			}
			case "/name": {
				if (!arg) throw new Error("用法：/name <会话名称>");
				slot.session.setSessionName(arg);
				return {
					action: "renamed",
					message: `会话已重命名为：${arg}`,
					sessionId: slot.session.sessionId,
					state: this.buildState(slot),
				};
			}
			case "/model": {
				if (!arg) {
					return { action: "open_model", message: "", sessionId: slot.session.sessionId, state: this.buildState(slot) };
				}
				const state = await this.cmdSetModel(clientKey, workspace, sessionId, arg, false);
				return {
					action: "notice",
					message: `已切换模型为：${state.model}`,
					sessionId: state.sessionId,
					state,
				};
			}
			case "/thinking":
			case "/effort": {
				if (!arg) {
					return { action: "open_model", message: "", sessionId: slot.session.sessionId, state: this.buildState(slot) };
				}
				const state = await this.cmdSetThinkingLevel(clientKey, workspace, sessionId, arg, false);
				return {
					action: "notice",
					message: `思考强度已调整为：${state.effort}`,
					sessionId: state.sessionId,
					state,
				};
			}
			case "/reload": {
				await slot.session.reload();
				return {
					action: "reloaded",
					message: "已重新加载 Pi 扩展、技能和提示模板。",
					sessionId: slot.session.sessionId,
					state: this.buildState(slot),
				};
			}
			default: {
				const name = (parts[0] || "").slice(1);
				const command = this.buildCommands(slot).find((candidate) => candidate.name === name);
				if (command?.source !== "extension" && command?.source !== "prompt" && command?.source !== "skill") return { action: "unknown" };
				const result = await this.submitPrompt(slot, arg ? `/${name} ${arg}` : `/${name}`, true);
				return { action: result.disposition, sessionId: result.sessionId, runId: result.runId };
			}
		}
	}

	private async cmdSetProviderApiKey(
		clientKey: string,
		workspace: string,
		providerId: string,
		apiKey: string,
	): Promise<PiConfig> {
		if (!providerId) throw new Error("缺少 providerId");
		const key = apiKey.trim();
		if (!key) throw new Error("API Key 不能为空");

		const prov = this.modelRuntime.getProvider(providerId);
		if (!prov) throw new Error(`未知 Provider：${providerId}`);

		if (prov.auth?.apiKey?.login) {
			await this.modelRuntime.login(providerId, "api_key", {
				prompt: async (p: AuthPrompt) => {
					if (p.type === "secret" || p.type === "text") return key;
					if (p.type === "select" && p.options.length > 0) return p.options[0]!.id;
					return key;
				},
				notify: () => {},
			});
		} else {
			await this.modelRuntime.setRuntimeApiKey(providerId, key);
		}
		await this.modelRuntime.settleCredentialWrites();
		return this.getPiConfig(clientKey, workspace);
	}

	private async cmdLoginProviderOAuth(
		clientKey: string,
		workspace: string,
		providerId: string,
	): Promise<PiConfig> {
		if (!providerId) throw new Error("缺少 providerId");
		const prov = this.modelRuntime.getProvider(providerId);
		if (!prov?.auth?.oauth) {
			throw new Error(`${providerId} 不支持 OAuth 登录`);
		}

		// Cancel any previous OAuth attempt for this provider
		this.activeAuthAbort.get(providerId)?.abort();
		const controller = new AbortController();
		this.activeAuthAbort.set(providerId, controller);

		const interaction: AuthInteraction = {
			signal: controller.signal,
			prompt: (p: AuthPrompt) => {
				const id = crypto.randomUUID();
				return new Promise<string>((resolve, reject) => {
					const cleanup = () => {
						p.signal?.removeEventListener("abort", onAbort);
						controller.signal.removeEventListener("abort", onAbort);
						this.pendingUI.delete(id);
					};
					const onAbort = () => {
						cleanup();
						this.emitExtensionUI(clientKey, "", { id, method: "closeDialog" });
						reject(new Error("登录已取消"));
					};
					if (p.signal?.aborted || controller.signal.aborted) {
						onAbort();
						return;
					}
					p.signal?.addEventListener("abort", onAbort, { once: true });
					controller.signal.addEventListener("abort", onAbort, { once: true });

					this.pendingUI.set(id, {
						clientKey,
						sessionId: "",
						resolve: (resp) => {
							cleanup();
							if (resp.cancelled) {
								reject(new Error("用户取消了登录"));
							} else {
								resolve(resp.value ?? "");
							}
						},
						reject: (err) => {
							cleanup();
							reject(err);
						},
					});

					if (p.type === "select") {
						this.emitExtensionUI(clientKey, "", {
							id,
							method: "select",
							title: p.message || `登录 ${prov.name}`,
							options: p.options.map((o) => ({
								value: o.id,
								label: o.label,
								description: o.description,
							})),
						});
					} else {
						this.emitExtensionUI(clientKey, "", {
							id,
							method: "input",
							title: p.message || `登录 ${prov.name}`,
							placeholder: p.placeholder,
							secret: p.type === "secret",
						});
					}
				});
			},
			notify: (ev: AuthEvent) => {
				if (ev.type === "auth_url") {
					this.emitExtensionUI(clientKey, "", {
						id: crypto.randomUUID(),
						method: "openUrl",
						title: `登录 ${prov.name}`,
						message: ev.instructions || "已在浏览器中打开授权页面，请完成登录。",
						url: ev.url,
					});
				} else if (ev.type === "device_code") {
					this.emitExtensionUI(clientKey, "", {
						id: crypto.randomUUID(),
						method: "openUrl",
						title: `设备码登录 ${prov.name}`,
						message: `请在浏览器输入授权码：${ev.userCode}`,
						url: ev.verificationUri,
						userCode: ev.userCode,
					});
				} else if (ev.type === "progress" || ev.type === "info") {
					this.emitExtensionUI(clientKey, "", {
						id: crypto.randomUUID(),
						method: "notify",
						message: ev.message,
						notifyType: "info",
					});
				}
			},
		};

		try {
			await this.modelRuntime.login(providerId, "oauth", interaction, {
				getDeviceId: () => this.globalSettings.getOrCreateDeviceId(),
				agentName: "pi-desktop",
			});
			await this.modelRuntime.settleCredentialWrites();
		} finally {
			this.activeAuthAbort.delete(providerId);
		}
		return this.getPiConfig(clientKey, workspace);
	}

	private async cmdLogoutProvider(
		clientKey: string,
		workspace: string,
		providerId: string,
	): Promise<PiConfig> {
		if (!providerId) throw new Error("缺少 providerId");
		await this.modelRuntime.logout(providerId);
		await this.modelRuntime.settleCredentialWrites();
		return this.getPiConfig(clientKey, workspace);
	}

	private async cmdReloadResources(clientKey: string, workspace: string, sessionId: string, parentRef?: { clientKey: string; sessionId: string }) {
		const slot = await this.ensureSlot(clientKey, workspace, sessionId || undefined, false, parentRef);
		await slot.session.reload();
		await this.modelRuntime.refresh({ allowNetwork: false }).catch(() => {});
		return {
			piConfig: await this.getPiConfig(clientKey, workspace),
			commands: this.buildCommands(slot),
			models: this.listModels(),
			state: this.buildState(slot),
		};
	}

	private cmdRespondExtensionUI(params: Record<string, unknown>) {
		const id = asString(params.id);
		const pending = this.pendingUI.get(id);
		if (!pending) return { handled: false };
		pending.resolve({
			value: typeof params.value === "string" ? params.value : undefined,
			confirmed: typeof params.confirmed === "boolean" ? params.confirmed : undefined,
			cancelled: Boolean(params.cancelled),
		});
		return { handled: true };
	}

	private attachmentMatchesHash(filePath: string, expectedHash: string): boolean {
		try {
			if (!fs.existsSync(filePath)) return false;
			const actual = crypto.createHash("sha256").update(fs.readFileSync(filePath)).digest("hex");
			return actual === expectedHash;
		} catch {
			return false;
		}
	}

	private ensureManagedAttachmentCopy(hash: string, ext: string, bytes: Buffer): string {
		if (!this.attachmentsDir) {
			this.attachmentsDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-desktop-attachments-"));
		}
		const safeExt = /^\.[a-z0-9]{1,8}$/i.test(ext) ? ext.toLowerCase() : ".png";
		const managedPath = path.join(this.attachmentsDir, `${hash}${safeExt}`);
		if (!this.attachmentMatchesHash(managedPath, hash)) {
			fs.writeFileSync(managedPath, bytes);
		}
		return managedPath;
	}

	private async cmdImportAttachments(rawPaths: unknown, rawAssetIds: unknown): Promise<AttachmentInfo[]> {
		if (!Array.isArray(rawPaths)) return [];
		const draftAssetIds = new Set<string>();
		let totalBytes = 0;
		if (Array.isArray(rawAssetIds)) {
			for (const assetId of rawAssetIds) {
				if (typeof assetId !== "string" || draftAssetIds.has(assetId)) continue;
				const existing = this.attachments.get(assetId);
				if (!existing) continue;
				draftAssetIds.add(assetId);
				totalBytes += existing.info.size;
			}
		}
		const pending = new Map<string, { info: AttachmentInfo; ext: string; bytes: Buffer }>();
		for (const raw of rawPaths) {
			if (typeof raw !== "string" || !raw.trim()) continue;
			const filePath = path.resolve(raw);
			if (!fs.existsSync(filePath)) continue;
			const stat = fs.statSync(filePath);
			if (!stat.isFile()) continue;

			const detectedMime = await detectSupportedImageMimeTypeFromFile(filePath).catch(() => null);
			const ext = path.extname(filePath).toLowerCase();
			let kind = "image";
			let mime = detectedMime || "application/octet-stream";
			if (!detectedMime) {
				if (ext === ".png") mime = "image/png";
				else if (ext === ".jpg" || ext === ".jpeg") mime = "image/jpeg";
				else if (ext === ".gif") mime = "image/gif";
				else if (ext === ".webp") mime = "image/webp";
				else continue; // Pi supports image attachments natively
			}

			if (stat.size > MAX_ATTACHMENT_BYTES) throw new Error(ATTACHMENT_LIMIT_MESSAGE);
			const bytes = fs.readFileSync(filePath);
			const hash = crypto.createHash("sha256").update(bytes).digest("hex");
			if (pending.has(hash)) continue;
			if (!draftAssetIds.has(hash)) {
				draftAssetIds.add(hash);
				totalBytes += bytes.length;
			}
			if (draftAssetIds.size > MAX_ATTACHMENTS || totalBytes > MAX_ATTACHMENT_BYTES) {
				throw new Error(ATTACHMENT_LIMIT_MESSAGE);
			}
			pending.set(hash, {
				info: { asset_id: hash, kind, name: path.basename(filePath), mime_type: mime, size: bytes.length },
				ext,
				bytes,
			});
		}

		const added: AttachmentInfo[] = [];
		for (const [hash, { info, ext, bytes }] of pending) {
			const existing = this.attachments.get(hash);
			if (existing && this.attachmentMatchesHash(existing.filePath, hash)) {
				added.push(existing.info);
				continue;
			}
			const managedPath = this.ensureManagedAttachmentCopy(hash, ext, bytes);
			this.attachments.set(hash, { info, filePath: managedPath });
			added.push(info);
		}
		return added;
	}

	private cmdAttachmentPath(clientKey: string, sessionId: string, assetId: string): { path: string } {
		const rec = this.attachments.get(assetId);
		if (rec) return { path: rec.filePath };
		const slot = this.findSlot(clientKey, sessionId);
		const hist = sessionId && slot?.session.sessionId !== sessionId ? null : this.extractHistoricalImage(assetId, slot);
		if (hist) {
			const hash = crypto.createHash("sha256").update(hist.bytes).digest("hex");
			return { path: this.ensureManagedAttachmentCopy(hash, hist.ext, hist.bytes) };
		}
		throw new Error(`附件不存在：${assetId}`);
	}
}

function isSideChatKey(clientKey: string): boolean {
	return clientKey.startsWith("sidechat-") || clientKey.includes("-sidechat-");
}

function asString(value: unknown): string {
	return typeof value === "string" ? value : "";
}

function asNumber(value: unknown): number {
	return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function errorMessage(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}
