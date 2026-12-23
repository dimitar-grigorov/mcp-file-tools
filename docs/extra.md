# Settings in detail

For a server that is already [installed](INSTALL.md).

- [Which folders the server can reach](#which-folders-the-server-can-reach)
- [Environment variables](#environment-variables)
- [Auto-approving tools in Claude Code](#auto-approving-tools-in-claude-code)
- [Pinning the encodings](#pinning-the-encodings)
- [Legacy teams (pre-2.0.0 behaviour)](#legacy-teams-pre-200-behaviour)

## Which folders the server can reach

The folder arguments of the server, `args` in a config file, as many as you need. Without them it takes `MCP_FILE_TOOLS_ALLOWED_DIRS`,
and without that the folder it was started in, unless that is a drive root or your home
directory: name those explicitly. Clients that still speak the MCP roots protocol add their
roots on top. Paths are resolved before the check, so a symlink or Windows junction that
points outside is rejected.

To add a folder later, run `claude mcp remove file-tools` and `claude mcp add` again with the
full list (the same with `codex`), or edit `args` in the config file. With a plugin,
set `MCP_FILE_TOOLS_ALLOWED_DIRS`; it replaces the open folder, so list that one too.

## Environment variables

The [variables](../README.md#configuration) go in the `env` block of the server's entry:

```json
"env": { "MCP_DEFAULT_ENCODING": "cp1251" }
```

With `claude mcp add` and `codex mcp add`, pass `--env NAME=value` before the `--`. The
plugins have no entry of yours to edit and read them from the environment Claude Code or Codex
runs in.

## Auto-approving tools in Claude Code

To skip the permission prompt for this server's tools, add a rule with `/permissions`, or
choose **Always allow** on a prompt. By hand, rules go in one of:

| File | Applies to | Committed |
|---|---|---|
| `.claude/settings.local.json` | you, this project | no, Claude Code gitignores it |
| `.claude/settings.json` | everyone on this project | yes |
| `~/.claude/settings.json` | all your projects | no |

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

The prefix is the server name as the client registered it:

| Install | Prefix |
|---|---|
| Claude Code plugin | `mcp__plugin_mcp-file-tools_file-tools__` |
| `claude mcp add file-tools ...` | `mcp__file-tools__` |

A rule with the wrong prefix matches nothing and fails quietly: you just keep getting
prompts. The exact name is in the permission prompt itself and in `/mcp`.

- An `allow` rule takes a glob only in the tool position, after a literal
  `mcp__<server>__`: `mcp__file-tools__*` and `mcp__file-tools__read_*` are fine,
  `mcp__file*__read_text_file` is not. `ask` and `deny` rules accept wildcards anywhere.
- No parentheses. The `Bash(git *)` syntax does not carry over to MCP tools.
- If your Claude Code version rejects the wildcard, list the tools one by one, as
  `<prefix><tool>`.
- A match resolves ahead of the auto mode classifier too, and is the only way a tool runs
  in `dontAsk`; only `bypassPermissions` ignores allow rules
  ([modes](https://code.claude.com/docs/en/permission-modes)).

## Pinning the encodings

Detection is a guess, and guesses have blind spots: Spanish CP1252 like `MÓDULO
FÍSICAMENTE ÚNICO` is plausible GBK, since every uppercase accent before an ASCII letter is a
valid hanzi pair, so it reads back as Chinese and edits fail with *"gbk cannot represent
2 characters"*. If you know what the repo contains, say so:

```json
"env": { "MCP_DETECTION_CANDIDATES": "utf-8,windows-1252" }
```

A BOM still wins. A guess inside the list keeps its confidence; one outside it is dropped
and the listed encoding that reads most like text takes over, list order breaking ties. A
file that fits none of them is read as the default and reported as an **ODD ENCODING**
in `read_text_file`'s hint, so a stray file gets said out loud rather than
guessed at. Unlisted encodings stop appearing in `detect_encoding`'s `candidates` too. UTF-16/32 are named only by a BOM
or the structural classifier, so listing them cannot make them a catch-all.

## Legacy teams (pre-2.0.0 behaviour)

Before 2.0.0 new files defaulted to `cp1251`; they now default to `utf-8`. Existing files
are unaffected, since their encoding is detected and preserved, so this only matters if your
team **creates** new non-UTF-8 files, e.g. new Delphi units with Cyrillic literals. To keep
the old behaviour:

```json
"env": { "MCP_DEFAULT_ENCODING": "cp1251" }
```

Commit that in the legacy repo's `.mcp.json` rather than setting it per machine, and
everyone working in that repo gets the right default with no local setup.

**Delphi 2007 and older** read UTF-8 only when it carries a BOM, so a UTF-8 file without one
is silently treated as ANSI. Set `cp1251` (or your own ANSI code page) for such a repo and
new Cyrillic literals land in the encoding the IDE expects. Files that already exist keep
their own encoding either way, and no tool adds a BOM to them.
