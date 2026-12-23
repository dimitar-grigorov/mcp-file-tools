# Installation details

The short version for Claude Code, Codex and Go is in the [README](../README.md#installation).
Folders, settings and permissions are in [extra.md](extra.md).

- [Plugin notes](#plugin-notes)
- [Download the binary](#download-the-binary)
- [Claude Code without the plugin](#claude-code-without-the-plugin)
- [Codex without the plugin](#codex-without-the-plugin)
- [Gemini CLI](#gemini-cli)
- [Claude Desktop, Cursor, VS Code](#claude-desktop-cursor-vs-code)
- [Update](#update)
- [Coming from a manual install](#coming-from-a-manual-install)
- [Uninstall](#uninstall)

## Plugin notes

The plugin is a small Node script that downloads the release binary for your system on first
start and checks its SHA-256. Without Node.js 18+ on your PATH the server shows as not
connected; `/mcp` shows the state.

Claude Code before 2.1.292 has no `--marketplace` flag. Use two commands there, in a terminal
or as `/plugin ...` inside a session:

```bash
claude plugin marketplace add dimitar-grigorov/mcp-file-tools
claude plugin install mcp-file-tools@mcp-file-tools
```

VS Code can also open the install dialog from this address:

```text
vscode://anthropic.claude-code/install-plugin?plugin=mcp-file-tools&marketplace=dimitar-grigorov/mcp-file-tools
```

## Download the binary

Every client except the Claude Code and Codex plugins starts a binary that you download
once. It has no runtime dependencies.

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

## Claude Code without the plugin

For a machine without Node.js, or for folders outside the one you have open:

```powershell
# Windows
claude mcp add --scope user file-tools -- "$env:LOCALAPPDATA\Programs\mcp-file-tools\mcp-file-tools.exe" "C:\Projects"
```

```bash
# Linux / macOS
claude mcp add --scope user file-tools -- ~/.local/bin/mcp-file-tools ~/Projects
```

The Claude Code extension for VS Code and Cursor uses the same registration. To share it with
a team, commit a `.mcp.json` in the project root instead:

```json
{
  "mcpServers": {
    "file-tools": {
      "type": "stdio",
      "command": "C:\\Users\\YOUR_NAME\\AppData\\Local\\Programs\\mcp-file-tools\\mcp-file-tools.exe",
      "args": ["D:\\Projects", "D:\\Other\\Directory"]
    }
  }
}
```

## Codex without the plugin

For the Codex IDE extension, which does not load plugins, or a machine without Node.js. The
CLI, the app and the IDE extension share this registration:

```powershell
# Windows
codex mcp add file-tools -- "$env:LOCALAPPDATA\Programs\mcp-file-tools\mcp-file-tools.exe"
```

```bash
# Linux / macOS
codex mcp add file-tools -- ~/.local/bin/mcp-file-tools
```

Without a folder argument it reaches the folder you start Codex in; add folders at the end of
the command to reach others.

## Gemini CLI

```bash
gemini mcp add --scope user file-tools ~/.local/bin/mcp-file-tools ~/Projects
```

On Windows give the full path to the `.exe`. `gemini mcp list` shows whether it connected.

## Claude Desktop, Cursor, VS Code

Add the server to the client's config file and restart the client:

| Client | File |
|---|---|
| Claude Desktop, Windows | `%APPDATA%\Claude\claude_desktop_config.json` |
| Claude Desktop, macOS | `~/Library/Application Support/Claude/claude_desktop_config.json` |
| Cursor | `~/.cursor/mcp.json` |
| VS Code (Copilot) | `.vscode/mcp.json`, with `servers` in place of `mcpServers` |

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

On macOS and Linux the command is `/Users/YOUR_NAME/.local/bin/mcp-file-tools` or
`/home/YOUR_NAME/.local/bin/mcp-file-tools`; `~` is not expanded here.

## Update

The server checks for a newer release and says so in a tool response, with the steps for your
install.

- **Claude Code plugin:** the two commands in the
  [README](../README.md#updating-the-plugin), with the full `plugin@marketplace` id. For
  automatic updates run `/plugin` in a terminal session, open **Marketplaces**, select
  `mcp-file-tools` and turn auto-update on; it is off by default for third-party marketplaces.
- **Codex plugin:** `codex plugin marketplace upgrade mcp-file-tools`, then a new session.
- **Downloaded binary:** close every client that uses it (the file is locked while it runs)
  and repeat the [download](#download-the-binary). The registration stays valid.
- **Go:** run the same `go install` command again.
- **Docker:** rebuild the image from the new release with `--build-arg VERSION=<its number>`;
  without the argument the server does not check for updates.

The check asks `api.github.com` for the latest release, at most every 30 minutes; when an
update exists it also reads that release's `CHANGELOG.md` from `raw.githubusercontent.com`.
`MCP_NO_UPDATE_CHECK=1` turns it off.

## Coming from a manual install

Moving Claude Code from a registered binary to the plugin:

```bash
claude mcp remove file-tools
claude plugin install mcp-file-tools --marketplace dimitar-grigorov/mcp-file-tools
# Old binary, once /mcp shows the plugin connected:
#   Windows      Remove-Item "$env:LOCALAPPDATA\Programs\mcp-file-tools\mcp-file-tools.exe"
#   Linux/macOS  rm ~/.local/bin/mcp-file-tools
```

Tool names change too: `mcp__file-tools__*` becomes
`mcp__plugin_mcp-file-tools_file-tools__*`, so update your permission rules, see
[Auto-approving tools](extra.md#auto-approving-tools-in-claude-code).

## Uninstall

```bash
claude plugin uninstall mcp-file-tools   # the plugin
claude mcp remove file-tools             # a manual install in Claude Code
codex plugin remove mcp-file-tools@mcp-file-tools   # the Codex plugin
codex mcp remove file-tools              # a manual install in Codex
```

Then delete the binary, if you downloaded one.
