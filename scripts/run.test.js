const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');

const launcher = path.resolve(__dirname, '..', 'plugin', 'bin', 'run.js');

// Preloaded into the launcher: no network, no server. While it downloads, "another launcher" installs a binary
// that cannot be replaced; a directory stands in for a running .exe, as rename refuses it on every system.
const stub = `
const fs = require('fs'), path = require('path'), crypto = require('crypto');
const asset = Buffer.from('server');
globalThis.fetch = async (url) => {
  if (!url.endsWith('checksums.txt')) return { ok: true, arrayBuffer: async () => asset };
  if (process.env.TEST_OTHER_LAUNCHER) {
    const os = { win32: 'windows' }[process.platform] || process.platform;
    const arch = { x64: 'amd64' }[process.arch] || process.arch;
    const version = require(process.env.TEST_PLUGIN_JSON).version;
    const exe = os === 'windows' ? '.exe' : '';
    fs.mkdirSync(path.join(process.env.CLAUDE_PLUGIN_DATA, 'bin', \`mcp-file-tools-v\${version}-\${os}-\${arch}\${exe}\`));
  }
  const sum = process.env.TEST_BAD_SUM ? 'bad' : crypto.createHash('sha256').update(asset).digest('hex');
  const names = ['windows', 'darwin', 'linux'].flatMap((o) => ['amd64', 'arm64'].map((a) => 'mcp-file-tools_' + o + '_' + a + (o === 'windows' ? '.exe' : '')));
  return { ok: true, arrayBuffer: async () => Buffer.from(names.map((n) => sum + '  ' + n).join('\\n')) };
};
require('child_process').spawn = (bin) => { process.stdout.write('started ' + path.basename(bin)); return { on() {} }; };
`;

function start(t, env) {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), 'mcp-file-tools-run-'));
  t.after(() => fs.rmSync(data, { recursive: true, force: true }));
  const preload = path.join(data, 'stub.js');
  fs.writeFileSync(preload, stub);
  const res = spawnSync(process.execPath, ['--require', preload, launcher], {
    encoding: 'utf8',
    env: {
      ...process.env,
      CLAUDE_PLUGIN_DATA: data,
      TEST_PLUGIN_JSON: path.resolve(__dirname, '..', 'plugin', '.claude-plugin', 'plugin.json'),
      ...env,
    },
  });
  const bin = path.join(data, 'bin');
  return { ...res, files: fs.existsSync(bin) ? fs.readdirSync(bin) : [] };
}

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
