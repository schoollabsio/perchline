// deno_run.ts — Perchline's single pi extension (a Node/jiti module for pi's
// extension system, not a Deno module).
//
// Registers a `run_code` tool the agent can call. The agent writes
// general-purpose TypeScript/JavaScript; Perchline spawns Deno with the agent's
// declared `--allow-*` permissions (injected via env vars Perchline sets when it
// spawns pi). The same file works for every agent; the permission set is
// injected, not baked in.
//
// Reads:
//   PERCHLINE_DENO_FLAGS    — Deno flags, e.g. "--allow-net=host:443 --allow-read=/path"
//   PERCHLINE_IMPORTS       — comma list of name=file:///... import entries
//   PERCHLINE_DENO_BINARY   — deno binary path (default "deno")
//   PERCHLINE_DENO_TIMEOUT_MS — per-script timeout (default 60000)

import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { Type } from "typebox";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

function parseList(env: string | undefined): string[] {
  if (!env) return [];
  return env.split(",").map((s) => s.trim()).filter(Boolean);
}

function importFlag(entries: string[]): string[] {
  const flags: string[] = [];
  for (const e of entries) {
    const eq = e.indexOf("=");
    if (eq > 0) {
      flags.push(`--allow-import=${e.slice(eq + 1)}`);
    }
  }
  return flags;
}

export default function (pi: ExtensionAPI) {
  pi.registerTool({
    name: "run_code",
    label: "Run Code",
    promptSnippet: "Execute TypeScript/JavaScript code in a Deno sandbox",
    description: `Execute TypeScript/JavaScript code in a sandboxed Deno runtime.

Allowed network: ${
      parseList(process.env.PERCHLINE_DENO_FLAGS)
        .filter((f) => f.startsWith("--allow-net"))
        .join(",") || "(none)"
    }.
Return results via console.log(); the captured stdout is returned to you.
If a permission error occurs, the error message tells you what was denied —
adapt your code to the granted permissions.`,
    parameters: Type.Object({
      code: Type.String({
        description: "TypeScript/JavaScript code to execute",
      }),
    }),
    async execute(_toolCallId, params: { code: string }, signal, onUpdate) {
      onUpdate?.({ content: [{ type: "text", text: "Running code…" }] });

      const dir = mkdtempSync(join(tmpdir(), "perchline-code-"));
      const scriptPath = join(dir, "agent.ts");
      writeFileSync(scriptPath, params.code, "utf8");

      const denoBinary = process.env.PERCHLINE_DENO_BINARY || "deno";
      const flags = parseList(process.env.PERCHLINE_DENO_FLAGS);
      const imports = importFlag(parseList(process.env.PERCHLINE_IMPORTS));
      const timeout = parseInt(
        process.env.PERCHLINE_DENO_TIMEOUT_MS || "60000",
        10,
      );

      const result = await pi.exec(
        denoBinary,
        ["run", "--quiet", "--no-check", ...flags, ...imports, scriptPath],
        { signal, timeout },
      );

      if (result.code !== 0) {
        throw new Error(
          `Code execution failed (exit ${result.code}):\n${result.stderr}`,
        );
      }
      return { content: [{ type: "text", text: result.stdout }] };
    },
  });
}