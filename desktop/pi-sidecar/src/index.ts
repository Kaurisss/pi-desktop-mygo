import * as readline from "node:readline";
import type { BridgeEvent, RequestMessage, ResponseMessage } from "./protocol.js";
import { PiRouter } from "./router.js";

// Keep raw stdout exclusively for JSONL bridge traffic; redirect console.* to stderr
// so extensions or SDK diagnostics can never corrupt the protocol stream.
const rawStdoutWrite = process.stdout.write.bind(process.stdout);
const writeJsonLine = (payload: ResponseMessage | BridgeEvent): void => {
	rawStdoutWrite(JSON.stringify(payload) + "\n");
};

const writeStderr = (...args: unknown[]) => {
	process.stderr.write(args.map((a) => (typeof a === "string" ? a : JSON.stringify(a))).join(" ") + "\n");
};
console.log = writeStderr;
console.info = writeStderr;
console.warn = writeStderr;
console.error = writeStderr;

async function main(): Promise<void> {
	const router = new PiRouter((event) => writeJsonLine(event));
	await router.init();

	const rl = readline.createInterface({
		input: process.stdin,
		crlfDelay: Infinity,
	});

	const inFlight = new Set<Promise<void>>();
	let closing = false;

	const shutdown = async () => {
		if (closing) return;
		closing = true;
		if (inFlight.size > 0) {
			await Promise.allSettled(Array.from(inFlight));
		}
		await router.dispose();
		process.exit(0);
	};

	rl.on("line", (line) => {
		const trimmed = line.trim();
		if (!trimmed) return;
		let msg: RequestMessage;
		try {
			msg = JSON.parse(trimmed) as RequestMessage;
		} catch (err) {
			writeJsonLine({
				event: "bridge_error",
				error: `Invalid JSON request: ${err instanceof Error ? err.message : String(err)}`,
				fatal: false,
			});
			return;
		}
		if (typeof msg.id !== "number" || typeof msg.method !== "string") {
			return;
		}
		const task = router
			.handle(msg.method, msg.params)
			.then((result) => {
				writeJsonLine({ id: msg.id, result });
			})
			.catch((err) => {
				writeJsonLine({
					id: msg.id,
					error: err instanceof Error ? err.message : String(err),
				});
			})
			.finally(() => {
				inFlight.delete(task);
			});
		inFlight.add(task);
	});

	rl.on("close", () => {
		void shutdown();
	});
	process.on("SIGINT", () => {
		void shutdown();
	});
	process.on("SIGTERM", () => {
		void shutdown();
	});
}

main().catch((err) => {
	writeJsonLine({
		event: "bridge_error",
		error: err instanceof Error ? err.stack || err.message : String(err),
		fatal: true,
	});
	process.exit(1);
});
