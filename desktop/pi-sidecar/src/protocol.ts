export const PROTOCOL_VERSION = 3;
export const MIN_CLIENT_PROTOCOL = 3;

export interface RequestMessage {
	id: number;
	method: string;
	params?: Record<string, unknown>;
}

export interface ResponseMessage {
	id: number;
	result?: unknown;
	error?: string;
}

export interface BridgeEvent {
	event: string;
	runId?: string;
	clientKey?: string;
	sessionId?: string;
	text?: string;
	error?: string;
	fatal?: boolean;
	item?: unknown;
	request?: unknown;
	result?: unknown;
	usage?: unknown;
}

export interface SessionSummary {
	session_id: string;
	title: string;
	workspace: string;
	provider: string;
	model: string;
	status: string;
	created_at: string;
	updated_at: string;
	pinned: boolean;
	custom_title: boolean;
	session_file?: string;
	message_count?: number;
}

export interface ModelCapabilities {
	images: boolean;
	pdf: boolean;
	audio: boolean;
	video: boolean;
}

export interface ModelInfo {
	id: string;
	name: string;
	modelId: string;
	provider: string;
	available: boolean;
	supportsEffort: boolean;
	contextWindow: number;
	capabilities: ModelCapabilities;
}

export interface CommandInfo {
	name: string;
	usage: string;
	summary: string;
	source?: string;
}

export interface UsageInfo {
	input_tokens: number;
	output_tokens: number;
	cache_read_tokens: number;
	cache_write_tokens: number;
	available: boolean;
}

export interface UsageSample {
	round: number;
	input: number;
	output: number;
	cached: number;
	available: boolean;
	seconds?: number;
	generationSeconds?: number;
	firstTokenSeconds?: number;
	tps?: number;
	costUsd?: number;
}

export interface StatisticsInfo {
	toolCalls: number;
	requests: number;
	modelSeconds: number;
	tps?: number;
	requestTps?: number;
	lastTps?: number;
	samples: UsageSample[];
	cost?: number;
}

export interface StatusEntry {
	key: string;
	text: string;
}

export interface WidgetEntry {
	key: string;
	lines: string[];
	placement?: string;
}

export interface SessionState {
	protocolVersion: number;
	runId: string;
	running: boolean;
	compacting: boolean;
	phase: string;
	model: string;
	provider: string;
	activeModel: string;
	defaultEffort: string;
	effort: string;
	availableEfforts: string[];
	commands: CommandInfo[];
	steeringMode: string;
	followUpMode: string;
	autoCompaction: boolean;
	sessionId: string;
	sessionFile: string;
	leafId: string;
	rounds: number;
	contextTokens: number;
	contextWindow: number;
	contextReserve?: number;
	branch: string;
	contextBreakdown: Record<string, number>;
	usage?: UsageInfo;
	statistics?: StatisticsInfo;
	statusItems?: StatusEntry[];
	widgets?: WidgetEntry[];
}

export interface ProviderAuthInfo {
	id: string;
	name: string;
	configured: boolean;
	source: string;
	label: string;
	isOAuth: boolean;
	hasApiKeyAuth: boolean;
	hasOAuthAuth: boolean;
	oauthLabel: string;
	modelCount: number;
}

export interface ExtensionInfo {
	name: string;
	path: string;
	source: string;
	tools: string[];
	commands: string[];
}

export interface SkillInfo {
	name: string;
	description: string;
	path: string;
	source: string;
}

export interface PromptTemplateInfo {
	name: string;
	description: string;
	path: string;
}

export interface ResourceDiagnosticInfo {
	type: string;
	message: string;
	path: string;
}

export interface PiResources {
	extensions: ExtensionInfo[];
	skills: SkillInfo[];
	prompts: PromptTemplateInfo[];
	contextFiles: string[];
	diagnostics: ResourceDiagnosticInfo[];
}

export interface PiConfig {
	agentDir: string;
	defaultProvider: string;
	defaultModel: string;
	autoCompaction: boolean;
	steeringMode: string;
	followUpMode: string;
	providers: ProviderAuthInfo[];
	resources: PiResources;
}

export interface AttachmentInfo {
	asset_id: string;
	kind: string;
	name: string;
	mime_type: string;
	size: number;
}

export interface QueuedPromptInfo {
	id: string;
	mode: "steer" | "followUp";
	text: string;
}

export interface DetailMessage {
	role: string;
	entry_id?: string;
	content: Array<Record<string, unknown>>;
}

export interface DetailEvent {
	seq: number;
	type: string;
	timestamp: string;
	data: Record<string, unknown>;
}

export interface SessionDetail {
	summary: SessionSummary;
	messageOffset: number;
	cursor: null;
	messages: DetailMessage[];
	events: DetailEvent[];
}

export interface ExtensionUIRequestPayload {
	id: string;
	method:
		| "select"
		| "confirm"
		| "input"
		| "editor"
		| "notify"
		| "setStatus"
		| "setWidget"
		| "setTitle"
		| "set_editor_text"
		| "openUrl"
		| "authProgress"
		| "closeDialog";
	title?: string;
	message?: string;
	placeholder?: string;
	prefill?: string;
	secret?: boolean;
	options?: Array<{ value: string; label: string; description?: string }>;
	url?: string;
	userCode?: string;
	notifyType?: "info" | "warning" | "error";
	statusKey?: string;
	statusText?: string;
	widgetKey?: string;
	widgetLines?: string[];
	widgetPlacement?: string;
	text?: string;
}
