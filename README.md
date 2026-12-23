<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/header-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/header-light.svg">
    <img alt="MCP File Tools" src="docs/assets/header-light.svg" width="560">
  </picture>
</h1>

<div align="center">

[![Release](https://img.shields.io/github/v/release/dimitar-grigorov/mcp-file-tools)](https://github.com/dimitar-grigorov/mcp-file-tools/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/dimitar-grigorov/mcp-file-tools/total)](https://github.com/dimitar-grigorov/mcp-file-tools/releases)
[![Test](https://github.com/dimitar-grigorov/mcp-file-tools/actions/workflows/test.yml/badge.svg)](https://github.com/dimitar-grigorov/mcp-file-tools/actions/workflows/test.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/dimitar-grigorov/mcp-file-tools/badge)](https://scorecard.dev/viewer/?uri=github.com/dimitar-grigorov/mcp-file-tools)
[![License: GPL-3.0](https://img.shields.io/github/license/dimitar-grigorov/mcp-file-tools)](LICENSE)
[![MCP Registry](https://img.shields.io/badge/MCP-Registry-blue)](https://registry.modelcontextprotocol.io/?search=mcp-file-tools)
[![Glama score](https://glama.ai/mcp/servers/dimitar-grigorov/mcp-file-tools/badges/score.svg)](https://glama.ai/mcp/servers/dimitar-grigorov/mcp-file-tools)

[Installation](#installation) · [Usage](#usage) · [Tools](#tools) · [Encodings](#supported-encodings) · [Configuration](#configuration)

</div>

The model sees `Настройки`, not `????` or `Íàñòðîéêè`.

MCP server for file operations on text that isn't UTF-8. It detects the encoding from the
file's bytes, hands the model UTF-8, and writes back in the original encoding with the BOM
and line endings intact.

<p align="center">
  <img src="docs/assets/demo.svg" width="860" alt="Claude Code gets the same rename prompt twice: without mcp-file-tools it changes 1 of 4 files, with it 4 of 4, still in Windows-1251.">
</p>

- **45 encodings, read and write:** Cyrillic (CP1251, KOI8-R/U, CP866/855), Windows-125x, ISO-8859-x, DOS code pages, MacRoman, UTF-16/UTF-32, CJK (GBK, Big5, Shift_JIS, EUC-JP/KR) ([full list](#supported-encodings))
- **Edit and search decode too:** `edit_file`, `grep_text_files` and `search_files`, not only read and write
- **Detection you can inspect:** `detect_encoding` reports the charset, a confidence score and any BOM
- **Sandboxed:** every path, symlink and junction targets included, is checked against the folders you allowed

**Built for:** Delphi/Pascal units with Cyrillic UI text, VB6 forms, legacy PHP/HTML with
localized content, and INI or data files whose encoding you can't tell from the filename.

```
User:  Read config.ini and change the title to "Настройки"
Agent: [read_text_file → cp1251 detected] → [edit_file → written back as cp1251]
```

## Installation

The plugins need [Node.js](https://nodejs.org) 18+ on your PATH.

<a id="claude-code-plugin-recommended"></a>

### Claude Code

```bash
claude plugin install mcp-file-tools --marketplace dimitar-grigorov/mcp-file-tools
```

In the VS Code extension, type
`/plugin install mcp-file-tools --marketplace dimitar-grigorov/mcp-file-tools` and choose
**Install for you**. One install serves the terminal, the extension and the desktop app.

Start a new session. The server reaches the folder you have open.

<a id="updating-the-plugin"></a>Update:

```bash
claude plugin update mcp-file-tools@mcp-file-tools
```

<a id="codex"></a>

### Codex

```bash
codex plugin marketplace add dimitar-grigorov/mcp-file-tools
codex plugin add mcp-file-tools@mcp-file-tools
```

Start a new session. The server reaches the folder you start Codex in.

> [!NOTE]
> OpenAI does not support plugins in the Codex IDE extension:
> [register the binary](docs/INSTALL.md#codex-without-the-plugin) there.

Codex updates the plugin by itself when it starts. To update at once:

```bash
codex plugin marketplace upgrade mcp-file-tools
```

### With Go

Needs Go 1.27+. The same command updates it.

```bash
go install github.com/dimitar-grigorov/mcp-file-tools/v4/cmd/mcp-file-tools@latest
```

Register the binary, with the folders it may reach (on Windows the file ends in `.exe`):

```bash
claude mcp add --scope user file-tools -- "$(go env GOPATH)/bin/mcp-file-tools" ~/Projects
codex mcp add file-tools -- "$(go env GOPATH)/bin/mcp-file-tools" ~/Projects
```

<a id="update"></a><a id="coming-from-a-manual-install"></a>

### Other clients

[docs/INSTALL.md](docs/INSTALL.md): Claude Desktop, Grok Build (formerly Cursor), VS Code
Copilot, Gemini and Antigravity CLI, a downloaded binary without Node or Go, updating and
uninstalling.

## Usage

Ask in plain words:

- "Read config.ini and detect its encoding"
- "Find every .pas file that is not UTF-8"
- "Convert MainForm.dfm from CP1251 to UTF-8 and keep a backup"

The server reaches only the folders it was given; a symlink or junction that points outside
is rejected. See [which folders](docs/extra.md#which-folders-the-server-can-reach), and
auto-approving tools in [Claude Code](docs/extra.md#auto-approving-tools-in-claude-code) or
[Codex](docs/extra.md#auto-approving-tools-in-codex) to stop the permission prompts.

## Tools

20 tools; every one that touches text content is encoding-aware. Parameters and examples are in
[TOOLS.md](docs/TOOLS.md).

- [`read_text_file`](docs/TOOLS.md#read_text_file) - Read a file, detecting its encoding
- [`read_multiple_files`](docs/TOOLS.md#read_multiple_files) - Read several files at once
- [`write_file`](docs/TOOLS.md#write_file) - Write a file in the encoding you choose
- [`edit_file`](docs/TOOLS.md#edit_file) - Replace text in place, with a diff preview and whitespace-flexible matching
- [`copy_file`](docs/TOOLS.md#copy_file) - Copy a file
- [`delete_file`](docs/TOOLS.md#delete_file) - Delete a file
- [`list_directory`](docs/TOOLS.md#list_directory) - List a folder, filtered by pattern
- [`tree`](docs/TOOLS.md#tree) - Compact folder tree, optionally with each file's encoding
- [`search_files`](docs/TOOLS.md#search_files) - Find files by name with glob patterns
- [`grep_text_files`](docs/TOOLS.md#grep_text_files) - Regex search in file contents, whatever the encoding
- [`detect_encoding`](docs/TOOLS.md#detect_encoding) - Detect the encoding, with a confidence score
- [`convert_encoding`](docs/TOOLS.md#convert_encoding) - Convert files between encodings
- [`manage_line_endings`](docs/TOOLS.md#manage_line_endings) - Detect or convert line endings (CRLF/LF/mixed)
- [`manage_bom`](docs/TOOLS.md#manage_bom) - Detect, strip or add a Unicode BOM
- [`list_encodings`](docs/TOOLS.md#list_encodings) - List the supported encodings and their aliases
- [`get_file_info`](docs/TOOLS.md#get_file_info) - Size, dates and other file or folder metadata
- [`create_directory`](docs/TOOLS.md#create_directory) - Create folders, parents included
- [`move_file`](docs/TOOLS.md#move_file) - Move or rename files and folders
- [`list_allowed_directories`](docs/TOOLS.md#list_allowed_directories) - Show the folders the server can reach
- [`check_for_updates`](docs/TOOLS.md#check_for_updates) - Check for a newer release

In Claude Code three [prompts](docs/TOOLS.md#prompts) come with it as user commands:
`audit_encodings`, `fix_mojibake`, `migrate_to_utf8`. Binary and media files are out of scope;
this is a text tool.

### Supported encodings

Every one below reads and writes. Name one with the `encoding` parameter, or leave it to
auto-detection.

| Script / region | Encodings |
|---|---|
| Unicode | UTF-8, UTF-16 LE/BE, UTF-32 LE/BE |
| Cyrillic | Windows-1251, KOI8-R, KOI8-U, CP866, CP855, ISO-8859-5, MacCyrillic |
| Western European | Windows-1252, ISO-8859-1, ISO-8859-15, MacRoman |
| Central European | Windows-1250, ISO-8859-2 |
| Greek | Windows-1253, ISO-8859-7 |
| Turkish | Windows-1254, ISO-8859-9 |
| Baltic and Nordic | Windows-1257, ISO-8859-4, ISO-8859-10, ISO-8859-13 |
| Hebrew, Arabic, Vietnamese, Thai | Windows-1255, 1256, 1258, 874, ISO-8859-6, ISO-8859-8 |
| Other Latin | ISO-8859-3, ISO-8859-14, ISO-8859-16 |
| DOS code pages | CP437, CP850, CP852 |
| Chinese | GBK, GB18030, Big5 |
| Japanese and Korean | Shift_JIS, EUC-JP, ISO-2022-JP, EUC-KR |

Common aliases work (`cp1251`, `latin1`, `gb2312`, `tis-620`, ...);
[`list_encodings`](docs/TOOLS.md#list_encodings) prints them all. Auto-detection never
guesses MacRoman, the DOS pages or the rarer ISO tables, and finds UTF-32 only by its BOM:
name those explicitly.

## Configuration

Environment variables, all optional:

| Variable | What it does | Default |
|----------|--------------|---------|
| `MCP_DEFAULT_ENCODING` | Encoding of **new** files written without one. Existing files keep theirs. | `utf-8` |
| `MCP_DEFAULT_LINE_ENDINGS` | Line endings of **new** files: `crlf` or `lf`. Existing files keep theirs. | unset |
| `MCP_DETECTION_CANDIDATES` | The encodings detection may answer, in priority order, such as `utf-8,windows-1252`. | unset (any) |
| `MCP_FILE_TOOLS_ALLOWED_DIRS` | Folders the server may reach, separated by `;` on Windows and `:` elsewhere. Folder arguments override it. | unset |
| `MCP_FILE_TOOLS_NO_CWD_FALLBACK` | Set to stop the server from taking the folder it was started in. | unset |
| `MCP_NO_UPDATE_CHECK` | `1` turns off the [update check](docs/INSTALL.md#update). | unset |

For the Claude Code plugin, put them under `env` in `~/.claude/settings.json`. The Codex plugin
reads them from the environment Codex runs in. For a binary you registered yourself,
[set them in its entry](docs/extra.md#environment-variables).

<a id="pinning-the-encodings"></a><a id="legacy-teams-pre-200-behaviour"></a>

> [!TIP]
> When detection guesses wrong, [pin the encodings](docs/extra.md#pinning-the-encodings) the repo
> uses. A team that creates new CP1251 files, such as Delphi units, should set the
> [default for new files](docs/extra.md#legacy-teams-pre-200-behaviour).

## Contributing

**If it fits the scope and works, it gets merged.** Send the PR without asking first: no CLA,
no style review, and one-line fixes count. `make test` and `make lint` passing is enough.
Not writing the fix yourself?
[Open an issue](https://github.com/dimitar-grigorov/mcp-file-tools/issues) with the file,
its encoding, and what the tool did.

Building, debugging and scope are in [CONTRIBUTING.md](CONTRIBUTING.md). A way out of an
allowed folder goes to [SECURITY.md](SECURITY.md), privately, not to an issue.

## Forking

Forks are welcome; that is what GPL-3.0 is for. If you distribute one (a public repo, a
release binary, a registry listing, a product), the license asks you to:

- **Keep GPL-3.0**, [LICENSE](LICENSE) and the copyright notices (§4, §5c)
- **Say what you changed** and when (§5a)
- **Give the source** to everyone who gets the binary (§6)

Removing the license or the notice, relicensing, or shipping only a binary breaks the
license and ends the rights it grants (§8). Unsure whether what you ship complies?
[Ask in an issue](https://github.com/dimitar-grigorov/mcp-file-tools/issues).

Beyond that, please keep a line such as *"Fork of
[mcp-file-tools](https://github.com/dimitar-grigorov/mcp-file-tools)"* so readers know where
it came from, and give your fork its own name, so its bugs don't land here. Fixed something?
A PR saves you the merge conflicts and puts your name on the commit.

## Credits

Ideas that started in someone else's fork or PR and were reimplemented here:

- [@skyispainted](https://github.com/skyispainted) - GBK/GB18030, JSON-string array args, `edit_file` retry hint
- [@haobiao](https://github.com/haobiao) - GBK/GB18030, independently
- [Hugo Rosário](https://github.com/WTC-ZoneSoft) - merging MCP roots with CLI allowed dirs
- [@zoster81](https://github.com/zoster81) - UTF-16 line endings and grep, path containment fixes, write durability, BOM policy, ordered concurrency
- [Mario Rial](https://github.com/seguridadea1) - pinning detection to known encodings, multi-pattern grep
- [@Ivan-DM](https://github.com/Ivan-DM)

A PR gets your name on the commit instead of this list.

## License

GPL-3.0 - see [LICENSE](LICENSE)

Copyright (C) 2026 Dimitar Grigorov. Free software, distributed WITHOUT ANY WARRANTY.
