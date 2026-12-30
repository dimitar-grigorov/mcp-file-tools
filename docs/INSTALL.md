# Installation details

The two commands for Claude Code and Codex are in the [README](../README.md#installation).
Folders, settings and permissions are in [extra.md](extra.md).

- [Plugin notes](#plugin-notes)
- [Claude Code in VS Code](#claude-code-in-vs-code)
- [Download the binary](#download-the-binary)
- [With Go](#with-go)
- [Claude Code without the plugin](#claude-code-without-the-plugin)
- [Codex without the plugin](#codex-without-the-plugin)
- [GitHub Copilot CLI](#github-copilot-cli)
- [Gemini and Antigravity CLI](#gemini-and-antigravity-cli)
- [Claude Desktop, Grok Build (Cursor), VS Code](#claude-desktop-grok-build-cursor-vs-code)
- [Update](#update)
- [Coming from a manual install](#coming-from-a-manual-install)
- [Uninstall](#uninstall)

## Plugin notes

The plugin is a Node script. On first start it downloads the release binary for your system
(about 12 MB) and checks its SHA-256. In Codex the first message may have no file tools until
that is done. If a newer version cannot be downloaded, the last one starts.

Without Node.js 18+ on your PATH the server shows as not connected in `/mcp`.

Claude Code before 2.1.292 needs two commands:
`claude plugin marketplace add dimitar-grigorov/mcp-file-tools`, then
`claude plugin install mcp-file-tools@mcp-file-tools`.

## Claude Code in VS Code

Type `/plugin install mcp-file-tools --marketplace dimitar-grigorov/mcp-file-tools` and choose
**Install for you**. One install serves the terminal, the extension and the desktop app.

In an extension before 2.1.353, type `/plugins`, add `dimitar-grigorov/mcp-file-tools` on the
**Marketplaces** tab, then click **Install** on the **Plugins** tab.

## Download the binary

Without a plugin, the client starts a binary that you download once.

| Platform | Release asset | Suggested path |
|----------|---------------|----------------|
| Windows x64 | `mcp-file-tools_windows_amd64.exe` | `%LOCALAPPDATA%\Programs\mcp-file-tools\mcp-file-tools.exe` |
| Windows ARM64 | `mcp-file-tools_windows_arm64.exe` | same |
| Linux x64 | `mcp-file-tools_linux_amd64` | `~/.local/bin/mcp-file-tools` |
| Linux ARM64 | `mcp-file-tools_linux_arm64` | same |
| macOS Apple silicon | `mcp-file-tools_darwin_arm64` | same |
| macOS Intel | `mcp-file-tools_darwin_amd64` | same |

Windows (PowerShell, not CMD):

```powershell
mkdir -Force "$env:LOCALAPPDATA\Programs\mcp-file-tools"
iwr "https://github.com/dimitar-grigorov/mcp-file-tools/releases/latest/download/mcp-file-tools_windows_amd64.exe" -OutFile "$env:LOCALAPPDATA\Programs\mcp-file-tools\mcp-file-tools.exe"
```

Linux / macOS (swap in the asset name from the table):

```bash
mkdir -p ~/.local/bin
curl -fL "https://github.com/dimitar-grigorov/mcp-file-tools/releases/latest/download/mcp-file-tools_linux_amd64" -o ~/.local/bin/mcp-file-tools
chmod +x ~/.local/bin/mcp-file-tools
```

Each release has a `checksums.txt` with the SHA-256 of every asset.

## With Go

Needs Go 1.27+. The same command updates it.

```bash
go install github.com/dimitar-grigorov/mcp-file-tools/v4/cmd/mcp-file-tools@latest
```

Register the binary, with the folders it may reach (on Windows the file ends in `.exe`):

```bash
claude mcp add --scope user file-tools -- "$(go env GOPATH)/bin/mcp-file-tools" ~/Projects
codex mcp add file-tools -- "$(go env GOPATH)/bin/mcp-file-tools" ~/Projects
```

## Claude Code without the plugin

For a machine without Node.js, or for folders outside the one you have open:

```powershell
# Windows (PowerShell)
claude mcp add --scope user file-tools -- "$env:LOCALAPPDATA\Programs\mcp-file-tools\mcp-file-tools.exe" "C:\Projects"

# Linux / macOS
claude mcp add --scope user file-tools -- ~/.local/bin/mcp-file-tools ~/Projects
```

The VS Code extension uses the same registration. For a team, commit a `.mcp.json` in the
project root; without `args` the server reaches the project. On Linux and macOS the command is
`${HOME}/.local/bin/mcp-file-tools`.

```json
{
  "mcpServers": {
    "file-tools": { "command": "${LOCALAPPDATA}\\Programs\\mcp-file-tools\\mcp-file-tools.exe" }
  }
}
```

## Codex without the plugin

For a machine without Node.js, or for the Codex IDE extension, where OpenAI does not support
plugins. The CLI, the app and the IDE extension share this registration:

```powershell
# Windows (PowerShell)
codex mcp add file-tools -- "$env:LOCALAPPDATA\Programs\mcp-file-tools\mcp-file-tools.exe"

# Linux / macOS
codex mcp add file-tools -- ~/.local/bin/mcp-file-tools
```

The server reaches the folder you start Codex in, or the folders you add to the command.

## GitHub Copilot CLI

[Download the binary](#download-the-binary), then register it:

```powershell
# Windows (PowerShell)
copilot mcp add file-tools -- "$env:LOCALAPPDATA\Programs\mcp-file-tools\mcp-file-tools.exe"

# Linux / macOS
copilot mcp add file-tools -- ~/.local/bin/mcp-file-tools
```

The server reaches the folder you start Copilot in, or the folders you add to the command. Do not
install the plugin there: Copilot does not tell a plugin which project is open
([copilot-cli#4234](https://github.com/github/copilot-cli/issues/4234)).

<a id="gemini-cli"></a>

## Gemini and Antigravity CLI

```bash
gemini mcp add --scope user file-tools ~/.local/bin/mcp-file-tools ~/Projects
agy mcp add file-tools ~/.local/bin/mcp-file-tools ~/Projects
```

`agy` is Antigravity CLI, which replaced Gemini CLI for personal Google accounts. On Windows
give the full path to the `.exe`.

<a id="claude-desktop-cursor-vs-code"></a>

## Claude Desktop, Grok Build (Cursor), VS Code

Add the server to the client's config file and restart the client:

| Client | File |
|---|---|
| Claude Desktop | **Settings > Developer > Edit config** shows it |
| Grok Build (formerly Cursor) | `~/.cursor/mcp.json` |
| VS Code (Copilot) | `~/.copilot/mcp-config.json`; add `"tools": ["*"]` to the entry |

```json
{
  "mcpServers": {
    "file-tools": {
      "command": "C:\\Users\\YOUR_NAME\\AppData\\Local\\Programs\\mcp-file-tools\\mcp-file-tools.exe",
      "args": ["D:\\Projects", "C:\\Users\\YOUR_NAME\\Documents"]
    }
  }
}
```

On macOS and Linux give the full path of the binary too; `~` is not expanded here.

## Update

The server checks for a newer release and says so in a tool response, with the steps for your
install.

- **Claude Code plugin:** `claude plugin update mcp-file-tools@mcp-file-tools`, then a new
  session. For automatic updates run `/plugin` in a terminal session, open **Marketplaces**,
  select `mcp-file-tools` and turn auto-update on.
- **Codex plugin:** updates by itself when Codex starts, unless a short `codex exec` ends first.
  At once: `codex plugin marketplace upgrade mcp-file-tools`, then a new session.
- **Downloaded binary:** close every client that uses it (the file is locked while it runs)
  and repeat the [download](#download-the-binary). The registration stays valid.
- **Go:** run the same `go install` command again.
- **Docker:** rebuild the image from the new release with `--build-arg VERSION=<its number>`;
  without the argument the server does not check for updates.

The check asks `api.github.com` for the latest release, at most every 30 minutes; when an
update exists it also reads that release's `CHANGELOG.md` from `raw.githubusercontent.com`.
`MCP_NO_UPDATE_CHECK=1` turns it off.

## Coming from a manual install

Remove the registration, then install the plugin:

```bash
claude mcp remove file-tools
claude plugin install mcp-file-tools --marketplace dimitar-grigorov/mcp-file-tools
```

For Codex: `codex mcp remove file-tools`, then the [plugin commands](../README.md#codex).
Delete the old binary once `/mcp` shows the plugin connected.

Permission rules need the new names, see [Claude Code](extra.md#auto-approving-tools-in-claude-code)
and [Codex](extra.md#auto-approving-tools-in-codex).

## Uninstall

```bash
# Plugins. The marketplace has to go too, or Codex keeps asking GitHub for updates.
claude plugin marketplace remove mcp-file-tools
codex plugin remove mcp-file-tools@mcp-file-tools
codex plugin marketplace remove mcp-file-tools

# A binary you registered
claude mcp remove file-tools
codex mcp remove file-tools
```

Then delete that binary and the `mcp-file-tools` folder in `~/.cache`, on Windows also in
`%LOCALAPPDATA%`, on macOS in `~/Library/Caches`.
