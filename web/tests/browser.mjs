import { chromium } from '@playwright/test'
import assert from 'node:assert/strict'
import { readFile, mkdir } from 'node:fs/promises'
import { createHash } from 'node:crypto'
import {resolve} from 'node:path'
const base=process.env.AIGC_TEST_URL
if(!base?.startsWith('http://127.0.0.1:'))throw new Error('requires isolated loopback test server')
const out=resolve('../docs/evidence');await mkdir(out,{recursive:true})
const b=await chromium.launch({headless:true,executablePath:process.env.CHROME_PATH||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'})
const context=await b.newContext({viewport:{width:1440,height:900},deviceScaleFactor:1,acceptDownloads:true})
const page=await context.newPage()
const pageErrors=[];page.on('pageerror',e=>pageErrors.push(e.message))
const external=[];await page.route('**/*',r=>{if(r.request().url().startsWith(base)||r.request().url().startsWith('data:'))return r.continue(); external.push(r.request().url());return r.abort()})
async function shot(name){await page.screenshot({path:resolve(out,name+'.png'),fullPage:true})}
const headers={'X-AIGC-Studio':'1','Content-Type':'application/json'}
try{
 await page.goto(base);await page.getByText('本地演示 · 输出固定测试素材，不调用 AI').waitFor()
 await shot('01-workspace')
 assert(await page.getByRole('button',{name:'开始生成'}).isDisabled())
 // Real file upload via browser file input. Asset persists and can be selected.
 await page.getByRole('button',{name:'素材库'}).click()
 await page.locator('input[type=file]').setInputFiles(resolve('../internal/provider/fixtures/demo.png'))
 await page.getByText('demo.png',{exact:true}).waitFor();await shot('02-library')
 await page.getByRole('button',{name:'创作工作台'}).click()
 await page.getByRole('button',{name:'图生视频',exact:true}).click()
 await page.getByRole('button',{name:'首帧图片'}).click()
 await page.locator('.picker-grid .asset-tile').first().click()
 await page.getByRole('textbox',{name:'提示词'}).fill('合成素材的图生视频演示，固定测试结果')
 assert(await page.getByRole('button',{name:'开始生成'}).isDisabled())
 await page.getByText('拥有这些素材的使用及上传授权').click()
 await page.getByRole('button',{name:'开始生成'}).click()
 await page.getByText('任务已创建').waitFor()
 await page.locator('.preview-card video').waitFor({timeout:18000})
 const media=await page.locator('.preview-card video').evaluate(async v=>{v.muted=true;await v.play();await new Promise(r=>setTimeout(r,500));return {width:v.videoWidth,height:v.videoHeight,time:v.currentTime,duration:v.duration}})
 assert(media.width===480&&media.height===270&&media.time>0)
 await shot('03-generated')
 const j=(await (await page.request.get(base+'/api/v1/jobs')).json())[0]
 assert.equal(j.state,'succeeded');assert(j.mock&&j.resultAssetId)
 const a=(await (await page.request.get(base+'/api/v1/assets')).json()).find(x=>x.id===j.resultAssetId)
 const range=await page.request.get(base+'/api/v1/assets/'+a.id+'/content',{headers:{Range:'bytes=0-127'}})
 assert.equal(range.status(),206);assert.equal((await range.body()).length,128)
 const download=page.waitForEvent('download');await page.locator('.preview-card').getByRole('button',{name:'保存'}).click();const d=await download
 const downloaded=await readFile(await d.path())
 const hash=createHash('sha256').update(downloaded).digest('hex');assert.equal(hash,a.sha256);assert.equal(downloaded.length,a.bytes)
 await page.getByRole('button',{name:'生成任务'}).click();await shot('04-jobs')
 // Verify face consent gate; only mock is submitted and label is explicit.
 await page.getByRole('button',{name:'创作工作台'}).click()
 await page.getByRole('button',{name:'AI 参照换脸'}).click()
 await page.getByRole('button',{name:'源人脸'}).click();await page.locator('.picker-grid .asset-tile').filter({hasText:'demo.png'}).click()
 await page.getByRole('button',{name:'目标图片'}).click();await page.locator('.picker-grid .asset-tile').filter({hasText:'demo.png'}).click()
 await page.getByRole('textbox',{name:'提示词'}).fill('合成测试图演示，不涉及任何真人')
 await page.getByText('拥有这些素材的使用及上传授权').click()
 assert(await page.getByRole('button',{name:'开始生成'}).isDisabled())
 await page.getByText('已获得源与目标两方的人脸使用授权').click()
 await shot('05-reference-face')
 await page.getByRole('button',{name:'开始生成'}).click()
 await page.locator('.preview-card .media-preview img').waitFor({timeout:18000})
 await shot('06-image-output')
 // Real provider settings save only an obviously synthetic session key; never call its external endpoint.
 await page.getByRole('button',{name:'供应商设置'}).click()
 await page.getByRole('button',{name:'新增供应商'}).click()
 await page.locator('input[type=password]').fill('TEST-SYNTHETIC-NOT-A-REAL-KEY')
 await page.getByRole('button',{name:'保存配置'}).click()
 await page.getByText('供应商配置已保存').waitFor();await page.getByRole('dialog').waitFor({state:'hidden'});await page.waitForTimeout(300)
 const list=await (await page.request.get(base+'/api/v1/providers')).json()
 assert(list.some(p=>p.kind==='openai_images'&&p.credentialReady));assert(!JSON.stringify(list).includes('TEST-SYNTHETIC'))
 await shot('07-provider-settings')
 assert.equal((await page.request.post(base+'/api/v1/jobs',{data:{}})).status(),403)
 assert.equal((await page.request.post(base+'/api/v1/jobs',{headers:{...headers,Origin:'https://untrusted.invalid'},data:{}})).status(),403)
 assert.equal((await page.request.post(base+'/api/v1/jobs',{headers,data:{providerId:'demo',request:{operation:'face_swap',prompt:'invalid',media:[]},authorizedFaces:false}})).status(),400)
 assert.equal((await page.request.post(base+'/api/v1/jobs',{headers,data:'{"providerId":"demo","providerId":"demo"}'})).status(),400)
 assert.equal(pageErrors.length,0,JSON.stringify(pageErrors));assert.equal(external.length,0,JSON.stringify(external))
 await page.setViewportSize({width:920,height:700});await page.getByRole('button',{name:'创作工作台'}).click();await shot('08-narrow')
 console.log(JSON.stringify({pass:true,media,downloadBytes:downloaded.length,sha256:hash,noPageErrors:pageErrors.length,noExternalRequests:external.length,providerKeyRedacted:true,consentGates:true,rangeStatus:range.status()}))
}finally{await b.close()}
