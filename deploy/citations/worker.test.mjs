import {test} from 'node:test'
import assert from 'node:assert/strict'
import worker from './worker.mjs'
test('public host proxies only citation APIs and static assets, never CAD sessions',async()=>{
 const original=globalThis.fetch
 const calls=[]
 globalThis.fetch=async(url,options)=>{calls.push({url:String(url),options});return new Response('ok',{headers:{'set-cookie':'private=session'}})}
 try{
  for(const path of ['/api/auth/me','/api/admin/las-records','/api/mdt','/other','/assets/../api/state']){const result=await worker.fetch(new Request('https://citations.lakesareasecurity.com'+path));assert.equal(result.status,404)}
  const result=await worker.fetch(new Request('https://citations.lakesareasecurity.com/api/public/citations/lookup',{method:'POST',headers:{cookie:'session=private',authorization:'Bearer private','content-type':'application/json'},body:'{"number":"test","code":"test"}'}))
  assert.equal(result.status,200);assert.equal(result.headers.get('set-cookie'),null);assert.equal(calls[0].options.headers.get('cookie'),null);assert.equal(calls[0].options.headers.get('authorization'),null);assert.equal(calls[0].url,'https://cad.lakesareasecurity.com/api/public/citations/lookup')
 }finally{globalThis.fetch=original}
})
