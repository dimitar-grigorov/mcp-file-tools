const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');

const root = path.resolve(__dirname, '..');
const manifest = JSON.parse(fs.readFileSync(path.join(root, 'plugin', '.codex-plugin', 'plugin.json'), 'utf8'));
const server = manifest.mcpServers['file-tools'];

// A Codex home holding stub launchers that print their own version.
function codexHome(t, versions) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'codex home '));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  for (const v of versions) {
    const bin = path.join(dir, 'plugins', 'cache', 'mcp-file-tools', 'mcp-file-tools', v, 'bin');
    fs.mkdirSync(bin, { recursive: true });
    fs.writeFileSync(path.join(bin, 'run.js'), `process.stdout.write('${v}')`);
  }
  return dir;
}

function start(home, cwd) {
  return spawnSync(process.execPath, server.args, { cwd, env: { ...process.env, CODEX_HOME: home }, encoding: 'utf8' });
}

test('the Codex entry starts the newest cached launcher', (t) => {
  const home = codexHome(t, ['4.9.0', '4.10.0']);
  assert.equal(start(home, root).stdout, '4.10.0');
  assert.equal(start(path.basename(home), path.dirname(home)).stdout, '4.10.0', 'relative CODEX_HOME');
});

test('the Codex entry says so when the plugin is not in the cache', (t) => {
  const home = codexHome(t, []);
  fs.mkdirSync(path.join(home, 'plugins', 'cache', 'mcp-file-tools', 'mcp-file-tools'), { recursive: true });
  const res = start(home, root);
  assert.notEqual(res.status, 0);
  assert.match(res.stderr, /no mcp-file-tools plugin in/);
});

// Codex passes on only the variables listed; one that is missing here is ignored without a word.
test('env_vars lists every variable the server reads', () => {
  const internal = /CORPUS|VIA_LAUNCHER/;
  const names = new Set();
  for (const dir of ['cmd', 'internal', 'filetoolsserver']) {
    for (const entry of fs.readdirSync(path.join(root, dir), { recursive: true })) {
      if (!entry.endsWith('.go') || entry.endsWith('_test.go')) continue;
      const text = fs.readFileSync(path.join(root, dir, entry), 'utf8');
      for (const m of text.matchAll(/"(MCP_[A-Z_]+)"/g)) if (!internal.test(m[1])) names.add(m[1]);
    }
  }
  assert.ok(names.size >= 7, `found only ${[...names]}`);
  for (const name of names) assert.ok(server.env_vars.includes(name), `${name} is not in env_vars`);
});
