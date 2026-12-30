import {useEffect,useRef,useState} from 'react'
import {Headphones,Square} from 'lucide-react'

export function DispatchAudio({number}:{number:string}){
 const active=useRef<AbortController|null>(null)
 const [mode,setMode]=useState('')
 const [note,setNote]=useState('')
 const [url,setUrl]=useState('')
 useEffect(()=>()=>active.current?.abort(),[number])
 function stop(){
  active.current?.abort()
  active.current=null
  setMode('');setUrl('');setNote('')
 }
 async function start(live:boolean){
  stop()
  const ctl=new AbortController()
  active.current=ctl
  const signal=ctl.signal
  setMode(live?'live':'replay')
  setNote(live?'Connecting…':'Loading recording…')
  let message=''
  try{
   const ctx=live?new AudioContext():null
   if(ctx){
    signal.addEventListener('abort',()=>void ctx.close(),{once:true})
    await ctx.resume()
   }
   const res=await fetch('./api/mdt/'+(live?'listen':'recording')+'/'+encodeURIComponent(number),{
    method:'POST',credentials:'same-origin',headers:{'X-BitDispatcher':'1'},cache:'no-store',signal})
   if(!res.ok||!res.body){
    message=res.status===403?'Assignment access required.':res.status===404||res.status===410?
    live?'No live call available.':'Recording unavailable or still processing.':'Audio unavailable. Try again.'
    return
   }
   if(!ctx){
    const blob=await res.blob()
    if(signal.aborted)return
    const src=URL.createObjectURL(blob)
    signal.addEventListener('abort',()=>URL.revokeObjectURL(src),{once:true})
    setUrl(src);setNote('Dispatch recording')
    return
   }
   const channels=Number(res.headers.get('X-Audio-Channels'))
   const rate=Number(res.headers.get('X-Audio-Rate'))
   if(![1,2].includes(channels)||rate<8000||rate>48000)throw Error()
   const reader=res.body.getReader()
   let tail=new Uint8Array(0),when=0
   setNote('Live · listen only')
   for(;;){
    const {done,value}=await reader.read()
    if(done||signal.aborted)break
    const bytes=new Uint8Array(tail.length+value.length)
    bytes.set(tail);bytes.set(value,tail.length)
    const frames=Math.floor(bytes.length/(2*channels))
    tail=bytes.slice(frames*channels*2)
    if(!frames)continue
    const pcm=new DataView(bytes.buffer)
    const buffer=ctx.createBuffer(1,frames,rate)
    const out=buffer.getChannelData(0)
    for(let i=0;i<frames;i++){
     let sum=0
     for(let j=0;j<channels;j++)sum+=pcm.getInt16((i*channels+j)*2,true)
     out[i]=sum/(32768*channels)
    }
    const node=ctx.createBufferSource()
    node.buffer=buffer;node.connect(ctx.destination)
    when=Math.max(when,ctx.currentTime+.04)
    if(when>ctx.currentTime+2)throw Error()
    node.start(when);when+=buffer.duration
   }
   message='Live audio ended.'
  }catch{message='Audio interrupted. Check your connection.'}
  finally{if(!signal.aborted&&message){stop();setNote(message)}}
 }
 return <div className="my-2 flex flex-wrap items-center gap-2" role="group" aria-label="Dispatch call audio">
 {mode?<button type="button" className="btn h-9" onClick={stop}><Square size={15}/> Stop audio</button>:<>
 <button type="button" className="btn h-9" onClick={()=>start(true)}><Headphones size={16}/> Listen live</button>
 <button type="button" className="btn h-9" onClick={()=>start(false)}>Call recording</button></>}
 <span role="status" className="text-sm text-slate-300">{note}</span>
 {url&&<audio className="w-full" controls controlsList="nodownload" src={url} onError={()=>{stop();setNote('Unable to play this recording.')}}/>}
 </div>
}
