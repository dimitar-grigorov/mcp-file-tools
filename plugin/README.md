# mcp-file-tools (Claude Code and Codex plugin)

Installs the [`mcp-file-tools`](https://github.com/dimitar-grigorov/mcp-file-tools) MCP server:
file operations on text that isn't UTF-8, keeping each file's encoding, BOM and line endings.
Install and update commands are in the
[main README](https://github.com/dimitar-grigorov/mcp-file-tools#installation).

## Bundled skill

`skills/fixing-text-encodings/` — diagnosing mojibake and auditing or bulk-converting a
legacy codebase. Claude loads it on demand when a task matches; it costs nothing until
then. Not needed for ordinary UTF-8 work.

## Encoding guard

`hooks/hooks.json` stops built-in Read, Edit and Write on a workspace file that is not
UTF-8 and names the matching tool here. UTF-8, UTF-16LE with a
BOM (the built-in tools handle both) and binary files pass untouched. It looks at the first 8 MB of a file.
`MCP_FILE_TOOLS_GUARD=off` disables it.

## How it works

In Claude Code `.mcp.json` declares one MCP server (`file-tools`) launched as
`node ${CLAUDE_PLUGIN_ROOT}/bin/run.js`. On first launch the script downloads the
pinned release binary for your OS/arch, verifies its SHA-256 against the release
`checksums.txt`, caches it, then hands stdio to it. Later launches reuse the cache.

No directory configuration is needed: the server allows the folder Claude Code was
started in. `MCP_FILE_TOOLS_ALLOWED_DIRS` replaces it with the folders you list.

In Codex `.codex-plugin/plugin.json` does the same. Codex has no variable for the plugin folder in
this format, so its entry finds `bin/run.js` in the Codex plugin cache. It also passes on only the
environment variables listed in `env_vars`, so a new `MCP_*` variable has to be added there. The
encoding guard is Claude Code only.

## Requirements

Node.js 18+ on your PATH, which neither Claude Code nor Codex brings along. If the server shows
as not connected, check `node --version` first. Without Node,
[register the binary](https://github.com/dimitar-grigorov/mcp-file-tools/blob/main/docs/INSTALL.md)
instead.
