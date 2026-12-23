# mcp-file-tools (Claude Code and Codex plugin)

Installs the [`mcp-file-tools`](https://github.com/dimitar-grigorov/mcp-file-tools) MCP server:
file operations on text that isn't UTF-8, keeping each file's encoding, BOM and line endings.
Install and update commands are in the
[main README](https://github.com/dimitar-grigorov/mcp-file-tools#installation).

## Bundled skill

`skills/fixing-text-encodings/` is for diagnosing mojibake and auditing or bulk-converting a
legacy codebase. The client loads it when a task matches.

## Encoding guard

Claude Code only. `hooks/hooks.json` stops built-in Read, Edit and Write on a workspace file
that is not UTF-8 and names the matching tool here. UTF-8, UTF-16LE with a BOM (the built-in
tools handle both) and binary files pass untouched. It looks at the first 8 MB of a file.
`MCP_FILE_TOOLS_GUARD=off` disables it.

## How it works

In Claude Code `.mcp.json` declares one MCP server (`file-tools`) launched as
`node ${CLAUDE_PLUGIN_ROOT}/bin/run.js`. On first launch the script downloads the
pinned release binary for your OS/arch, verifies its SHA-256 against the release
`checksums.txt`, caches it, then hands stdio to it. Later launches reuse the cache.
When the pinned release cannot be downloaded, the newest cached one starts; a wrong checksum
stops the start.

In Codex `.codex-plugin/plugin.json` does the same. Codex has no variable for the plugin folder in
this format, so its entry finds `bin/run.js` in the Codex plugin cache. It also passes on only the
environment variables listed in `env_vars`, so a new `MCP_*` variable has to be added there.

## Requirements

Node.js 18+ on your PATH, which neither Claude Code nor Codex brings along. If the server shows
as not connected, check `node --version` first. Without Node,
[register the binary](https://github.com/dimitar-grigorov/mcp-file-tools/blob/main/docs/INSTALL.md)
instead.
