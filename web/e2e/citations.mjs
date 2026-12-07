// Synthetic UI verification only: no real citations, emails or payments.
import {chromium} from '@playwright/test'
import {createServer} from 'node:http'
import {readFile,mkdir} from 'node:fs/promises'
import {resolve,extname} from 'node:path'
import assert from 'node:assert/strict'
const root=resolve('../internal/web/dist'),out=resolve('../docs/screenshots/citations')
await mkdir(out,{recursive:true})
const types={'.html':'text/html','.js':'application/javascript','.mjs':'application/javascript','.css':'text/css','.woff2':'font/woff2','.webp':'image/webp'}
const server=createServer(async(req,res)=>{try{const path=new URL(req.url,'http://localhost').pathname;const file=resolve(root,'.'+(path==='/'?'/index.html':path));if(!file.startsWith(root))throw Error();res.setHeader('Content-Type',types[extname(file)]||'application/octet-stream');res.end(await readFile(file))}catch{res.statusCode=404;res.end()}})
await new Promise(r=>server.listen(5181,'127.0.0.1',r))
const browser=await chromium.launch({channel:'chrome',headless:true})
const now=new Date().toISOString(),errors=[]
let adminMode=false,offenseSaved=false
let fixture={number:'LAS-2026-000001',version:2,status:'issued',personId:'P-TEST',subject:{name:'TEST SUBJECT'},name:'TEST SUBJECT',authority:'las-property',authorityRef:'Synthetic property rule 4',officer:'Test Officer',badge:'TEST-1',occurred:now,location:'Synthetic test property',violations:[{code:'TEST',description:'Synthetic parking violation',amountCents:2500}],fine:true,amountCents:2500,due:'2026-12-31',issued:now,accessCode:'SYNTHETIC-CODE'}
try{
 const context=await browser.newContext({viewport:{width:1440,height:950}})
 const page=await context.newPage();page.on('pageerror',e=>errors.push(String(e)))
 const paths=[]
 await page.route('**/api/**',async route=>{const req=route.request(),path=new URL(req.url()).pathname.slice(4);paths.push(path);let data={}
  if(path==='/public/citations/lookup')data={citation:fixture,paymentsReady:false}
  else if(path==='/auth/me')data={signedIn:true,session:{username:'fixture',name:'Test Officer',role:adminMode?'admin':'field',duty:adminMode?'admin':'field',mdtUnit:'TEST-01'}}
  else if(path==='/citations/offenses')data={items:[{code:'TEST',description:'Synthetic warning',authority:'client-authorized',amountCents:0,active:true}]}
  else if(path==='/auth/modules')data={modules:[{id:'admin',label:'Administration',path:'/admin'},{id:'mdt',label:'MDT',path:'/mdt'}]}
  else if(path==='/me/views')data={items:[]}
  else if(path==='/state')data={seq:1,serverTime:now,settings:{},units:{},incidents:{},stations:{}}
  else if(path==='/citations/meta')data={paymentsReady:false,emailReady:false,canConfigure:adminMode}
  else if(path==='/admin/citation-offenses'&&req.method()==='PUT'){const body=JSON.parse(req.postData());assert.equal(body.amountCents,2500);assert.equal(body.code,'PARK');offenseSaved=true;data={...body,version:1}}
  else if(path==='/citations'&&req.method()==='GET')data={items:[fixture]}
  else if(path==='/citations'&&req.method()==='POST'){fixture={...fixture,...JSON.parse(req.postData()),number:'LAS-2026-000002',version:1,status:'draft'};data=fixture}
  else if(path.endsWith('/issue')){fixture={...fixture,status:'issued',version:2};data=fixture}
  else if(path==='/me/keys')data={profile:{id:'fixture',bindings:[]},actions:{},tested:[]}
  await route.fulfill({json:data})
 })
 await page.goto('http://127.0.0.1:5181/#/citations')
 await page.getByLabel('Citation number',{exact:true}).fill(fixture.number)
 await page.getByLabel('Access code',{exact:true}).fill('SYNTHETIC-CODE')
 await page.getByRole('button',{name:'Look up citation',exact:true}).click()
 await page.getByRole('button',{name:'Pay $25.00 with Stripe',exact:true}).waitFor()
 assert(await page.getByRole('button',{name:'Pay $25.00 with Stripe',exact:true}).isDisabled())
 assert(!paths.includes('/auth/me'),'Public portal requested a CAD session')
 await page.screenshot({path:out+'/public-desktop.png',fullPage:true})
 await page.setViewportSize({width:390,height:844})
 assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'Portal overflows horizontally')
 await page.getByRole('button',{name:'Print / Save PDF',exact:true}).scrollIntoViewIfNeeded()
 await page.screenshot({path:out+'/public-phone.png'})
 fixture={...fixture,fine:false,amountCents:0,violations:[{code:'TEST',description:'Synthetic warning',amountCents:0}]}
 await page.getByRole('button',{name:'Refresh status',exact:true}).click()
 await page.getByText('NO FINE ASSESSED',{exact:true}).waitFor()
 assert.equal(await page.getByRole('button',{name:/Pay .* with Stripe/}).count(),0)
 await page.setViewportSize({width:1440,height:950})
 await context.addInitScript(()=>{class Stream{addEventListener(name,fn){if(name==='hello')setTimeout(fn,0)}close(){}}window.EventSource=Stream})
 await page.goto('http://127.0.0.1:5181/#/citations/manage');await page.reload()
 await page.getByRole('button',{name:'New citation',exact:true}).click()
 assert.equal(await page.getByLabel('Linked person record ID',{exact:true}).count(),0)
 for(const authority of ['LAS property / contract','Client-authorized citation','Government-delegated citation']){
  await page.getByRole('button',{name:new RegExp(authority.replace(/[.*+?^${}()|[\]\\]/g,'\\$&'))}).click()
  await page.getByLabel('Linked person record ID',{exact:true}).waitFor()
  await page.getByRole('button',{name:'Change authority',exact:true}).click()
 }
 await page.getByRole('button',{name:/Client-authorized citation/}).click()
 await page.getByLabel('Applicable rule / client authorization / government delegation reference',{exact:true}).fill('Synthetic client authorization')
 await page.getByLabel('Linked person record ID',{exact:true}).fill('P-TEST')
 await page.getByLabel('Violation location',{exact:true}).fill('Synthetic property')
 await page.getByLabel('Approved offense').selectOption('TEST')
 await page.screenshot({path:out+'/officer-editor.png',fullPage:true})
 await page.getByRole('button',{name:'Issue citation',exact:true}).click()
 await page.getByText('LAS-2026-000002 · issued',{exact:true}).waitFor()
 adminMode=true
 await page.goto('http://127.0.0.1:5181/#/admin/citations');await page.reload()
 try{await page.getByLabel('Offense code',{exact:true}).fill('PARK',{timeout:5000})}catch(e){console.log(JSON.stringify({errors,body:await page.locator('body').innerText(),paths}));throw e}
 await page.getByLabel('Offense description',{exact:true}).fill('Synthetic administrator rule')
 await page.getByLabel('Fixed fine (USD; zero for no fine)',{exact:true}).fill('25.00')
 await page.getByRole('button',{name:'Save offense',exact:true}).click()
 await page.waitForFunction(()=>document.querySelector('input[maxlength="80"]').value==='')
 assert(offenseSaved,'Admin catalog form did not save')
 await page.screenshot({path:out+'/admin-catalog.png',fullPage:true})
 assert.equal(errors.length,0,errors.join('\n'))
 console.log(JSON.stringify({passed:true,publicDesktop:true,publicPhone:true,authorityTypes:3,noFine:true,syntheticIssuance:true,errors}))
 await context.close()
}finally{await browser.close();await new Promise(r=>server.close(r))}
