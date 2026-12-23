const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');

const { decide } = require('../plugin/bin/guard');

function workspace(t, files) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'mcp-file-tools-guard-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  for (const [name, bytes] of Object.entries(files)) fs.writeFileSync(path.join(dir, name), bytes);
  return dir;
}

const cp1251 = Buffer.from([0xcf, 0xf0, 0xe8, 0xe2, 0xe5, 0xf2, 0x0d, 0x0a]); // "Привет\r\n"

function denied(out) {
  return out && out.hookSpecificOutput.permissionDecision === 'deny';
}

test('denies Read, Edit and Write on a CP1251 file in the workspace', (t) => {
  const cwd = workspace(t, { 'a.pas': cp1251 });
  for (const tool of ['Read', 'Edit', 'Write']) {
    const out = decide({ tool_name: tool, tool_input: { file_path: 'a.pas' }, cwd }, {});
    assert.ok(denied(out), tool);
  }
  const out = decide({ tool_name: 'Read', tool_input: { file_path: 'a.pas' }, cwd }, {});
  assert.match(out.hookSpecificOutput.permissionDecisionReason, /read_text_file/);
});

test('lets UTF-8, BOM, binary, new and skipped files through', (t) => {
  const cwd = workspace(t, {
    'u.txt': 'Привет',
    'bom.txt': Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), cp1251]),
    'u16.txt': Buffer.from([0xff, 0xfe, 0x41, 0x00]),
    'bin.dat': Buffer.from([0xcf, 0x00, 0xf0]),
    'img.png': cp1251,
    'empty.txt': '',
  });
  for (const f of ['u.txt', 'bom.txt', 'u16.txt', 'bin.dat', 'img.png', 'empty.txt', 'new.txt']) {
    assert.equal(decide({ tool_name: 'Read', tool_input: { file_path: f }, cwd }, {}), null, f);
  }
});

test('a UTF-8 character cut at the sample edge is not legacy', (t) => {
  const big = Buffer.concat([Buffer.alloc(64 * 1024 - 1, 0x61), Buffer.from('Ж')]);
  const cwd = workspace(t, { 'big.txt': big });
  assert.equal(decide({ tool_name: 'Read', tool_input: { file_path: 'big.txt' }, cwd }, {}), null);
});

test('legacy bytes past the first 64 KB are found', (t) => {
  const ascii = Buffer.alloc(200 * 1024, 'begin end;\r\n');
  const cwd = workspace(t, {
    'late.pas': Buffer.concat([ascii, cp1251, ascii]),
    'last.pas': Buffer.from([0x61, 0xcf]), // a UTF-8 lead byte with nothing after it
    'utf8.txt': 'aЖ'.repeat(100 * 1024), // characters cut at the chunk edges
    'bin.dat': Buffer.concat([ascii, Buffer.from([0, 0xcf, 0xf0])]),
  });
  const run = (f) => decide({ tool_name: 'Edit', tool_input: { file_path: f }, cwd }, {});
  assert.ok(denied(run('late.pas')));
  assert.ok(denied(run('last.pas')));
  assert.equal(run('utf8.txt'), null);
  assert.equal(run('bin.dat'), null);
});

test('denies UTF-16BE and UTF-32, which the built-in tools cannot write', (t) => {
  const cwd = workspace(t, {
    'u16be.txt': Buffer.from([0xfe, 0xff, 0x04, 0x1f]),
    'u32le.txt': Buffer.from([0xff, 0xfe, 0, 0, 0x1f, 0x04, 0, 0]),
    'u32be.txt': Buffer.from([0, 0, 0xfe, 0xff, 0, 0, 0x04, 0x1f]),
  });
  for (const f of ['u16be.txt', 'u32le.txt', 'u32be.txt']) {
    assert.ok(denied(decide({ tool_name: 'Read', tool_input: { file_path: f }, cwd }, {})), f);
  }
});

test('outside the workspace, other tools and the off switch pass', (t) => {
  const other = workspace(t, { 'a.pas': cp1251 });
  const cwd = workspace(t, { 'a.pas': cp1251 });
  const outside = path.join(other, 'a.pas');
  assert.equal(decide({ tool_name: 'Read', tool_input: { file_path: outside }, cwd }, {}), null);
  const env = { MCP_FILE_TOOLS_ALLOWED_DIRS: other };
  assert.ok(denied(decide({ tool_name: 'Read', tool_input: { file_path: outside }, cwd }, env)));
  // The env list replaces the working directory, as in the server.
  assert.equal(decide({ tool_name: 'Read', tool_input: { file_path: 'a.pas' }, cwd }, env), null);
  const noCwd = { MCP_FILE_TOOLS_NO_CWD_FALLBACK: '1' };
  assert.equal(decide({ tool_name: 'Read', tool_input: { file_path: 'a.pas' }, cwd }, noCwd), null);
  assert.equal(decide({ tool_name: 'Bash', tool_input: { command: 'cat a.pas' }, cwd }, {}), null);
  assert.equal(
    decide({ tool_name: 'Read', tool_input: { file_path: 'a.pas' }, cwd }, { MCP_FILE_TOOLS_GUARD: 'off' }),
    null,
  );
});
