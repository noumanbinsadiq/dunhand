# Changelog

## 0.1.0 — developer preview (unreleased)

- First public preview for macOS + Google Chrome.
- Stdio MCP server with six tools: `browser_read`, `browser_act`, `browser_tabs`, `screenshot`, `run_command`, `activity_log`.
- Chrome extension (MV3) that works only inside a background "Dunhand" tab group.
- Native macOS approval dialog for state-changing actions; per-site and per-folder allowances.
- Hard block list, kill switch (`dunhand stop` / `dunhand resume`), local JSONL activity log.
- Claude Desktop bundle (`dist/dunhand.mcpb`) and Claude plugin layout (`.claude-plugin/plugin.json`, `.mcp.json`).
- Pre-release security review: approval dialogs never cut a request short (too-long requests are refused) and show
  hidden whitespace and invisible characters; non-ASCII and odd numeric host names refused; browser steps re-check
  the approved site in the extension; no typing when focus is in an embedded frame; whole-screen screenshots ask;
  "Allow for this folder" not offered for `/` or the home folder; typed text no longer logged; step results marked
  untrusted; native host checks the caller's extension id.
