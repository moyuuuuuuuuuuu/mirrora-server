import fs from 'node:fs';
import path from 'node:path';
import {pathToFileURL} from 'node:url';

export function networkEnvironment(config, workspace) {
  if (config.network !== '154a350c86e6dc8f' || config.gateway !== '10.171.27.10') throw new Error('Unexpected deployment network');
  const projects = {tooldeck: ['f5c3b41c1d', '10.171.27.20'], mirrora: ['30d5071d32', '10.171.27.21'], 'turtle-soup': ['4044ef4ee1', '10.171.27.22'], 'xiaomi-note': ['395bab51ee', '10.171.27.23'], drawing: ['a2b0a4d9e0', '10.171.27.24']};
  const expected = projects[config.stack];
  if (!expected || config.node !== expected[0] || config.address !== expected[1]) throw new Error('Unexpected project network identity');
  if (!/^ghcr\.io\/moyuuuuuuuuuuu\/komodo-zerotier-gateway@sha256:[0-9a-f]{64}$/.test(config.image)) throw new Error('Pin the reviewed network client image');
  return {
    ZT_NETWORK_ID: config.network, ZT_GATEWAY_IP: config.gateway, ZT_CLIENT_IP: config.address,
    ZT_NODE_ID: config.node, ZT_CLIENT_IMAGE: config.image,
    KOMODO_URL: `https://${config.gateway}:9443`,
    NODE_EXTRA_CA_CERTS: path.join(workspace, '.github/komodo/deployment-ca.crt'),
  };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    const network = JSON.parse(fs.readFileSync('.github/komodo/private-network.json', 'utf8'));
    const release = JSON.parse(fs.readFileSync('.github/komodo/release.json', 'utf8'));
    if (network.stack !== release.stack) throw new Error('Release and network projects differ');
    const values = networkEnvironment(network, process.env.GITHUB_WORKSPACE);
    fs.appendFileSync(process.env.GITHUB_ENV, Object.entries(values).map(([key,value]) => `${key}=${value}\n`).join(''));
  } catch (error) { console.error(error.message); process.exitCode = 1; }
}
