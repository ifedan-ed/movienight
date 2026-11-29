// Signing a TV in with a code (src/lib/quickConnect.ts): the code's format,
// the /link address in the QR code, the QR code itself, and the accounts a
// TV keeps as tiles. Node loads the TypeScript directly (type stripping).
const { test } = require('node:test');
const assert = require('node:assert/strict');

let qc;
const load = async () => (qc ??= await import('../src/lib/quickConnect.ts'));

test('codes are typed loosely and shown as ABCD-2345', async () => {
  const { formatCode, codeComplete } = await load();
  assert.equal(formatCode('abcd2345'), 'ABCD-2345');
  assert.equal(formatCode(' ab cd-23 45 '), 'ABCD-2345');
  assert.equal(formatCode('ABCD'), 'ABCD');
  assert.equal(formatCode('ABCDE'), 'ABCD-E');
  assert.equal(formatCode('ABCD-2345-XYZ'), 'ABCD-2345');
  assert.equal(codeComplete('abcd 2345'), true);
  assert.equal(codeComplete('ABCD-234'), false);
});

test('the QR code opens /link with the code, without its dash', async () => {
  const { linkUrl, shortHost } = await load();
  assert.equal(linkUrl('https://mn.test/', 'ABCD-2345'), 'https://mn.test/link?code=ABCD2345');
  assert.equal(shortHost('https://mn.test/'), 'mn.test');
});

test('the QR code is square, has its finder patterns and a quiet zone', async () => {
  const { qrMatrix, qrPath } = await load();
  const m = qrMatrix('https://movienight.example.com/link?code=ABCD2345');
  assert.ok(m.length >= 21 && (m.length - 17) % 4 === 0, `size ${m.length}`);
  assert.ok(m.every((row) => row.length === m.length));
  // The top-left finder: a dark 7x7 ring with a dark 3x3 centre.
  for (let i = 0; i < 7; i++) {
    assert.equal(m[0][i], true);
    assert.equal(m[6][i], true);
  }
  assert.equal(m[1][1], false);
  assert.equal(m[3][3], true);
  const p = qrPath('x');
  assert.equal(p.size, qrMatrix('x').length + 8);
  assert.match(p.d, /^M4 4h7v1h-7z/); // the first row's first run, after the quiet zone
});

test('accounts: newest first, one tile each, at most eight, damaged values ignored', async () => {
  const { rememberAccount, forgetAccount, parseAccounts, MAX_ACCOUNTS } = await load();
  const a = (username, server = 'https://mn.test') => ({ server, username, name: username, avatar: '', colour: '' });
  let list = [];
  list = rememberAccount(list, a('mum'));
  list = rememberAccount(list, a('dad'));
  list = rememberAccount(list, a('Mum')); // the same account, typed in another case
  assert.deepEqual(list.map((x) => x.username), ['Mum', 'dad']);
  list = rememberAccount(list, a('mum', 'https://other.test')); // another server's mum is someone else
  assert.equal(list.length, 3);
  for (let i = 0; i < 20; i++) list = rememberAccount(list, a(`u${i}`));
  assert.equal(list.length, MAX_ACCOUNTS);
  assert.deepEqual(forgetAccount([a('mum'), a('dad')], a('MUM')).map((x) => x.username), ['dad']);
  assert.deepEqual(parseAccounts(null), []);
  assert.deepEqual(parseAccounts('not json'), []);
  assert.deepEqual(parseAccounts('{"a":1}'), []);
  assert.deepEqual(parseAccounts(JSON.stringify([a('mum'), { server: 'x' }, null, { server: 's', username: 'k' }])),
    [a('mum'), { server: 's', username: 'k', name: 'k', avatar: '', colour: '' }]);
});
