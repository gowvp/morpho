import { createRequire } from 'node:module'
import { createHash } from 'node:crypto'
import { readFile, mkdir } from 'node:fs/promises'
import { resolve } from 'node:path'
import assert from 'node:assert/strict'

const nodeModules=process.env.MORPHO_NODE_MODULES||resolve('web/node_modules')
const require=createRequire(resolve(nodeModules,'../package.json'))
const {chromium}=require('@playwright/test')
if(!process.env.MORPHO_FIXTURE_READY||!process.env.MORPHO_EVIDENCE)throw Error('private fixture descriptor and evidence required')
const {url,secret,source,destination}=JSON.parse(await readFile(process.env.MORPHO_FIXTURE_READY,'utf8'))
assert(url.startsWith('http://127.0.0.1:'))
const out=resolve(process.env.MORPHO_EVIDENCE);await mkdir(out,{recursive:true})
const browser=await chromium.launch({headless:true,executablePath:process.env.CHROME_PATH||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'})
const context=await browser.newContext({viewport:{width:1320,height:880},deviceScaleFactor:1,extraHTTPHeaders:{'X-Morpho-Fixture':secret}})
const page=await context.newPage()
const errors=[],external=[]
page.on('pageerror',e=>errors.push(e.message))
await page.route('**/*',r=>{const target=r.request().url();if(target.startsWith(url+'/')||target.startsWith('data:')||target.startsWith('blob:'))return r.continue();external.push(target);return r.abort()})
const bind='github.com/gowvp/morpho/internal/desktop.Service.'
try{
 assert.equal((await fetch(url+'/')).status,403)
 // The framework's IPC endpoint must also reject requests without fixture authorization.
 const unauthorized=await fetch(url+'/wails/runtime',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({object:0,method:0})})
 assert.equal(unauthorized.status,403)
 await page.goto(url)
 await page.getByText('本地演示 · 输出固定测试素材，不调用 AI').waitFor({timeout:12000})
 await page.screenshot({path:resolve(out,'wails-page.png')})
 const bindingResult=await page.evaluate(async bind=>{
   const {Call,System}=await import('/wails/runtime.js')
   const desktop=System.IsDesktop()
   const rows=await Call.ByName(bind+'ImportFiles')
   if(!Array.isArray(rows)||rows.length!==1||!rows[0].id)throw Error('unexpected native-style result')
   await Call.ByName(bind+'SaveAsset',rows[0].id)
   let invalid=false
   try{await Call.ByName(bind+'SaveAsset','/arbitrary/path')}catch{invalid=true}
   let unknown=false
   try{await Call.ByName(bind+'ServiceShutdown')}catch{unknown=true}
   return {desktop,rows,invalid,unknown}
 },bind)
 assert.equal(bindingResult.desktop,false)
 assert(bindingResult.invalid&&bindingResult.unknown)
 const imported=bindingResult.rows[0]
 const src=await readFile(source), dest=await readFile(destination)
 const sha=v=>createHash('sha256').update(v).digest('hex')
 assert.equal(sha(src),sha(dest));assert.equal(sha(src),imported.sha256)
 assert.equal(imported.bytes,src.length)
 const apiAssets=await (await page.request.get(url+'/api/v1/assets')).json()
 assert(apiAssets.some(row=>row.id===imported.id))
 const content=await page.request.get(url+'/api/v1/assets/'+imported.id+'/content',{headers:{Range:'bytes=0-127'}})
 assert.equal(content.status(),206);assert.equal((await content.body()).length,128)
 await page.getByRole('button',{name:'素材库'}).click()
 await page.getByText('synthetic.png',{exact:true}).waitFor()
 await page.screenshot({path:resolve(out,'wails-library.png')})
 assert.equal(errors.length,0,JSON.stringify(errors))
 assert.equal(external.length,0,JSON.stringify(external))
 console.log(JSON.stringify({pass:true,actualWailsServerBinding:true,desktop:false,picker:'fixed synthetic test files; not native OS dialogs',unauthorizedStatus:unauthorized.status,sha256:sha(src),bytes:src.length,invalidIDDenied:true,lifecycleNotBound:true,rangeStatus:content.status(),noPageErrors:errors.length,noExternalRequests:external.length}))
}finally{await browser.close()}
