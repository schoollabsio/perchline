// delegate.ts — Perchline's operator→operator handoff extension. Registered only for
// operators that declare delegate_targets.
//
// Registers a `delegate` tool the operator can call. The tool POSTs to Perchline's
// /v2/operators/{id}/delegate route, which records the run with trigger
// "delegate" (an operator → operator invoke). The whitelist is enforced in the
// tool itself, before any request is sent.
//
// Reads:
//   PERCHLINE_BASE_URL          — Perchline server base URL (e.g. http://127.0.0.1:8080)
//   PERCHLINE_DELEGATE_TARGETS  — comma list of allowed target operator ids
//   PERCHLINE_API_TOKEN         — shared API token the server accepts (Bearer)
//
// The extension is plain Node, embedded by Perchline (see tools/embed.go) so it
// ships inside the binary — the same mechanism as deno_run.ts.

import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { Type } from "typebox";

function allowedTargets(): string[] {
  const raw = process.env.PERCHLINE_DELEGATE_TARGETS ?? "";
  return raw
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

export default function (pi: ExtensionAPI) {
  pi.registerTool({
    name: "delegate",
    label: "Delegate",
    promptSnippet: "Hand a task to another Perchline operator",
    description: `Hand a task to another Perchline operator (operator → operator invoke). Allowed targets for this run: ${allowedTargets().join(", ") || "(none)"}. Write the input as a self-contained task for the target. The target runs independently; you get back its run id — its own run record shows its outcome.`,
    parameters: Type.Object({
      operator_id: Type.String({
        description: "Target operator id (must be in the allowed-targets list)",
      }),
      input: Type.String({
        description: "Self-contained task description for the target operator",
      }),
    }),
    async execute(_toolCallId, params: { operator_id: string; input: string }) {
      const allowed = allowedTargets();
      if (allowed.length === 0) {
        throw new Error("no delegate targets are configured for this operator");
      }
      const target = (params.operator_id ?? "").trim();
      if (!allowed.includes(target)) {
        throw new Error(
          `operator "${target}" is not an allowed delegate target (allowed: ${allowed.join(", ")})`,
        );
      }
      const input = (params.input ?? "").trim();
      if (input === "") {
        throw new Error("input is required — write a self-contained task for the target operator");
      }
      const base = (process.env.PERCHLINE_BASE_URL ?? "").replace(/\/+$/, "");
      if (base === "") {
        throw new Error("PERCHLINE_BASE_URL is not set — the delegate route is unreachable");
      }
      // The server rejects an unauthenticated request, so the credential travels
      // the same way it does for every other client of the API.
      const token = (process.env.PERCHLINE_API_TOKEN ?? "").trim();
      if (token === "") {
        throw new Error("PERCHLINE_API_TOKEN is not set — the delegate route requires an API token");
      }
      const res = await fetch(`${base}/v2/operators/${encodeURIComponent(target)}/delegate`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Accept: "application/json",
          Authorization: `Bearer ${token}`,
        },
        body: JSON.stringify({ input }),
      });
      const text = await res.text();
      if (!res.ok) {
        throw new Error(`delegate to "${target}" failed: HTTP ${res.status}: ${text.slice(0, 300)}`);
      }
      let runID = "";
      try {
        const parsed = JSON.parse(text);
        if (typeof parsed?.run_id === "string") runID = parsed.run_id;
      } catch {
        // body was non-JSON; the request still succeeded — report without the id
      }
      return {
        content: [
          {
            type: "text",
            text: `delegated to "${target}" (run id: ${runID || "(unknown)"})`,
          },
        ],
      };
    },
  });
}
