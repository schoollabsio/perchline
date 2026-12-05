// deno_run.ts — ATC's single pi extension.
//
// Replaces bash as the agent's execution tool. The agent writes
// general-purpose TypeScript/JavaScript; ATC spawns Deno with the
// agent's declared `--allow-*` permissions (injected via env vars that
// ATC sets when it spawns pi). The same file works for every agent; the
// permission set is injected, not baked in.
//
// Reads:
//   ATC_DENO_FLAGS    — Deno flags, e.g. "--allow-net=host:443 --allow-read=/path"
//   ATC_IMPORTS       — comma list of name=file:///... import map entries
//   ATC_DENO_BINARY   — deno binary path (default "deno")
//   ATC_DENO_TIMEOUT_MS — per-script timeout (default 60000)
//   ATC_IMPORT_NAMES  — human-readable import names for the tool description

import { tool } from "pi-extension";
import { writeTempFile, exec } from "pi-extension/runtime";

function parseList(env: string | undefined): string[] {
  if (!env) return [];
  return env.split(",").map((s) => s.trim()).filter(Boolean);
}

function importFlag(entries: string[]): string[] {
  const flags: string[] = [];
  for (const e of entries) {
    const eq = e.indexOf("=");
    if (eq > 0) {
      const name = e.slice(0, eq);
      const url = e.slice(eq + 1);
      flags.push(`--allow-import=${url}`);
    }
  }
  return flags;
}

tool({
  name: "run_code",
  description: `Execute TypeScript/JavaScript code in a sandboxed Deno runtime.

Available: fetch(), File I/O (scoped), JSON, Math, Date, standard library.
Imported modules: ${process.env.ATC_IMPORT_NAMES || "(none)"}
Allowed network: ${parseList(process.env.ATC_DENO_FLAGS).filter((f) => f.startsWith("--allow-net")).join(",") || "(none)"}

Return results via console.log(); the captured stdout is returned to you.
If a permission error occurs, the error message tells you what was denied —
adapt your code to the granted permissions.`,
  parameters: {
    code: {
      type: "string",
      description: "TypeScript/JavaScript code to execute",
    },
  },
  handler: async (params: { code: string }) => {
    const scriptPath = await writeTempFile(params.code);

    const denoBinary = process.env.ATC_DENO_BINARY || "deno";
    const flags = parseList(process.env.ATC_DENO_FLAGS);
    const imports = importFlag(parseList(process.env.ATC_IMPORTS));
    const timeout = parseInt(process.env.ATC_DENO_TIMEOUT_MS || "60000", 10);

    const result = await exec({
      cmd: [
        denoBinary,
        "run",
        "--quiet",
        "--no-check",
        ...flags,
        ...imports,
        scriptPath,
      ],
      timeout,
      env: { ...process.env }, // Deno's --allow-env controls what the script sees
    });

    if (result.exitCode !== 0) {
      throw new Error(
        `Code execution failed (exit ${result.exitCode}):\n${result.stderr}`
      );
    }

    return result.stdout;
  },
});
