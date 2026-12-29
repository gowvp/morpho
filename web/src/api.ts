import { Call } from '@wailsio/runtime'
export type Operation='text_to_video'|'image_to_video'|'reference_to_video'|'image_generate'|'image_edit'|'face_swap'
export const opLabels:Record<Operation,string>={text_to_video:'文生视频',image_to_video:'图生视频',reference_to_video:'参考视频',image_generate:'文生图片',image_edit:'图片编辑',face_swap:'AI 参照换脸'}
export const statusLabels:Record<string,string>={queued:'排队中',submitting:'提交中',running:'生成中',downloading:'下载中',succeeded:'已完成',failed:'失败',unknown_submission:'提交结果未知',download_failed:'下载失败',paused:'已暂停查询',cancelled:'已取消'}
export type Asset={id:string;name:string;mime:string;bytes:number;sha256:string;generated:boolean;mock:boolean;jobId?:string;createdAt:string}
export type ProviderKind={kind:string;operations:Operation[];defaultBaseUrl:string;requiresCredential:boolean}
export type Provider={id:string;name:string;kind:string;baseUrl:string;model:string;enabled:boolean;operations:Operation[];credentialReady:boolean;requiresCredential:boolean}
export type MediaRef={assetId?:string;url?:string;role:string}
export type GenerationRequest={operation:Operation;prompt:string;media:MediaRef[];duration?:number;ratio?:string;resolution?:string}
export type Job={id:string;providerName:string;providerId:string;providerKind:string;model:string;request:GenerationRequest;state:string;externalId?:string;resultAssetId?:string;error?:string;progress:number;mock:boolean;retryOf?:string;createdAt:string;updatedAt:string}
export type NewProvider={id?:string;name:string;kind:string;baseUrl:string;model:string;enabled:boolean;apiKey?:string;saveKey:boolean}
export type Consent={confirmCharge:boolean;authorizedMedia:boolean;authorizedFaces:boolean;confirmUnknown?:boolean}
async function req<T>(path:string,method='GET',data?:unknown):Promise<T>{
 const headers:Record<string,string>={}
 if(method!=='GET'){headers['X-AIGC-Studio']='1';if(!(data instanceof FormData))headers['Content-Type']='application/json'}
 const response=await fetch('/api/v1'+path,{method,headers,body:data instanceof FormData?data:data===undefined?undefined:JSON.stringify(data)})
 if(!response.ok){let msg='操作失败（'+response.status+'）';try{const j=await response.json();if(j.msg)msg=j.msg}catch{/* no raw provider data */}throw new Error(msg)}
 return response.json() as Promise<T>
}
export const api={
 catalog:()=>req<ProviderKind[]>('/catalog'),
 providers:()=>req<Provider[]>('/providers'),
 assets:()=>req<Asset[]>('/assets'),
 jobs:()=>req<Job[]>('/jobs'),
 saveProvider:(data:NewProvider)=>req<Provider>('/providers','POST',data),
 create:(providerId:string,request:GenerationRequest,consent:Consent)=>req<Job>('/jobs','POST',{providerId,request,...consent}),
 stop:(id:string)=>req<Job>('/jobs/'+encodeURIComponent(id)+'/stop','POST',{}),
 resume:(id:string)=>req<Job>('/jobs/'+encodeURIComponent(id)+'/resume','POST',{}),
 retry:(id:string,consent:Consent)=>req<Job>('/jobs/'+encodeURIComponent(id)+'/retry','POST',consent),
 import:async(file:File)=>{const f=new FormData();f.append('file',file);return req<Asset>('/assets','POST',f)}
}
export const assetURL=(id:string,download=false)=>'/api/v1/assets/'+encodeURIComponent(id)+'/content'+(download?'?download=1':'')
const binding='github.com/ixugo/aigc-studio/internal/desktop.Service.'
export const isNative=()=>!!(window as Window & {_wails?:unknown})._wails||window.location.hostname==='wails.localhost'
export const nativeImport=()=>Call.ByName(binding+'ImportFiles') as Promise<Asset[]>
export const saveAsset=async(asset:Asset)=>{if(isNative()){await Call.ByName(binding+'SaveAsset',asset.id);return}
 const a=document.createElement('a');a.href=assetURL(asset.id,true);a.download=asset.name;document.body.append(a);a.click();a.remove()}
export const providerNames:Record<string,string>={mock:'本地演示',openai_images:'OpenAI / 兼容图像',openai_compatible_video:'自有兼容视频网关',wan:'阿里云万相 3.0',kling:'可灵 4.0',seedance:'火山引擎 Seedance'}
export const bytesText=(n:number)=>n<1024?n+' B':n<1024*1024?(n/1024).toFixed(1)+' KB':(n/(1024*1024)).toFixed(1)+' MB'
