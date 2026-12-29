# Settings in detail

For a server that is already [installed](INSTALL.md).

## Which folders the server can reach

The server's folder arguments, `args` in a config file. Without them it takes
`MCP_FILE_TOOLS_ALLOWED_DIRS`, and without that the folder it was started in, unless that is a
drive root or your home directory. Clients that still speak the MCP roots protocol add their
roots on top. A symlink or Windows junction that points outside is rejected.

To add a folder later, edit `args`, or remove the server and add it again with the full list.
With a plugin, set `MCP_FILE_TOOLS_ALLOWED_DIRS`; it replaces the open folder, so list that
one too. In Codex, `--cd` changes the folder, but `--add-dir` does not reach the server.

## Environment variables

All optional:

| Variable | What it does | Default |
|----------|--------------|---------|
| `MCP_DEFAULT_ENCODING` | Encoding of **new** files written without one. Existing files keep theirs. | `utf-8` |
| `MCP_DEFAULT_LINE_ENDINGS` | Line endings of **new** files: `crlf` or `lf`. Existing files keep theirs. | unset |
| `MCP_DETECTION_CANDIDATES` | The encodings detection may answer, in priority order, such as `utf-8,windows-1252`. | unset (any) |
| `MCP_FILE_TOOLS_ALLOWED_DIRS` | Folders the server may reach, separated by `;` on Windows and `:` elsewhere. Folder arguments override it. | unset |
| `MCP_FILE_TOOLS_NO_CWD_FALLBACK` | Set to stop the server from taking the folder it was started in. | unset |
| `MCP_NO_UPDATE_CHECK` | `1` turns off the [update check](INSTALL.md#update). | unset |
| `MCP_FILE_TOOLS_GUARD` | `off` stops the Claude Code plugin from blocking the built-in Read, Edit and Write on files that are not UTF-8. | on |
| `MCP_LOG_LEVEL` | How much the server writes to stderr: `debug`, `info`, `warn` or `error`. | `info` |

For a server you registered yourself they go in the `env` block of its entry:

```json
"env": { "MCP_DEFAULT_ENCODING": "cp1251" }
```

With `claude mcp add` and `codex mcp add`, pass `--env NAME=value` after the server name,
before the `--`. For the Claude Code plugin use `env` in `~/.claude/settings.json`, or in the
project's `.claude/settings.json` for one repo; for the Codex plugin, the environment Codex
runs in.

## Auto-approving tools in Claude Code

Choose **Yes, and don't ask again** on a prompt, add a rule with `/permissions`, or write it in
`~/.claude/settings.json` (all your projects), `.claude/settings.json` (this project, committed)
or `.claude/settings.local.json` (only you; add it to `.gitignore` if you create it by hand).

Everything, with the two destructive tools still behind a prompt (`ask` and `deny` win over
`allow`):

```json
{
  "permissions": {
    "allow": ["mcp__plugin_mcp-file-tools_file-tools__*"],
    "ask": [
      "mcp__plugin_mcp-file-tools_file-tools__delete_file",
      "mcp__plugin_mcp-file-tools_file-tools__move_file"
    ]
  }
}
```

For a server added with `claude mcp add file-tools ...` the prefix is `mcp__file-tools__`. A
rule with the wrong prefix does nothing; the permission prompt shows the exact name. In an
`allow` rule, `*` works only after `mcp__<server>__`, and a rule with parentheses is skipped.

## Auto-approving tools in Codex

Reading, searching, `copy_file` and `create_directory` run without a prompt. The other writing
tools ask, even for a dry run; choose **Always allow**. `codex exec` cannot ask, so it refuses
them until `~/.codex/config.toml` allows them:

```toml
[plugins."mcp-file-tools@mcp-file-tools".mcp_servers.file-tools]
default_tools_approval_mode = "approve"
tools.delete_file.approval_mode = "prompt"
tools.move_file.approval_mode = "prompt"
```

For a server added with `codex mcp add` the table is `[mcp_servers.file-tools]`. Do not use that
one with the plugin: Codex then refuses to start.

The Codex sandbox does not cover MCP servers: these tools write even in `read-only` mode,
within the folders the server can reach.

## Pinning the encodings

Detection is a guess, and guesses have blind spots: Spanish CP1252 like `MÓDULO
FÍSICAMENTE ÚNICO` is plausible GBK, since every uppercase accent before an ASCII letter is a
valid hanzi pair, so it reads back as Chinese and edits fail with *"gbk cannot represent
2 characters"*. If you know what the repo contains, say so:

```json
"env": { "MCP_DETECTION_CANDIDATES": "utf-8,windows-1252" }
```

A BOM still wins. A guess outside the list is dropped and the listed encoding that reads most
like text takes over, list order breaking ties. A file that fits none of them is read as the
default and reported as an **ODD ENCODING** in `read_text_file`'s hint. `detect_encoding` no
longer names unlisted encodings in `candidates`. UTF-16/32 are recognised only by a BOM or
their byte pattern, so listing them does not make them a catch-all.

## Legacy teams (pre-2.0.0 behaviour)

Before 2.0.0 new files defaulted to `cp1251`; they now default to `utf-8`. Existing files keep
their encoding, so this matters only if your team **creates** non-UTF-8 files, such as new
Delphi units with Cyrillic literals. To keep the old behaviour, set
`MCP_DEFAULT_ENCODING=cp1251` in a file you commit, so everyone gets it:

- **Claude Code:** `env` in `.claude/settings.json` for the plugin, in `.mcp.json` for a
  registered binary.
- **Codex:** `.codex/config.toml`, for a downloaded binary. It works once the project is
  trusted, and takes the place of the plugin there:

```toml
[mcp_servers.file-tools]
command = "mcp-file-tools"  # on the PATH, or its full path
env.MCP_DEFAULT_ENCODING = "cp1251"
```

Nothing in Codex stops the built-in tools on such files, so add to `AGENTS.md`:
"Files here are CP1251. Read, search and edit them with the file-tools MCP tools, never with
apply_patch or shell commands."

**Delphi 2007 and older** read UTF-8 only when it carries a BOM and silently treat the rest as
ANSI. With `cp1251` (or your own ANSI code page) as the default, new Cyrillic literals land in
the encoding the IDE expects. An existing file without a BOM does not get one unless you ask.
