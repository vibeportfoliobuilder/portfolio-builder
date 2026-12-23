// pb-secrets-guard.ts - OpenCode's copy of .claude/hooks/secrets-guard.py: before a tool writes,
// edits, patches or runs a command, its text goes to scripts/secrets-scan.py, and a hit stops the
// call with the scanner's reason (never the value). For a `git commit` the staged diff is scanned
// too. OpenCode loads every file in .opencode/plugins/ on its own; opencode.jsonc notes it.
// It fails open on its own errors (no python3, a crash, a timeout) and closed on a hit.
import { spawnSync } from "node:child_process"
import { basename, isAbsolute, join, normalize, relative } from "node:path"

const TIMEOUT_MS = 20_000
const GIT_COMMIT = /\bgit\b[^;&|\n]*\scommit\b/

// secretHome is a path where a secret is meant to live: .env, .env.* or under data/secrets/.
function secretHome(root: string, path: string): boolean {
  if (!path) return false
  const p = normalize(isAbsolute(path) ? path : join(root, path))
  const base = basename(p)
  if (base === ".env" || (base.startsWith(".env.") && base !== ".env.example")) return true
  const rel = relative(root, p).split("\\").join("/")
  return rel === "data/secrets" || rel.startsWith("data/secrets/")
}

// scan returns the scanner's "blocked: ..." lines, [] when clean, or null when the scanner failed.
function scan(root: string, text: string, label: string, diff = false): string[] | null {
  const args = ["-I", join(root, "scripts", "secrets-scan.py"), "--root", root, "--label", label]
  if (diff) args.push("--diff")
  const r = spawnSync("python3", args, { input: text, timeout: TIMEOUT_MS, encoding: "utf-8" })
  if (r.error || r.status === null) return null
  if (r.status === 0) return []
  // Python's own exit 2 (a script it cannot open) has no "blocked:" line: the scanner failed.
  const lines = (r.stderr || "").split("\n").filter((l) => l.startsWith("blocked:"))
  return r.status === 2 && lines.length ? lines : null
}

function stagedDiff(cwd: string): string | null {
  const r = spawnSync("git", ["diff", "--cached", "--no-color", "--no-ext-diff", "-U0"], { cwd, timeout: TIMEOUT_MS, encoding: "utf-8" })
  return r.status === 0 ? r.stdout : null
}

// texts are the strings a call would write or run, whatever the tool names its arguments.
function texts(args: Record<string, unknown>): string[] {
  const out: string[] = []
  for (const [k, v] of Object.entries(args ?? {})) {
    if (/^(filePath|file_path|path|oldString|old_string)$/.test(k)) continue
    if (typeof v === "string" && v) out.push(v)
    else if (Array.isArray(v)) for (const e of v) if (e && typeof e === "object") out.push(...texts(e as Record<string, unknown>))
  }
  return out
}

export const PbSecretsGuard = async ({ directory, worktree }: { directory?: string; worktree?: string }) => {
  const root = worktree || directory || process.cwd()
  return {
    "tool.execute.before": async (input: { tool: string }, output: { args: Record<string, unknown> }) => {
      const tool = (input?.tool || "").toLowerCase()
      if (!/^(write|edit|multiedit|patch|apply_patch|bash)$/.test(tool)) return
      const args = output?.args ?? {}
      const path = String(args.filePath ?? args.file_path ?? args.path ?? "")
      if (tool !== "bash" && secretHome(root, path)) return
      const found: string[] = []
      try {
        for (const t of texts(args)) {
          // A patch's text is a diff: only its added lines count, so removing a secret is allowed.
          const hits = scan(root, t, tool === "bash" ? "the command" : basename(path) || tool, /patch/.test(tool))
          if (hits) found.push(...hits)
        }
        const cmd = typeof args.command === "string" ? args.command : ""
        if (tool === "bash" && GIT_COMMIT.test(cmd)) {
          const diff = stagedDiff(root)
          const hits = diff === null ? null : scan(root, diff, "the commit", true)
          if (hits) found.push(...hits)
        }
      } catch {
        return // fail open: a broken guard never blocks the session
      }
      if (found.length) {
        throw new Error([...new Set(found)].join("; ") + ". Remove it, or keep it in .env or data/secrets/ and refer to it by name.")
      }
    },
  }
}
