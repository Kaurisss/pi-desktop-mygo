import type {
	SessionEntry,
	SessionInfo,
} from "@earendil-works/pi-coding-agent";
import type {
	DetailEvent,
	DetailMessage,
	SessionDetail,
	SessionSummary,
} from "./protocol.js";

export function formatModelKey(provider: string | undefined, modelId: string | undefined): string {
	if (!modelId) return "";
	if (provider && !modelId.startsWith(`${provider}/`)) {
		return `${provider}/${modelId}`;
	}
	return modelId;
}

export function parseModelKey(key: string): { provider?: string; modelId: string } {
	const trimmed = key.trim();
	const slash = trimmed.indexOf("/");
	if (slash > 0 && slash < trimmed.length - 1) {
		return {
			provider: trimmed.slice(0, slash),
			modelId: trimmed.slice(slash + 1),
		};
	}
	return { modelId: trimmed };
}

export function extractToolText(result: unknown): string {
	if (result == null) return "";
	if (typeof result === "string") return result;
	if (typeof result === "object") {
		const record = result as Record<string, unknown>;
		if (Array.isArray(record.content)) {
			const parts: string[] = [];
			for (const block of record.content) {
				if (block && typeof block === "object") {
					const b = block as Record<string, unknown>;
					if (b.type === "text" && typeof b.text === "string") {
						parts.push(b.text);
					}
				}
			}
			if (parts.length > 0) {
				return parts.join("\n");
			}
		}
		const details = record.details as Record<string, unknown> | undefined;
		if (details && typeof details.diff === "string" && details.diff.trim() !== "") {
			return details.diff;
		}
		if (typeof record.message === "string") {
			return record.message;
		}
		try {
			return JSON.stringify(result, null, 2);
		} catch {
			return String(result);
		}
	}
	return String(result);
}

/**
 * Normalize Pi tool arguments so the desktop UI's Diff & tool card renderers
 * recognize `edit` (oldText -> old_string, newText -> new_string), `write`, `read`, `bash`.
 */
export function normalizeToolArgs(toolName: string, rawArgs: unknown): Record<string, unknown> {
	if (!rawArgs || typeof rawArgs !== "object" || Array.isArray(rawArgs)) {
		return {};
	}
	const args: Record<string, unknown> = { ...(rawArgs as Record<string, unknown>) };
	if (toolName === "edit") {
		if (typeof args.oldText === "string" && typeof args.old_string !== "string") {
			args.old_string = args.oldText;
		}
		if (typeof args.newText === "string" && typeof args.new_string !== "string") {
			args.new_string = args.newText;
		}
	}
	return args;
}

export function extractUserText(content: unknown): string {
	if (typeof content === "string") return content;
	if (Array.isArray(content)) {
		const parts: string[] = [];
		for (const block of content) {
			if (block && typeof block === "object") {
				const b = block as Record<string, unknown>;
				if (b.type === "text" && typeof b.text === "string") {
					parts.push(b.text);
				}
			}
		}
		return parts.join("\n");
	}
	return "";
}

export function sessionInfoToSummary(
	info: SessionInfo,
	pinned: boolean,
	model = "",
	provider = "",
): SessionSummary {
	const customTitle = Boolean(info.name && info.name.trim() !== "");
	const firstLine = (info.firstMessage || "").split(/\r?\n/)[0]?.trim() || "";
	const title = customTitle
		? info.name!.trim()
		: firstLine
			? firstLine.slice(0, 72)
			: "新建任务";
	return {
		session_id: info.id,
		title,
		workspace: info.cwd || "",
		provider,
		model,
		status: "idle",
		created_at: info.created.toISOString(),
		updated_at: info.modified.toISOString(),
		pinned,
		custom_title: customTitle,
		session_file: info.path,
		message_count: info.messageCount,
	};
}

/**
 * Convert a Pi session's active branch entries into the desktop feed Detail payload.
 * Preserves `entry_id` on user messages so the UI can trigger Pi `fork(entryId)`.
 */
export function branchEntriesToDetail(
	summary: SessionSummary,
	entries: SessionEntry[],
): SessionDetail {
	const messages: DetailMessage[] = [];
	const events: DetailEvent[] = [];
	let seq = 1;

	for (const entry of entries) {
		if (entry.type === "compaction") {
			events.push({
				seq: seq++,
				type: "context_compacted",
				timestamp: entry.timestamp,
				data: { summary: entry.summary, tokensBefore: entry.tokensBefore },
			});
			continue;
		}
		if (entry.type === "branch_summary") {
			messages.push({
				role: "user",
				entry_id: entry.id,
				content: [{ type: "text", text: `<system-reminder>分支摘要：${entry.summary}</system-reminder>` }],
			});
			continue;
		}
		if (entry.type === "custom_message" && entry.display) {
			const text = extractUserText(entry.content);
			if (text) {
				messages.push({
					role: "user",
					entry_id: entry.id,
					content: [{ type: "text", text: `<system-reminder>${text}</system-reminder>` }],
				});
			}
			continue;
		}
		if (entry.type !== "message") continue;

		const msg = entry.message as unknown as Record<string, unknown>;
		const role = typeof msg.role === "string" ? msg.role : "";

		if (role === "user") {
			const blocks: Array<Record<string, unknown>> = [];
			const text = extractUserText(msg.content);
			if (text) {
				blocks.push({ type: "text", text });
			}
			if (Array.isArray(msg.content)) {
				let imgIdx = 0;
				for (const part of msg.content) {
					if (part && typeof part === "object") {
						const p = part as Record<string, unknown>;
						if (p.type === "image") {
							imgIdx++;
							blocks.push({
								type: "media",
								asset_id: `${summary.session_id}:${entry.id}-img-${imgIdx}`,
								kind: "image",
								name: `image-${imgIdx}.png`,
								mime_type: typeof p.mimeType === "string" ? p.mimeType : "image/png",
								size: typeof p.data === "string" ? Math.floor((p.data.length * 3) / 4) : 1,
							});
						}
					}
				}
			}
			if (blocks.length > 0) {
				messages.push({ role: "user", entry_id: entry.id, content: blocks });
			}
			continue;
		}

		if (role === "assistant") {
			const content = Array.isArray(msg.content) ? msg.content : [];
			const blocks: Array<Record<string, unknown>> = [];
			const textParts: string[] = [];
			const reasoningParts: string[] = [];
			const toolCallIds: string[] = [];
			const toolCalls: string[] = [];

			for (const part of content) {
				if (!part || typeof part !== "object") continue;
				const p = part as Record<string, unknown>;
				if (p.type === "thinking" && typeof p.thinking === "string") {
					reasoningParts.push(p.thinking);
				} else if (p.type === "text" && typeof p.text === "string") {
					textParts.push(p.text);
					blocks.push({ type: "text", text: p.text });
				} else if (p.type === "toolCall") {
					const callId = typeof p.id === "string" ? p.id : `call-${seq}`;
					const toolName = typeof p.name === "string" ? p.name : "tool";
					const toolArgs = normalizeToolArgs(toolName, p.arguments);
					toolCallIds.push(callId);
					toolCalls.push(toolName);
					blocks.push({
						type: "tool_use",
						id: callId,
						name: toolName,
						input: toolArgs,
					});
					events.push({
						seq: seq++,
						type: "tool_call_start",
						timestamp: entry.timestamp,
						data: {
							call_id: callId,
							name: toolName,
							arguments: toolArgs,
						},
					});
				}
			}

			if (reasoningParts.length > 0 || textParts.length > 0 || toolCallIds.length > 0) {
				events.push({
					seq: seq++,
					type: "assistant_message",
					timestamp: entry.timestamp,
					data: {
						text: textParts.join(""),
						reasoning: reasoningParts.join("\n"),
						tool_call_ids: toolCallIds,
						tool_calls: toolCalls,
					},
				});
			}

			if (blocks.length > 0) {
				messages.push({ role: "assistant", entry_id: entry.id, content: blocks });
			}
			continue;
		}

		if (role === "toolResult") {
			const callId = typeof msg.toolCallId === "string" ? msg.toolCallId : "";
			const toolName = typeof msg.toolName === "string" ? msg.toolName : "";
			const isError = Boolean(msg.isError);
			const output = extractToolText({ content: msg.content, details: msg.details });
			if (callId) {
				messages.push({
					role: "user",
					content: [
						{
							type: "tool_result",
							tool_use_id: callId,
							content: output,
							is_error: isError,
						},
					],
				});
				events.push({
					seq: seq++,
					type: "tool_call_result",
					timestamp: entry.timestamp,
					data: {
						call_id: callId,
						name: toolName,
						success: !isError,
						output_detail: output,
						error: isError ? output : "",
					},
				});
			}
			continue;
		}

		if (role === "bashExecution") {
			const command = typeof msg.command === "string" ? msg.command : "";
			const output = typeof msg.output === "string" ? msg.output : "";
			const exitCode = typeof msg.exitCode === "number" ? msg.exitCode : 0;
			const callId = `bash-${entry.id}`;
			messages.push({
				role: "assistant",
				entry_id: entry.id,
				content: [{ type: "tool_use", id: callId, name: "bash", input: { command } }],
			});
			events.push({
				seq: seq++,
				type: "tool_call_result",
				timestamp: entry.timestamp,
				data: {
					call_id: callId,
					name: "bash",
					success: exitCode === 0 && !msg.cancelled,
					output_detail: output,
					error: exitCode !== 0 ? `exit code ${exitCode}` : "",
				},
			});
		}
	}

	return {
		summary,
		messageOffset: 0,
		cursor: null,
		messages,
		events,
	};
}
