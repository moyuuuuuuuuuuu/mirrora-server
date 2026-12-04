import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import {networkEnvironment} from './private-network.mjs';
const valid = () => ({stack:'tooldeck',network:'154a350c86e6dc8f',gateway:'10.171.27.10',node:'f5c3b41c1d',address:'10.171.27.20',image:`ghcr.io/moyuuuuuuuuuuu/komodo-zerotier-gateway@sha256:${'a'.repeat(64)}`});
test('rejects foreign networks, project identities and unreviewed client images', () => {
  for (const change of [{network:'632ea29085781afb'}, {gateway:'10.147.19.185'}, {node:'30d5071d32'}, {address:'10.171.27.21'}, {image:'ghcr.io/moyuuuuuuuuuuu/komodo-zerotier-gateway:latest'}]) {
    assert.throws(() => networkEnvironment({...valid(),...change}, '/workspace'));
  }
  const env=networkEnvironment(valid(), '/workspace');
  assert.equal(env.KOMODO_URL, 'https://10.171.27.10:9443');
  assert.equal(env.NODE_EXTRA_CA_CERTS, path.join('/workspace', '.github/komodo/deployment-ca.crt'));
});
