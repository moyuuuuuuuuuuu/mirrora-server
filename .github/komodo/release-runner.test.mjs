import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {validateConfig, validateIntegration, mergeEnvironment, collectImages, api, waitForUpdate} from './release-runner.mjs';
const sha = 'a'.repeat(40);
const config = () => ({stack:'tooldeck',components:[{service:'platform',key:'KOMODO_PLATFORM_IMAGE',repository:'moyuuuuuuuuuuu/tooldeck',image:'ghcr.io/moyuuuuuuuuuuu/komodo-tooldeck'}]});
test('frontend revisions must be immutable and owned repositories', () => {
  assert.equal(validateConfig(config(), sha).components[0].ref, sha);
  const input = config(); input.components[0].ref = 'main';
  assert.throws(() => validateConfig(input, sha), /Pin/);
  input.components[0].ref = sha; input.components[0].repository = 'someone/else';
  assert.throws(() => validateConfig(input, sha), /Unexpected/);
});
test('replaces only owned deployment fields and keeps other environment settings', () => {
  const result = mergeEnvironment('MIRRORA_ENV_FILE=/production.env\nKOMODO_PLATFORM_IMAGE=old\nOTHER=keep\n', {KOMODO_PLATFORM_IMAGE:'new', KOMODO_RELEASE_ID:'v1'});
  assert.equal(result, 'MIRRORA_ENV_FILE=/production.env\nOTHER=keep\nKOMODO_PLATFORM_IMAGE=new\nKOMODO_RELEASE_ID=v1\n');
});
test('accepts Komodo normalized command newlines and rejects another project hook',()=>{
 const stack={config:{pre_deploy:{command:'sh ./prepare.sh tooldeck\n'},file_paths:['/fixtures/komodo-images.yaml']}};
 validateIntegration(stack,config());
 stack.config.pre_deploy.command='sh ./prepare.sh mirrora\n';
 assert.throws(()=>validateIntegration(stack,config()),/not configured/);
});
test('rejects incomplete, duplicate, mutable or foreign image bundles', () => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'komodo-fixture-'));
  try {
    assert.throws(() => collectImages(config(), directory), /Incomplete/);
    const record = {key:'KOMODO_PLATFORM_IMAGE',image:`ghcr.io/moyuuuuuuuuuuu/komodo-tooldeck@sha256:${'b'.repeat(64)}`};
    fs.writeFileSync(path.join(directory,'platform.json'), JSON.stringify(record));
    assert.equal(collectImages(config(), directory).KOMODO_PLATFORM_IMAGE, record.image);
    record.image = 'ghcr.io/someone/other:latest';
    fs.writeFileSync(path.join(directory,'platform.json'), JSON.stringify(record));
    assert.throws(() => collectImages(config(), directory), /unpinned/);
    fs.writeFileSync(path.join(directory,'duplicate.json'), JSON.stringify(record));
    assert.throws(() => collectImages(config(), directory), /Incomplete/);
  } finally {fs.rmSync(directory,{recursive:true,force:true});}
});
test('server errors do not expose bodies or credentials', async () => {
  await assert.rejects(api('read/GetStack', {}, {base:'https://fixture.invalid',key:'fixture',secret:'fixture',fetcher:async()=>({ok:false,status:500,json:async()=>({error:'secret body'})})}), error=>!error.message.includes('secret body') && error.message.includes('500'));
});
test('reports proxy challenges without logging returned HTML',async()=>{
 await assert.rejects(api('read/GetStack',{}, {base:'https://fixture.invalid',key:'fixture',secret:'fixture',fetcher:async()=>({ok:false,status:403,headers:{get:()=> 'challenge'},json:async()=>{throw new Error('sensitive HTML body');}})}),error=>error.message.includes('403; Cloudflare challenge')&&!error.message.includes('sensitive HTML'));
});
test('waits for asynchronous success and rejects failed deployments', async () => {
  let calls=0;
  const connection={base:'https://fixture.invalid',key:'fixture',secret:'fixture',fetcher:async()=>({ok:true,status:200,json:async()=>++calls===1?{status:'InProgress'}:{status:'Complete',success:true}})};
  await waitForUpdate('fixture',connection,{sleep:async()=>{},timeout:1000});
  assert.equal(calls,2);
  connection.fetcher=async()=>({ok:true,status:200,json:async()=>({status:'Complete',success:false})});
  await assert.rejects(waitForUpdate('fixture',connection),/failed/);
});
test('a timeout never triggers a second deployment',async()=>{
 let clock=0;let reads=0;
 const connection={base:'https://fixture.invalid',key:'fixture',secret:'fixture',fetcher:async(url)=>{assert.ok(url.endsWith('/read/GetUpdate'));reads++;return{ok:true,status:200,json:async()=>({status:'InProgress'})};}};
 await assert.rejects(waitForUpdate('fixture',connection,{now:()=>clock,timeout:10,sleep:async()=>{clock+=10;}}),/may still be running/);
 assert.equal(reads,1);
});
