import { spawn } from "node:child_process";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import {
	type BashOperations,
	createBashTool,
} from "@earendil-works/pi-coding-agent";

function cyberpendaBashOperations(): BashOperations {
	return {
		exec: (command, cwd, { onData, signal, timeout, env }) =>
			new Promise((resolve, reject) => {
				const args = ["exec", "run", "--quiet", "--cwd", cwd];
				if (timeout && timeout > 0) {
					args.push("--timeout", String(Math.ceil(timeout)));
				}
				args.push("--", command);
				const child = spawn("pentestctl", args, {
					cwd,
					env,
					stdio: ["ignore", "pipe", "pipe"],
				});
				let forceKill: NodeJS.Timeout | undefined;
				const onAbort = () => {
					child.kill("SIGTERM");
					forceKill = setTimeout(() => child.kill("SIGKILL"), 5000);
				};
				signal?.addEventListener("abort", onAbort, { once: true });
				child.stdout.on("data", onData);
				child.stderr.on("data", onData);
				child.on("error", (error) => {
					if (forceKill) clearTimeout(forceKill);
					signal?.removeEventListener("abort", onAbort);
					reject(error);
				});
				child.on("close", (code) => {
					if (forceKill) clearTimeout(forceKill);
					signal?.removeEventListener("abort", onAbort);
					if (signal?.aborted) {
						reject(new Error("aborted"));
					} else if (timeout && code === 124) {
						reject(new Error(`timeout:${timeout}`));
					} else {
						resolve({ exitCode: code });
					}
				});
			}),
	};
}

export default function (pi: ExtensionAPI) {
	pi.registerTool(createBashTool(process.cwd(), { operations: cyberpendaBashOperations() }));
}
