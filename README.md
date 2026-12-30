<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/header-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/header-light.svg">
    <img alt="MCP File Tools" src="docs/assets/header-light.svg" width="480">
  </picture>
</h1>

<div align="center">

[![Release](https://img.shields.io/github/v/release/dimitar-grigorov/mcp-file-tools)](https://github.com/dimitar-grigorov/mcp-file-tools/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/dimitar-grigorov/mcp-file-tools/total)](https://github.com/dimitar-grigorov/mcp-file-tools/releases)
[![Test](https://github.com/dimitar-grigorov/mcp-file-tools/actions/workflows/test.yml/badge.svg)](https://github.com/dimitar-grigorov/mcp-file-tools/actions/workflows/test.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/dimitar-grigorov/mcp-file-tools/badge)](https://scorecard.dev/viewer/?uri=github.com/dimitar-grigorov/mcp-file-tools)
[![Glama score](https://glama.ai/mcp/servers/dimitar-grigorov/mcp-file-tools/badges/score.svg)](https://glama.ai/mcp/servers/dimitar-grigorov/mcp-file-tools)
[![License: GPL-3.0](https://img.shields.io/github/license/dimitar-grigorov/mcp-file-tools)](LICENSE)

</div>

Claude Code and Codex see `����` instead of letters in files saved in an old encoding, such as
`Windows-1251`, `Windows-1252`, `ISO-8859-1`, `GBK`, `Big5`, `Shift_JIS` or `EUC-KR`. They miss
those words when they search, and they refuse to edit the file. With this plugin they read,
search and edit it like any other, and the encoding stays as it was.
[45 encodings](#supported-encodings) in all.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/compare-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/compare-light.svg">
    <img alt="Asked to rename Телефон to Контакт in a Windows-1251 file, Claude Code or Codex does not find the word. With mcp-file-tools it is renamed." src="docs/assets/compare-light.svg" width="520">
  </picture>
</p>

## Installation

Needs [Node.js](https://nodejs.org) 18 or newer.

<a id="claude-code-plugin-recommended"></a>

### Claude Code

```bash
claude plugin install mcp-file-tools --marketplace dimitar-grigorov/mcp-file-tools
```

<a id="codex"></a>

### Codex

```bash
codex plugin marketplace add dimitar-grigorov/mcp-file-tools
codex plugin add mcp-file-tools@mcp-file-tools
```

Then start a new session and ask as you always do; there are no commands to learn. The plugin
reaches the folder you have open, or the one you start the agent in.

<a id="updating-the-plugin"></a><a id="updating"></a><a id="update"></a><a id="coming-from-a-manual-install"></a><a id="with-go"></a><a id="other-clients"></a>

### [Other ways to install, update, uninstall](docs/INSTALL.md)

- **Editors and desktop:** [Claude Code in VS Code](docs/INSTALL.md#claude-code-in-vs-code),
  [Codex IDE extension](docs/INSTALL.md#codex-without-the-plugin),
  [Claude Desktop, Grok Build (Cursor), VS Code Copilot](docs/INSTALL.md#claude-desktop-grok-build-cursor-vs-code)
- **Terminal:** [GitHub Copilot CLI](docs/INSTALL.md#github-copilot-cli),
  [Gemini and Antigravity CLI](docs/INSTALL.md#gemini-and-antigravity-cli)
- **Without Node.js:** [download the binary](docs/INSTALL.md#download-the-binary) or
  [use Go](docs/INSTALL.md#with-go)
- **Update:** `claude plugin update mcp-file-tools@mcp-file-tools` in Claude Code; Codex does it by itself
  when it starts. [Other installs](docs/INSTALL.md#update)
- **Remove:** [the plugin or the binary](docs/INSTALL.md#uninstall), or
  [move from a manual install to the plugin](docs/INSTALL.md#coming-from-a-manual-install)

## Do I need it?

Yes, if one of these looks familiar:

- Claude Code answers `File is not valid UTF-8`, or Codex `invalid utf-8 sequence`.
- The agent shows `����`, or a text like `Äîêóìåíò` (mojibake).
- It says that a word is nowhere in the project, and you can see the word in your editor.

It happens with Delphi and C++Builder, VB6, classic ASP, old PHP, INI files, and C code with
Chinese, Japanese or Korean comments. `Téléphone`, `电话`, `電話` and `전화` go missing the same way
as `Телефон`.

If all your files are UTF-8, you don't need this. If nothing else depends on the old encoding,
convert the files once; the plugin can do that too and keep a backup. It is meant for files that
have to stay as they are, because an old compiler, another program or a colleague expects them so.

## Usage

Ask in plain words:

- "Rename Телефон to Контакт in all files"
- "Which files here are not UTF-8?"
- "report.txt shows strange letters. Find out why and fix it, with a backup"
- "Convert MainForm.dfm from CP1251 to UTF-8 and keep a backup"

An agent can still pick its own search and miss such files. Then tell it to use file-tools. For a
whole project, write that in `CLAUDE.md` or `AGENTS.md`:
[an example](docs/extra.md#legacy-teams-pre-200-behaviour). In Claude Code the plugin also stops
the built-in Read, Edit and Write on such a file and names the right tool; Codex has no such stop.

To get fewer permission prompts, allow the tools once in
[Claude Code](docs/extra.md#auto-approving-tools-in-claude-code) or
[Codex](docs/extra.md#auto-approving-tools-in-codex).

## What it does with your files

- It runs on your computer and reaches only the folders it was given. A link that points outside
  them is refused. [Which folders](docs/extra.md#which-folders-the-server-can-reach)
- It sends your files nowhere. What the agent reads goes to the agent's model, as with any file it
  opens. The plugin itself contacts only GitHub: to download the program, checked by SHA-256, and
  to look for a new version, which `MCP_NO_UPDATE_CHECK=1` turns off.
- A change that the encoding cannot hold is refused, with the letters named, and nothing is
  written.
- Detection is a guess. When it is unsure it says so and names the other candidates, and you can
  [tell it which encodings you use](docs/extra.md#pinning-the-encodings).
- The code is tested on Windows, Linux and macOS, and every release can be
  [traced to its source](SECURITY.md#verifying-a-release). What changed is in the
  [changelog](CHANGELOG.md).

[A recorded run](docs/assets/demo.svg) with Claude Code 2.1.357, shell tools off: the same request
changed 1 of 4 files without the plugin and 4 of 4 with it. One run each.

## Tools

20 tools. Parameters and examples are in [TOOLS.md](docs/TOOLS.md).

| For | Tools |
|---|---|
| Finding | [`grep_text_files`](docs/TOOLS.md#grep_text_files), [`search_files`](docs/TOOLS.md#search_files), [`tree`](docs/TOOLS.md#tree), [`list_directory`](docs/TOOLS.md#list_directory) |
| Reading | [`read_text_file`](docs/TOOLS.md#read_text_file), [`read_multiple_files`](docs/TOOLS.md#read_multiple_files), [`get_file_info`](docs/TOOLS.md#get_file_info) |
| Changing | [`edit_file`](docs/TOOLS.md#edit_file), [`write_file`](docs/TOOLS.md#write_file) |
| Encodings, BOM, line endings | [`detect_encoding`](docs/TOOLS.md#detect_encoding), [`convert_encoding`](docs/TOOLS.md#convert_encoding), [`manage_bom`](docs/TOOLS.md#manage_bom), [`manage_line_endings`](docs/TOOLS.md#manage_line_endings), [`list_encodings`](docs/TOOLS.md#list_encodings) |
| Files and folders | [`copy_file`](docs/TOOLS.md#copy_file), [`move_file`](docs/TOOLS.md#move_file), [`delete_file`](docs/TOOLS.md#delete_file), [`create_directory`](docs/TOOLS.md#create_directory) |
| The server itself | [`list_allowed_directories`](docs/TOOLS.md#list_allowed_directories), [`check_for_updates`](docs/TOOLS.md#check_for_updates) |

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
guesses MacRoman, the DOS pages except CP866, or the rarer ISO tables, and finds UTF-32 only by
its BOM: name those explicitly.

## Configuration

<a id="pinning-the-encodings"></a><a id="legacy-teams-pre-200-behaviour"></a>

It works without settings. Two are worth knowing:

- Detection guesses wrong: [name the encodings](docs/extra.md#pinning-the-encodings) your project
  uses.
- You create new files in an old encoding, such as Delphi units: change the
  [default for new files](docs/extra.md#legacy-teams-pre-200-behaviour).

The rest are in [extra.md](docs/extra.md#environment-variables).

## Contributing

**If it fits the scope and works, it gets merged.** Send the PR without asking first: no CLA, no
style review, and one-line fixes count. [CONTRIBUTING.md](CONTRIBUTING.md) has the details.

Not writing the fix yourself?
[Open an issue](https://github.com/dimitar-grigorov/mcp-file-tools/issues) with the file, its
encoding, and what the tool did. A way out of an allowed folder goes to
[SECURITY.md](SECURITY.md), privately.

## Forking

Forks are welcome. If you distribute one, GPL-3.0 asks you to keep the [license](LICENSE) and the
copyright notices, to say what you changed and when, and to give the source to everyone who gets
the binary. Please also name this project as the original and give your fork its own name. Fixed
something? A PR saves you the merge conflicts and puts your name on the commit.

## Credits

Ideas that started in someone else's fork or PR and were reimplemented here:

- [@skyispainted](https://github.com/skyispainted) - GBK/GB18030, JSON-string array args, `edit_file` retry hint
- [@haobiao](https://github.com/haobiao) - GBK/GB18030, independently
- [Hugo Rosário](https://github.com/WTC-ZoneSoft) - merging MCP roots with CLI allowed dirs
- [@zoster81](https://github.com/zoster81) - UTF-16 line endings and grep, path containment fixes, write durability, BOM policy, ordered concurrency
- [Mario Rial](https://github.com/seguridadea1) - pinning detection to known encodings, multi-pattern grep
- [@Ivan-DM](https://github.com/Ivan-DM) - the tool list in Cline with LM Studio

A PR gets your name on the commit instead of this list.

## License

GPL-3.0 - see [LICENSE](LICENSE)

Copyright (C) 2026 Dimitar Grigorov. Free software, distributed WITHOUT ANY WARRANTY.

[![MCP Registry](https://img.shields.io/badge/MCP-Registry-blue)](https://registry.modelcontextprotocol.io/?search=mcp-file-tools)
