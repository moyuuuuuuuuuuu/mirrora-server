import fs from 'node:fs';
import net from 'node:net';

const config = JSON.parse(fs.readFileSync('.github/komodo/private-network.json','utf8'));
if (process.env.KOMODO_URL !== `https://${config.gateway}:9443`) throw new Error('Private gateway address mismatch');
const blockedPorts=[22,80,443,5000,5001,9120,9993];
await Promise.all(blockedPorts.map(port => new Promise((resolve,reject) => {
  const socket=net.createConnection({host:config.gateway,port});
  socket.setTimeout(2500);
  socket.once('connect',()=>{socket.destroy();reject(new Error(`Unexpected gateway port open: ${port}`));});
  socket.once('timeout',()=>{socket.destroy();resolve();});
  socket.once('error',()=>{socket.destroy();resolve();});
})));
const deniedPath=await fetch(`${process.env.KOMODO_URL}/read/ListServers`,{method:'POST',headers:{'Content-Type':'application/json'},body:'{}',redirect:'error',signal:AbortSignal.timeout(15000)});
if(deniedPath.status !== 404) throw new Error('Gateway permits an unexpected API path');
for (const other of ['tooldeck','mirrora','turtle-soup','xiaomi-note','drawing'].filter(name=>name!==config.stack)) {
  const response=await fetch(`${process.env.KOMODO_URL}/read/GetStack`,{method:'POST',headers:{'Content-Type':'application/json','X-Api-Key':process.env.KOMODO_API_KEY,'X-Api-Secret':process.env.KOMODO_API_SECRET},body:JSON.stringify({stack:other}),redirect:'error',signal:AbortSignal.timeout(15000)});
  const body=await response.json();
  if(response.ok || typeof body.error!=='string' || !body.error.includes('User does not have required permissions')) throw new Error('Cross-project access was not denied as expected');
}
console.log('Verified gateway TLS, blocked management ports, API path restrictions and denial of the other projects');
