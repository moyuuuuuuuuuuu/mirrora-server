import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';

export function validateConfig(config, primarySha) {
  if (!/^[0-9a-f]{40}$/.test(primarySha)) throw new Error('Expected a full source commit');
  if (!/^[a-z0-9-]+$/.test(config.stack)) throw new Error('Invalid stack name');
  const seen = new Set();
  for (const component of config.components) {
    if (!/^[a-z0-9-]+$/.test(component.service) || seen.has(component.service)) throw new Error('Invalid or duplicate service');
    seen.add(component.service);
    if (!/^[A-Z][A-Z0-9_]+$/.test(component.key)) throw new Error('Invalid image variable');
    if (!/^moyuuuuuuuuuuu\/[a-z0-9-]+$/.test(component.repository)) throw new Error('Unexpected component repository');
    if (!/^ghcr\.io\/moyuuuuuuuuuuu\/komodo-[a-z0-9-]+$/.test(component.image)) throw new Error('Unexpected image repository');
    component.ref = component.ref ?? primarySha;
    if (!/^[0-9a-f]{40}$/.test(component.ref)) throw new Error('Pin every frontend to a full commit');
  }
  return config;
}

export function mergeEnvironment(previous, owned) {
  const lines = previous.split(/\r?\n/).filter(line => !Object.keys(owned).some(key => new RegExp(`^\\s*(?:export\\s+)?${key}\\s*=`).test(line)));
  while (lines.length && !lines.at(-1).trim()) lines.pop();
  return [...lines, ...Object.entries(owned).map(([key, value]) => `${key}=${value}`), ''].join('\n');
}

export function collectImages(config, directory) {
  const records = fs.readdirSync(directory).filter(name => name.endsWith('.json')).map(name => JSON.parse(fs.readFileSync(path.join(directory, name), 'utf8')));
  if (records.length !== config.components.length) throw new Error('Incomplete image bundle');
  const values = {};
  for (const component of config.components) {
    const matching = records.filter(record => record.key === component.key);
    if (matching.length !== 1) throw new Error('Missing or duplicated image');
    const image = matching[0].image;
    if (!image.startsWith(`${component.image}@sha256:`) || !/^[0-9a-f]{64}$/.test(image.split('@sha256:')[1] ?? '')) throw new Error('Unexpected or unpinned image');
    values[component.key] = image;
  }
  return values;
}

export function validateIntegration(stack, config) {
  if (stack.config.pre_deploy.command.trim() !== `sh ./prepare.sh ${config.stack}` || !stack.config.file_paths.some(file => file.includes('komodo-images.yaml'))) throw new Error('NAS release integration is not configured');
}

export async function api(request, payload, {base, key, secret, fetcher = fetch}) {
  const response = await fetcher(`${base}/${request}`, {
    method: 'POST', headers: {'Content-Type': 'application/json', Accept: 'application/json', 'User-Agent': 'Komodo-Release-Client/1.0', 'X-Api-Key': key, 'X-Api-Secret': secret},
    body: JSON.stringify(payload), redirect: 'error', signal: AbortSignal.timeout(45000),
  });
  let body;
  try {body = await response.json();} catch {
    const challenge = response.headers?.get('cf-mitigated') === 'challenge' ? '; Cloudflare challenge' : '';
    throw new Error(`Komodo ${request} returned non-JSON (HTTP ${response.status}${challenge}); check the public API route`);
  }
  // Never print API bodies: Stack configuration and command logs may contain secrets.
  if (!response.ok || body.error) throw new Error(`Komodo ${request} failed (HTTP ${response.status}); inspect Komodo directly`);
  return body;
}

export async function waitForUpdate(id, connection, {interval = 5000, timeout = 25 * 60 * 1000, sleep = ms => new Promise(resolve => setTimeout(resolve, ms)), now = Date.now} = {}) {
  const deadline = now() + timeout;
  while (now() < deadline) {
    const update = await api('read/GetUpdate', {id}, connection);
    if (update.status === 'Complete') {
      if (!update.success) throw new Error('Deployment failed; inspect its Komodo Update before retrying');
      return update;
    }
    await sleep(interval);
  }
  throw new Error('Deployment wait timed out; the NAS operation may still be running. Check Komodo before retrying');
}

async function assertAnonymousPull(image) {
  const [repository, digest] = image.slice('ghcr.io/'.length).split('@');
  const tokenResponse = await fetch(`https://ghcr.io/token?service=ghcr.io&scope=repository:${repository}:pull`, {signal: AbortSignal.timeout(30000)});
  if (!tokenResponse.ok) throw new Error('The GHCR package must be Public before deployment');
  const {token} = await tokenResponse.json();
  const manifest = await fetch(`https://ghcr.io/v2/${repository}/manifests/${digest}`, {method: 'HEAD', headers: {Authorization: `Bearer ${token}`, Accept: 'application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.v2+json'}, signal: AbortSignal.timeout(30000)});
  if (!manifest.ok) throw new Error('Image digest is not anonymously pullable; check package visibility');
}

async function main() {
  const config = validateConfig(JSON.parse(fs.readFileSync('.github/komodo/release.json', 'utf8')), execFileSync('git', ['rev-parse', 'HEAD'], {encoding: 'utf8'}).trim());
  const mode = process.argv[2];
  if (mode === 'plan') {
    const release = `${process.env.GITHUB_SHA}-${process.env.GITHUB_RUN_ID}-${process.env.GITHUB_RUN_ATTEMPT}`;
    if (!/^[0-9a-f]{40}-[0-9]+-[0-9]+$/.test(release)) throw new Error('Invalid release identifier');
    const matrix = config.components.map(component => ({...component, build_args: component.service === 'web' && config.asset_origin ? `VITE_ASSET_BASE_URL=${config.asset_origin}/releases/${release}` : (component.build_args ?? '')}));
    fs.appendFileSync(process.env.GITHUB_OUTPUT, `matrix=${JSON.stringify({include: matrix})}\nrelease=${release}\n`);
    console.log(`Prepared ${config.stack}: ${matrix.length} pinned components`);
    return;
  }
  if (!['check', 'deploy'].includes(mode)) throw new Error('Expected plan, check or deploy');
  const base = process.env.KOMODO_URL;
  if (!base || new URL(base).protocol !== 'https:') throw new Error('Use an HTTPS Komodo URL');
  const connection = {base: base.replace(/\/$/, ''), key: process.env.KOMODO_API_KEY, secret: process.env.KOMODO_API_SECRET};
  if (!connection.key || !connection.secret) throw new Error('Configure both Komodo repository Secrets');
  const stack = await api('read/GetStack', {stack: config.stack}, connection);
  validateIntegration(stack, config);
  if (mode === 'check') {
    console.log(`Verified scoped Komodo connection and NAS configuration: ${config.stack}`);
    return;
  }
  const owned = collectImages(config, process.env.IMAGE_DIRECTORY);
  if (!/^[0-9a-f]{40}-[0-9]+-[0-9]+$/.test(process.env.RELEASE_ID ?? '')) throw new Error('Invalid release identifier');
  owned.KOMODO_RELEASE_ID = process.env.RELEASE_ID;
  if (config.asset_origin) owned.KOMODO_ASSET_PREFIX = `releases/${process.env.RELEASE_ID}`;
  for (const image of Object.values(owned).filter(value => value.startsWith('ghcr.io/'))) await assertAnonymousPull(image);
  const environment = mergeEnvironment(stack.config.environment ?? '', owned);
  await api('write/UpdateStack', {id: config.stack, config: {environment}}, connection);
  // Do not retry mutation calls: a timed out response may already have started a deployment.
  const update = await api('execute/DeployStack', {stack: config.stack}, connection);
  const id = typeof update._id === 'string' ? update._id : update._id?.$oid;
  if (!id) throw new Error('No deployment ID returned; check Komodo before retrying');
  console.log(`Waiting for Komodo update ${id}`);
  await waitForUpdate(id, connection);
  console.log(`Deployment completed: ${config.stack}`);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main().catch(error => {console.error(error.message); process.exitCode = 1;});
