// @vitest-environment happy-dom
import {afterEach,expect,it,vi} from 'vitest'
import {cleanup,fireEvent,render,screen,waitFor} from '@testing-library/react'
import {DispatchAudio} from './DispatchAudio'

afterEach(()=>{cleanup();vi.restoreAllMocks();vi.unstubAllGlobals()})
it('releases recorded audio on assignment change',async()=>{
 const fetcher=vi.fn(async()=>new Response(new Uint8Array([1,2]),{headers:{'Content-Type':'audio/wav'}}))
 vi.stubGlobal('fetch',fetcher)
 vi.spyOn(URL,'createObjectURL').mockReturnValue('blob:synthetic')
 const revoke=vi.spyOn(URL,'revokeObjectURL').mockImplementation(()=>{})
 const view=render(<DispatchAudio key="a" number="a"/>)
 fireEvent.click(screen.getByText('Call recording'))
 await screen.findByText('Dispatch recording')
 expect(fetcher).toHaveBeenCalledWith('./api/mdt/recording/a',expect.objectContaining({cache:'no-store',method:'POST'}))
 view.rerender(<DispatchAudio key="b" number="b"/>)
 expect(revoke).toHaveBeenCalledWith('blob:synthetic')
 expect(view.container.querySelector('audio')).toBeNull()
})
it('mixes stereo samples split across packets and disconnects when stopped',async()=>{
 const start=vi.fn(),close=vi.fn(),samples=new Float32Array(1)
 vi.stubGlobal('AudioContext',class{
 currentTime=0
 resume=async()=>{}
 close=close
 createBuffer(){return {duration:1/16000,getChannelData:()=>samples}}
 createBufferSource(){return {connect:vi.fn(),start}}
 })
 const body=new ReadableStream({start(c){c.enqueue(new Uint8Array([0]));c.enqueue(new Uint8Array([64,0,32]))}})
 vi.stubGlobal('fetch',async()=>new Response(body,{headers:{'X-Audio-Channels':'2','X-Audio-Rate':'16000'}}))
 render(<DispatchAudio number="a"/>)
 fireEvent.click(screen.getByText('Listen live'))
 await waitFor(()=>expect(start).toHaveBeenCalled())
 expect(samples[0]).toBe(.375)
 fireEvent.click(screen.getByText('Stop audio'))
 expect(close).toHaveBeenCalled()
})
