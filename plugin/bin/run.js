#!/usr/bin/env node
// Launcher for the mcp-file-tools MCP server. Downloads the pinned release binary
// on first run, verifies its SHA-256, caches it, then hands stdio to it.
// Written in Node so it runs the same on Windows/macOS/Linux and avoids the
// "bash resolves to WSL" problem when Claude Code spawns the server without a shell.
//
// Logs go to stderr only; stdout is the MCP channel and must stay clean.

const fs = require('fs');
const os = require('os');
const path = require('path');
const crypto = require('crypto');
const readline = require('readline');
const { spawn } = require('child_process');

const REPO = 'dimitar-grigorov/mcp-file-tools';
// Single source of truth: plugin.json (shipped alongside this launcher).
const VERSION = 'v' + require('../.claude-plugin/plugin.json').version;

const OS = { win32: 'windows', darwin: 'darwin', linux: 'linux' }[process.platform];
const ARCH = { x64: 'amd64', arm64: 'arm64' }[process.arch];

const EXT = OS === 'windows' ? '.exe' : '';
const ASSET = `mcp-file-tools_${OS}_${ARCH}${EXT}`;
const SUFFIX = `-${OS}-${ARCH}${EXT}`;
const BIN_DIR = path.join(process.env.CLAUDE_PLUGIN_DATA || path.join(os.homedir(), '.cache', 'mcp-file-tools'), 'bin');
const PINNED = path.join(BIN_DIR, `mcp-file-tools-${VERSION}${SUFFIX}`);

// The release could not be fetched. Only this may fall back to an older version, never a wrong checksum.
class Unreachable extends Error {}

async function download(name) {
  const url = `https://github.com/${REPO}/releases/download/${VERSION}/${name}`;
  let res;
  try {
    res = await fetch(url); // fetch follows GitHub's redirect to the asset
    if (res.ok) return Buffer.from(await res.arrayBuffer());
  } catch (err) {
    throw new Unreachable(`cannot download ${VERSION}: ${err.cause?.code || err.message}`);
  }
  throw new Unreachable(`cannot download ${VERSION}: GET ${url} -> ${res.status}`);
}

const sha256 = (data) => crypto.createHash('sha256').update(data).digest('hex');

const releasedSum = async () => (await download('checksums.txt')).toString('utf8').split('\n').map(l => l.trim())
  .find(l => l.endsWith(' ' + ASSET))?.split(/\s+/)[0];

async function install() {
  fs.mkdirSync(BIN_DIR, { recursive: true });
  process.stderr.write(`mcp-file-tools: downloading ${VERSION} (${OS}/${ARCH})...\n`);
  const [data, want] = await Promise.all([download(ASSET), releasedSum()]);
  const got = sha256(data);
  if (!want || want !== got) {
    throw new Error(`checksum mismatch for ${ASSET} (want=${want} got=${got})`);
  }

  const tmp = `${PINNED}.${process.pid}.tmp`;
  fs.writeFileSync(tmp, data, { mode: 0o755 });
  try {
    fs.renameSync(tmp, PINNED); // atomic
  } catch (err) {
    fs.rmSync(tmp, { force: true });
    // Windows refuses to replace a running .exe: a launcher started at the same time put the same verified file there first.
    if (!fs.existsSync(PINNED)) throw err;
  }
}

// An empty or zeroed file is caught here: Linux would run it as a shell script that succeeds and says nothing.
function isProgram(file) {
  const magic = { windows: '4d5a', linux: '7f454c46', darwin: 'cffaedfe' }[OS];
  try {
    const fd = fs.openSync(file, 'r');
    try {
      const head = Buffer.alloc(magic.length / 2);
      fs.readSync(fd, head, 0, head.length, 0);
      return head.toString('hex') === magic;
    } finally {
      fs.closeSync(fd);
    }
  } catch {
    return false;
  }
}

// Offline, or the plugin already names a release that is still building: the last version keeps working.
async function installOrOlder() {
  try {
    await install();
    return PINNED;
  } catch (err) {
    if (!(err instanceof Unreachable)) throw err;
    const older = fs.readdirSync(BIN_DIR)
      .filter(f => f.startsWith('mcp-file-tools-v') && f.endsWith(SUFFIX))
      .sort((a, b) => b.localeCompare(a, 'en', { numeric: true }))
      .map(f => path.join(BIN_DIR, f))
      .find(f => f !== PINNED && isProgram(f));
    if (!older) throw err;
    process.stderr.write(`mcp-file-tools: ${err.message}; starting ${path.basename(older)}\n`);
    return older;
  }
}

// Hands our stdio straight to the server so it speaks MCP on this process's pipes; resolves with how it ended.
// Our args are the allowed dirs; with none, the server falls back to our cwd.
// The marker makes the server print plugin update steps, not binary ones.
function run(bin) {
  const started = Date.now();
  return new Promise(resolve => {
    const ended = (end) => resolve({ ...end, early: Date.now() - started < 5000 });
    try {
      const child = spawn(bin, process.argv.slice(2), {
        stdio: 'inherit',
        env: { ...process.env, MCP_FILE_TOOLS_VIA_LAUNCHER: '1' },
      });
      child.on('error', err => ended({ err }));
      child.on('exit', (code, signal) => ended({ code, signal }));
    } catch (err) {
      ended({ err });
    }
  });
}

// Windows names a truncated .exe; macOS uses other codes and Linux starts the file and kills it, so there the
// checksum decides. Asked only after a failed start: hashing would slow every normal one.
async function isDamaged({ err }) {
  if (err?.code === 'EFTYPE') return true;
  try {
    const want = await releasedSum();
    return Boolean(want) && want !== sha256(fs.readFileSync(PINNED));
  } catch {
    return false;
  }
}

async function main() {
  if (!OS || !ARCH) {
    throw new Error(`unsupported platform ${process.platform}/${process.arch}`);
  }

  const bin = isProgram(PINNED) ? PINNED : await installOrOlder();
  let end = await run(bin);
  const failed = end.err || (end.early && (end.signal || end.code));
  if (failed && bin === PINNED && await isDamaged(end)) {
    end = await run(await installOrOlder());
  }
  if (end.err) throw new Error(`cannot start the server: ${end.err.message}`);
  if (end.signal) process.kill(process.pid, end.signal);
  else process.exit(end.code ?? 0);
}

// Clients show the answer to initialize, not stderr, so the reason goes there too. Both ask server/discover before it,
// and only "method not found" there makes Codex go on to initialize.
main().catch(err => {
  const message = `mcp-file-tools: ${err.message}`;
  process.stderr.write(message + '\n');
  if (process.stdin.isTTY) process.exit(1);
  readline.createInterface({ input: process.stdin }).on('line', line => {
    let req;
    try { req = JSON.parse(line); } catch {}
    if (req?.id === undefined) return;
    const last = req.method === 'initialize';
    const answer = { jsonrpc: '2.0', id: req.id, error: { code: last ? -32603 : -32601, message } };
    process.stdout.write(JSON.stringify(answer) + '\n', () => { if (last) process.exit(1); });
  }).on('close', () => { process.exitCode = 1; });
});
