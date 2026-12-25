import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';

function files(dir, extension) {
  return readdirSync(dir)
    .filter((name) => name.endsWith(extension))
    .map((name) => readFileSync(join(dir, name), 'utf8'));
}

test('built GraphQL templates are present verbatim in the Go allowlist', () => {
  const allowlist = new Set(files('../services/authz/graphql-whitelist', '.gql'));
  const queries = new Set();
  for (const chunk of files('dist/assets', '.js')) {
    for (const [, document] of chunk.matchAll(
      /`(\s*(?:query|mutation)\b[^`]+)`/g
    )) {
      queries.add(document);
      assert.ok(
        allowlist.has(document),
        'Unrecognized document ' + document.trim().split('\n')[0]
      );
    }
  }
  // A bundler change that stops emitting template literals must not turn this into a no-op.
  assert.ok(
    queries.size >= 84,
    'Check the template extraction after a bundle change'
  );
});

test('HTML only references fingerprinted resources served by the Go proxy', () => {
  const html = readFileSync('dist/index.html', 'utf8');
  const paths = Array.from(
    html.matchAll(/(?:src|href)="([^"]+)"/g),
    (m) => m[1]
  );
  assert.ok(paths.some((p) => p.endsWith('.js')));
  for (const path of paths) {
    assert.match(path, /^\/(assets|images)\//);
    assert.ok(readFileSync(join('dist', path)).length > 0);
  }
});

test('all direct dependencies have an architecture decision', () => {
  const records = files('docs/adrs', '.md').join('\n').toLowerCase();
  const manifest = JSON.parse(readFileSync('package.json', 'utf8'));
  for (const name of Object.keys({
    ...manifest.dependencies,
    ...manifest.devDependencies,
  })) {
    assert.ok(
      records.includes(name.toLowerCase()),
      'Missing decision for ' + name
    );
  }
});
