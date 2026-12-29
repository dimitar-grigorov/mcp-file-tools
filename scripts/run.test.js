const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');

const launcher = path.resolve(__dirname, '..', 'plugin', 'bin', 'run.js');
const { version } = require('../plugin/.claude-plugin/plugin.json');

const OS = { win32: 'windows' }[process.platform] || process.platform;
const ARCH = { x64: 'amd64' }[process.arch] || process.arch;
const EXE = OS === 'windows' ? '.exe' : '';
const MAGIC = { windows: 'MZ', linux: '\x7fELF', darwin: '\xcf\xfa\xed\xfe' }[OS];
const binary = (v) => `mcp-file-tools-v${v}-${OS}-${ARCH}${EXE}`;
const program = (text) => Buffer.from(MAGIC + text, 'latin1');
const INITIALIZE = '{"jsonrpc":"2.0","id":7,"method":"initialize","params":{}}\n';

// Preloaded into the launcher: no network, and no server unless TEST_SPAWN is "real". While it downloads, "another
// launcher" can install a binary that cannot be replaced; a directory stands in for a running .exe, as rename refuses it on every system.
function stub() {
  const fs = require('fs'), path = require('path'), crypto = require('crypto');
  const env = process.env;
  const asset = env.TEST_ASSET ? fs.readFileSync(env.TEST_ASSET) : Buffer.from(env.TEST_PROGRAM, 'latin1');
  const log = (line) => fs.appendFileSync(path.join(env.CLAUDE_PLUGIN_DATA, 'log'), line + '\n');
  globalThis.fetch = async (url) => {
    log('fetch ' + path.basename(url));
    if (env.TEST_NET === 'offline') throw Object.assign(new TypeError('fetch failed'), { cause: { code: 'ENOTFOUND' } });
    if (env.TEST_NET === '404') return { ok: false, status: 404 };
    if (!url.endsWith('checksums.txt')) return { ok: true, arrayBuffer: async () => asset };
    if (env.TEST_OTHER_LAUNCHER) fs.mkdirSync(path.join(env.CLAUDE_PLUGIN_DATA, 'bin', env.TEST_BINARY));
    const sum = env.TEST_BAD_SUM ? 'bad' : crypto.createHash('sha256').update(asset).digest('hex');
    const names = ['windows', 'darwin', 'linux'].flatMap((o) => ['amd64', 'arm64'].map((a) => 'mcp-file-tools_' + o + '_' + a + (o === 'windows' ? '.exe' : '')));
    return { ok: true, arrayBuffer: async () => Buffer.from(names.map((n) => sum + '  ' + n).join('\n')) };
  };
  const cp = require('child_process'), real = cp.spawn;
  const plan = (env.TEST_SPAWN || '').split(',');
  cp.spawn = (bin, ...rest) => {
    log('spawn ' + path.basename(bin));
    const how = plan.shift();
    if (how === 'real') return real(bin, ...rest);
    if (how === 'EFTYPE') throw Object.assign(new Error('spawn EFTYPE'), { code: 'EFTYPE' });
    process.stdout.write('started ' + path.basename(bin));
    return {
      on(event, done) {
        if (event !== 'exit' || !how) return;
        if (how.startsWith('SIG')) setImmediate(done, null, how);
        else setImmediate(done, Number(how), null);
      },
    };
  };
}

function start(t, env, { cached = {}, args = [], input } = {}) {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), 'mcp-file-tools-run-'));
  t.after(() => fs.rmSync(data, { recursive: true, force: true }));
  const bin = path.join(data, 'bin');
  for (const [name, content] of Object.entries(cached)) {
    fs.mkdirSync(bin, { recursive: true });
    fs.writeFileSync(path.join(bin, name), content, { mode: 0o755 });
  }
  const preload = path.join(data, 'stub.js');
  fs.writeFileSync(preload, `(${stub})()`);
  const res = spawnSync(process.execPath, ['--require', preload, launcher, ...args], {
    encoding: 'utf8',
    input,
    timeout: 60_000,
    env: { ...process.env, CLAUDE_PLUGIN_DATA: data, TEST_PROGRAM: MAGIC + 'server', TEST_BINARY: binary(version), ...env },
  });
  const log = path.join(data, 'log');
  return {
    ...res,
    files: fs.existsSync(bin) ? fs.readdirSync(bin) : [],
    log: fs.existsSync(log) ? fs.readFileSync(log, 'utf8').trim().split('\n') : [],
    pinned: () => fs.readFileSync(path.join(bin, binary(version))),
  };
}

const spawns = (res) => res.log.filter((l) => l.startsWith('spawn'));
const downloads = (res) => res.log.filter((l) => l.startsWith('fetch mcp-file-tools_'));

test('a first start downloads, installs and runs the binary', (t) => {
  const res = start(t, {});
  assert.equal(res.status, 0, res.stderr);
  assert.match(res.stdout, /^started mcp-file-tools-v/);
  assert.equal(res.files.length, 1);
});

test('a first start that loses the race runs the binary the other one installed', (t) => {
  const res = start(t, { TEST_OTHER_LAUNCHER: '1' });
  assert.equal(res.status, 0, res.stderr);
  assert.match(res.stdout, /^started mcp-file-tools-v/);
  assert.deepEqual(res.files.filter((f) => f.endsWith('.tmp')), []);
});

test('a wrong checksum installs nothing', (t) => {
  const res = start(t, { TEST_BAD_SUM: '1' });
  assert.equal(res.status, 1);
  assert.match(res.stderr, /checksum mismatch/);
  assert.deepEqual(res.files, []);
});

test('a normal start asks the network for nothing', (t) => {
  const res = start(t, { TEST_NET: 'offline' }, { cached: { [binary(version)]: program('server') } });
  assert.equal(res.status, 0, res.stderr);
  assert.deepEqual(res.log, [`spawn ${binary(version)}`]);
});

for (const net of ['404', 'offline']) {
  test(`${net}: the newest cached version for this system starts`, (t) => {
    const res = start(t, { TEST_NET: net }, {
      cached: {
        [binary('0.9.0')]: program('old'),
        [binary('0.10.0')]: program('newer'),
        [binary('0.11.0')]: '',
        [`${binary('0.12.0')}.123.tmp`]: program('partial'),
        'mcp-file-tools-v0.13.0-plan9-mips': program('other system'),
      },
    });
    assert.equal(res.status, 0, res.stderr);
    assert.equal(res.stdout, `started ${binary('0.10.0')}`);
    assert.match(res.stderr, /cannot download v.*; starting/);
  });
}

test('a wrong checksum never falls back to an older version', (t) => {
  const res = start(t, { TEST_BAD_SUM: '1' }, { cached: { [binary('0.10.0')]: program('old') }, input: INITIALIZE });
  assert.equal(res.status, 1);
  assert.deepEqual(spawns(res), []);
  assert.match(JSON.parse(res.stdout).error.message, /checksum mismatch/);
});

test('a failed start answers initialize with the cause', (t) => {
  // Both clients ask server/discover first; Codex goes on to initialize only after -32601.
  const discover = '{"jsonrpc":"2.0","id":6,"method":"server/discover"}\n';
  const res = start(t, { TEST_NET: 'offline' }, { input: '{"jsonrpc":"2.0","method":"notifications/x"}\n' + discover + INITIALIZE });
  assert.equal(res.status, 1);
  const answers = res.stdout.trim().split('\n').map((l) => JSON.parse(l));
  assert.deepEqual(answers.map((a) => [a.id, a.error.code]), [[6, -32601], [7, -32603]]);
  for (const a of answers) assert.match(a.error.message, /^mcp-file-tools: cannot download v[\d.]+: ENOTFOUND$/);
});

test('an empty or zeroed cached binary is fetched again', (t) => {
  for (const content of ['', Buffer.alloc(64)]) {
    const res = start(t, {}, { cached: { [binary(version)]: content } });
    assert.equal(res.status, 0, res.stderr);
    assert.deepEqual(spawns(res), [`spawn ${binary(version)}`]);
    assert.deepEqual(res.pinned(), program('server'));
  }
});

// Real programs, since each system reports a truncated one in its own way. Node plays the server.
test('a truncated cached binary is fetched again and started', (t) => {
  const node = fs.readFileSync(process.execPath);
  // Homebrew's node keeps its code in ../lib/libnode, which a copied node does not find by itself.
  const lib = path.join(path.dirname(fs.realpathSync(process.execPath)), '..', 'lib');
  const res = start(t, { TEST_SPAWN: 'real,real', TEST_ASSET: process.execPath, DYLD_FALLBACK_LIBRARY_PATH: lib }, {
    cached: { [binary(version)]: node.subarray(0, node.length >> 1) },
    args: ['-e', 'console.log("server runs")'],
  });
  assert.equal(res.status, 0, res.stderr);
  assert.equal(res.stdout, 'server runs\n');
  assert.equal(downloads(res).length, 1);
});

test('a damaged binary that dies at once is fetched again', (t) => {
  const res = start(t, { TEST_SPAWN: 'SIGBUS' }, { cached: { [binary(version)]: program('serv') } });
  assert.equal(res.status, 0, res.stderr);
  assert.equal(spawns(res).length, 2);
  assert.deepEqual(res.pinned(), program('server'));
});

test('a damaged binary is fetched again only once', (t) => {
  const res = start(t, { TEST_SPAWN: 'EFTYPE,EFTYPE' }, { cached: { [binary(version)]: program('serv') }, input: INITIALIZE });
  assert.equal(res.status, 1);
  assert.equal(downloads(res).length, 1);
  assert.match(JSON.parse(res.stdout).error.message, /cannot start the server: spawn EFTYPE/);
});

test('a damaged binary offline gives way to an older version', (t) => {
  const res = start(t, { TEST_SPAWN: 'EFTYPE', TEST_NET: 'offline' }, {
    cached: { [binary(version)]: program('serv'), [binary('0.10.0')]: program('old') },
  });
  assert.equal(res.status, 0, res.stderr);
  assert.equal(res.stdout, `started ${binary('0.10.0')}`);
});

test('an intact binary that fails keeps its exit code and is not fetched again', (t) => {
  const res = start(t, { TEST_SPAWN: '3' }, { cached: { [binary(version)]: program('server') } });
  assert.equal(res.status, 3);
  assert.deepEqual(downloads(res), []);
  assert.equal(spawns(res).length, 1);
});
