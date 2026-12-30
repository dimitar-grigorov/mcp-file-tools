# Changelog

Notable changes to `mcp-file-tools`. This file starts at 2.0.0; for earlier
versions see the [GitHub releases](https://github.com/dimitar-grigorov/mcp-file-tools/releases).

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [4.8.1] - 2026-12-30

- `edit_file` keeps the depth of nested lines when `oldText` differs from the file in whitespace. It used to pull them to the first line's indentation, turn an added tab into a space and leave blanks on empty lines. Lines the edit does not change now stay byte for byte.

## [4.8.0] - 2026-12-29

- The plugin installs in Codex too, see the [README](README.md#codex).
- **Security:** built with Go 1.27.5, which fixes four standard library vulnerabilities.
- Numbers sent as `2.0` are accepted again; 4.7.0 refused them.
- Parallel changes to one file no longer undo each other.
- On Windows a write waits briefly for a file another program holds open.
- `grep_text_files` reports a path it could not search instead of "0 matches".
- `move_file` can change only the case of a name on Windows and macOS.
- `convert_encoding` reports `changed` correctly for a batch.
- Plugin: the hook finds legacy text past the first 64 KB of a file, and also stops UTF-16BE and UTF-32, which the built-in tools cannot write.
- Plugin: two first starts at once on Windows no longer fail.
- **Behaviour change:** `grep_text_files` no longer ends a line at a lone CR, so its line numbers match `read_text_file`.
- `.gitignore` patterns ignore letter case on Windows and macOS, and a symlinked `.gitignore` is not read, as in git.
- A workspace on a network share (`file://server/share`) is allowed under its real path on Windows.
- "Access denied" names the allowed directories.
- A file whose name really has outer spaces or quotes is used as given: `report.txt ` no longer means `report.txt` when both exist.
- Named pipes no longer hang `tree` with `showEncoding`, `read_text_file` or `detect_encoding` on Linux and macOS.
- The hint to use the built-in tools no longer appears for pure ASCII files.
- More guessed parameter names work: `start_line`, `end_line`, `length` beside `offset`, `line_endings`, `target`, `action: "check"`.
- The update check works after `go install`, and in Docker when built with `--build-arg VERSION`.
- **Behaviour change:** a read-only file gets the same "STOP, ask the user" answer from `write_file`, `convert_encoding`, `manage_bom` and `manage_line_endings` as from `edit_file`, on Linux and macOS too, where they used to replace it.
- `write_file` into a missing folder says so and names `create_directory`.
- `edit_file` no longer counts a BOM as part of line 1, so a patch or an edit that starts there matches.
- `edit_file` refuses an explicit `encoding` that contradicts the file's BOM instead of writing single bytes under it.
- `copy_file`, `move_file` and the `.bak` of `convert_encoding` no longer replace a destination that appears during the call.
- `copy_file` refuses a FIFO or device instead of hanging.
- A rewrite or a copy keeps group write on Linux and macOS under umask 022.
- A cancelled batch `convert_encoding` reports the files it already converted.
- Plugin: when the pinned version cannot be downloaded, the newest one already on disk starts. A damaged binary is fetched again, once.
- Plugin: a failed start tells the client why, instead of only closing the connection.
- `list_allowed_directories` says why no folder is allowed, and how to add one in Claude Code and in Codex.
- The update notice reaches the model in Codex too, and says that Codex updates the plugin by itself.
- The update steps for the Claude Code plugin are one command.
- `mcp-file-tools --help` prints the usage instead of taking `--help` as a folder.

## [4.7.0] - 2026-12-05

- Shorter server instructions: the allowed-directories hint, which the error already carries, and the bug-report link are gone.
- **Security:** Windows paths naming an NTFS alternate data stream (`a.txt:Zone.Identifier`, `a.txt::$DATA`) are refused, so `delete_file` can no longer strip Mark-of-the-Web.
- Error results no longer carry an empty `structuredContent` (go-sdk 1.9.0), which read as a real `fileSizeBytes: 0` or `isFile: false`.
- **Files are streamed, not loaded whole.** A two-line read of a 100 MB file took up to 460 MB, now 2 MB; grep, `convert_encoding`, `manage_bom` and `manage_line_endings` likewise. `edit_file` holds twice the text instead of up to eight times the file.
- **Behaviour change:** a whole read of a file over 1 MB returns the first 100 KB with `truncated` and `nextOffset`. No tool refuses a file for its size; `MCP_MEMORY_THRESHOLD` is gone.
- **Behaviour change:** binary files are not text: `read_text_file` answers `binary: true`, `edit_file` refuses, grep counts them in `binaryFilesSkipped`.
- **Behaviour change:** `convert_encoding` refuses bytes invalid in the source encoding instead of writing U+FFFD.
- **Behaviour change:** grep cuts a returned line to 4096 bytes around the match.
- Every tool detects the encoding the same way, and reads the whole file when the samples are plain ASCII; `detect_encoding` without a `mode` answers the same.
- **Behaviour change:** `manage_line_endings` detect lists the first 1000 inconsistent lines and counts the rest in `inconsistentLinesOmitted`.
- `check_for_updates` lists what changed since your version in `changes`, read from `CHANGELOG.md` of the new release. A failed update check is now honoured for 30 minutes instead of retried on every call.
- `edit_file` asks to report a replacement count only after `replaceAll`, not after every multi-edit.

## [4.6.3] - 2026-11-23

- **Security:** built with Go 1.27.4 (GO-2026-6859).
- Tools without parameters send `"properties": {}`, so strict clients such as Cline with LM Studio accept the tool list.

## [4.6.2] - 2026-10-31

- `edit_file` refuses a file with bytes that do not decode (such as an odd UTF-16 tail) instead of writing them back as U+FFFD.

## [4.6.1] - 2026-10-31

- `edit_file` and `write_file` no longer add utf-8 text to a short legacy file whose encoding was not detected.
- Roots are asked only of a client that declares them, with a 5 s limit.

## [4.6.0] - 2026-10-31

- **Security:** built with Go 1.27.3 (GO-2026-6809).
- Plugin: a hook sends built-in Read/Edit/Write on a non-UTF-8 file to this server's tools.
  `MCP_FILE_TOOLS_GUARD=off` disables it.

## [4.5.2] - 2026-10-16

- **Security:** a sibling of an allowed directory passed as it when its name differed only by
  a trailing quote or a letter Windows folds differently (Kelvin sign).
- `delete_file` and `move_file` act on a symlink, not its target; `edit_file` patch hunks match
  whole lines; a failed `forceWritable` edit leaves the file read-only.
- Reading a legacy file is about a third faster.
- Fixed: `manage_bom` detect on an empty file, `manage_line_endings` `changed` on a file without
  line breaks, chunked detection of UTF-8 cut at a chunk edge, `.gitignore` `[!x]`.

## [4.5.1] - 2026-10-14

- Built with Go 1.27.2, which fixes eight standard-library vulnerabilities in net/http and crypto/tls.
- Releases ship one archive per platform: `.zip` for Windows, `.tar.gz` elsewhere.
- Detection no longer allocates per UTF-16 code unit; reading a multi-megabyte legacy file
  makes a few thousand allocations instead of millions.

## [4.5.0] - 2026-09-28

- **45 encodings**, 20 new: UTF-32, Big5, Shift_JIS, EUC-JP/KR, ISO-2022-JP, MacRoman, DOS
  code pages, the rest of ISO-8859. Only the multi-byte ones are guessed.
- **Detection answers only what it can decode** and reads past an ASCII head in every mode;
  a pin picks the candidate that reads best. HZ, and ISO-2022-JP without JIS, read as `ascii`.
- **`contentHash`** from `read_text_file` and `read_multiple_files`; `edit_file` and
  `write_file` take `expectedHash`.
- **`edit_file` says when bytes outside the edit change** (Shift_JIS, Big5, ISO-2022-JP).
- **`convert_encoding` never replaces an existing `.bak`**; a second run lost the original.
- **`manage_line_endings` converts UTF-32** and refuses a rewrite at the wrong width.
- **Guessed parameter names** map where the meaning is exact, and stringified values decode
  where the schema wants them. Other unknown names fail with the parameter list.
- **The update notice reaches the model**, once, in a tool result.
- Fixed: `patterns` alone failed validation, `-i: "true"` was dropped, JSON-looking text in
  a string parameter was decoded. `detect_encoding` candidates drop `supported`.

## [4.4.1] - 2026-09-10

- **`copy_file` dropped `idempotentHint: true`** — a repeat fails on the destination the
  first call created. Its description now says what the copy keeps.
- **Lint tooling moved into a `tools/` module** (staticcheck, govulncheck v1.8.0, actionlint)
  so Dependabot bumps the pins; CI gates on `gofmt -l`, which nothing caught before.
- **Requires Go 1.27.1**, matching the Docker builder. Bumped `x/text`, `x/sys`, `x/sync`
  and `codeql-action`.
- `read_text_file` no longer reopens a file for its BOM; `TOOLS.md` and `docs/PUBLISHING.md`
  corrected.

## [4.4.0] - 2026-09-02

- **`edit_file` collapsed a whole CRLF file to LF** if it held even one bare LF. Mixed now
  repairs to the dominant style. Thanks to [@igorzlatkov](https://github.com/igorzlatkov) (#24).
- **Sparse Cyrillic in a mostly-ASCII source read as a Latin codepage.** A Latin verdict is
  now checked against the high bytes.
- **A file read as UTF-8 only because detection gave up was advertised as plain UTF-8**, and
  the model sent to built-in tools that cannot read it.
- With `MCP_DETECTION_CANDIDATES` set, a file fitting none of them is reported as **ODD
  ENCODING** rather than read as the default in silence.

## [4.3.0] - 2026-08-19

- **Zero-config access was gone on Claude Code 2.1.232 and later** — those clients speak MCP
  2026-07-28, where SEP-2322 forbids the `roots/list` the plugin relied on. The server now
  derives its baseline from where it was started.
- **The plugin launcher swallowed `args`**, so directories set in `.mcp.json` never arrived.
- Added **`MCP_FILE_TOOLS_ALLOWED_DIRS`** and **`MCP_FILE_TOOLS_NO_CWD_FALLBACK`**.
- Resolution order is `args`, then the env var, then the working directory — which refuses a
  filesystem root or the home directory.

## [4.2.1] - 2026-08-15

- **`go install` silently served v1.8.1, not the current release.** The module path lacked
  the `/v4` suffix Go requires from v2 on, so the proxy ignored every tag since 2.0.0.
- **Releases carry build provenance** (`gh attestation verify`), plus `SECURITY.md` and
  weekly CodeQL and OpenSSF Scorecard runs.
- Every action pinned by commit SHA, both Docker images by digest.
- Go Report Card badge dropped — the service was sunset 2026-07-01.

## [4.2.0] - 2026-08-15

- **`MCP_DETECTION_CANDIDATES` pins what detection may answer**, in priority order. A BOM
  still wins; nothing fitting means no answer rather than a wrong one. Unset changes nothing.
- **`grep_text_files` takes `patterns`** — an array searched as one alternation, so a list of
  names is one call and one pass.
- Both reimplemented from [Mario Rial](https://github.com/seguridadea1)'s fork.

## [4.1.0] - 2026-08-14

- **Ranked encoding candidates when detection cannot decide** — `detect_encoding` returns
  `candidates`, and `read_text_file` and `convert_encoding` name them.
- **Progress notifications on a batch `convert_encoding`**, capped at 100 per call.
- **Server title, description, website and icon** (SEP-973).

## [4.0.0] - 2026-08-14

- **Built-in tool parameter names are accepted as aliases** — a call shaped like Claude
  Code's Read/Write/Edit/Grep is translated where semantics match exactly.
- **`{a,b}` glob alternatives** in search and grep patterns, which previously matched
  nothing, silently — as did `search_files` patterns with several `**`.
- **`write_file` and `edit_file` stripped the CRLFs from UTF-16 files**, and
  `grep_text_files` searched with a silently wrong decode on an unresolvable `encoding`.
- **`edit_file` no longer edits the first of several identical matches** — it fails with
  their line numbers; add context, or pass the new `replaceAll: true`.

## [3.4.1] - 2026-08-14

- **`edit_file` could stall for minutes on a failed edit** — finding the closest match was
  cubic in `oldText`. A 50-line block against a 2,000-line file: 5.6s → 4ms.
- **`read_text_file` and `grep_text_files` ignored `MCP_DEFAULT_ENCODING`** on an
  inconclusive detection. No change on the default `utf-8`.
- **`convert_encoding` converted on a detection it did not trust**, and a bad guess is
  unrecoverable. **Behaviour change:** confirm with `from`, or pass `allowLowConfidence`.

## [3.4.0] - 2026-08-14

- **MacCyrillic encoding** (`x-mac-cyrillic`) — 25 encodings total.
- **CP1251 files no longer come back garbled via a MacCyrillic guess**, and a read falling
  back to raw UTF-8 now says so.

## [3.3.0] - 2026-08-03

- **Update notices match how the server was installed**, and `check_for_updates` returns
  `installMethod`.
- **An allowed directory reached by an alias** (macOS `/var` → `/private/var`) or given as a
  Windows 8.3 short path no longer denies every path under it.
- **An empty client roots list revokes that client's earlier roots** instead of leaving them
  authorized for the life of the process. CLI args are unaffected.

## [3.2.0] - 2026-08-01

- **`edit_file` takes `similarity`** for bounded fuzzy matching and a one-file unified diff
  through `patch`; `grep_text_files` accepts `includes`/`excludes` arrays.
- **`read_text_file` takes `lineNumbers`**, off by default so a read → write round trip
  cannot bake numbers into a file.
- **Three MCP prompts**: `audit_encodings`, `fix_mojibake`, `migrate_to_utf8`.
- **`tree`, `search_files` and `grep_text_files` honour `.gitignore`.** **Behaviour change:**
  on by default; pass `respectGitignore: false` for the old behaviour.

## [3.1.0] - 2026-08-01

- **`search_files` and `list_directory` take `sortBy` and `reverse`** — with `mtime`/`size`
  the whole tree is ranked before `maxResults`.
- **`grep_text_files` gains `outputMode`**, plus `matchesOnly` and `offset`/`nextOffset`.
- **`convert_encoding` takes a batch and a dry run**, and a failed conversion names the
  characters that do not fit — character, code point, line and column.
- **`move_file` now sets `destructiveHint: true`** (a move removes the source).

## [3.0.0] - 2026-08-01

- **Removed — BREAKING: `directory_tree`** (use `tree`: same structure, ~85% fewer tokens,
  `excludePatterns` is spelled `exclude`), and `detect_line_endings`/`change_line_endings`
  merged into **`manage_line_endings`** with `action: "detect" | "convert"`.
- **`write_file` no longer leaves CRLF files with mixed line endings.** New `lineEndings`
  parameter. **Behaviour change:** no longer byte-verbatim by default — pass `"asis"`.
- **The plugin bundles a skill, `fixing-text-encodings`**, and reads and writes return a
  `hint` for mixed line endings and plain utf-8 files better served by built-in tools.
- **Upgraded to `modelcontextprotocol/go-sdk` v1.7.0** (MCP spec `2026-07-28`), capabilities
  declared explicitly as `tools` only; older clients are unaffected.

## [2.0.1] - 2026-07-27

- **Pure-ASCII files no longer silently convert to `utf-8` on edit/write** — `ascii`
  detections fall through to the configured default like any other inconclusive detection.
- **`edit_file` now honors `MCP_DEFAULT_ENCODING`** instead of hardcoding `utf-8`.

## [2.0.0] - 2026-07-26

- **Changed — BREAKING: `write_file` defaults new files to `utf-8` instead of `cp1251`.**
  Only callers creating **new** files without `encoding` are affected; existing files keep
  their detected encoding. Set `MCP_DEFAULT_ENCODING=cp1251` to restore — see
  [Legacy teams](README.md#legacy-teams-pre-200-behaviour).
- **Transitional:** the first `write_file` creating a new file under the built-in default
  appends a one-line notice about the change. **Runs to the end of 2026.**
