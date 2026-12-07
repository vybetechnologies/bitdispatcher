import {afterEach,expect,it,vi} from 'vitest'
import {cleanup,fireEvent,render,screen} from '@testing-library/react'
import Portal from './Portal'
afterEach(()=>{cleanup();vi.unstubAllGlobals();sessionStorage.clear()})
const citation={number:'LAS-2026-000001',name:'Test Subject',status:'issued',authority:'las-property',authorityRef:'Fixture rule',occurred:'2026-12-06T12:00:00Z',location:'Synthetic property',violations:[{code:'TEST',description:'Synthetic violation',amountCents:0}],fine:false,amountCents:0}
it('looks up one citation using both identifiers and keeps no-fine notices non-payable',async()=>{
 const fetch=vi.fn().mockResolvedValue(new Response(JSON.stringify({citation,paymentsReady:false})));vi.stubGlobal('fetch',fetch)
 render(<Portal/>);fireEvent.change(screen.getByLabelText('Citation number'),{target:{value:citation.number}});fireEvent.change(screen.getByLabelText('Access code'),{target:{value:'TESTCODE'}});fireEvent.click(screen.getByRole('button',{name:'Look up citation'}))
 await screen.findByText('NO FINE ASSESSED');expect(screen.queryByRole('button',{name:/Pay .* with Stripe/})).toBeNull()
 expect(fetch).toHaveBeenCalledWith('/api/public/citations/lookup',expect.objectContaining({credentials:'omit',body:JSON.stringify({number:citation.number,code:'TESTCODE'})}))
})
it('disables payment until the account is connected and does not claim a payment succeeded',async()=>{
 vi.stubGlobal('fetch',vi.fn().mockResolvedValue(new Response(JSON.stringify({citation:{...citation,fine:true,amountCents:2500},paymentsReady:false}))))
 render(<Portal/>);fireEvent.change(screen.getByLabelText('Citation number'),{target:{value:citation.number}});fireEvent.change(screen.getByLabelText('Access code'),{target:{value:'TESTCODE'}});fireEvent.click(screen.getByRole('button',{name:'Look up citation'}))
 const pay=await screen.findByRole('button',{name:'Pay $25.00 with Stripe'});expect((pay as HTMLButtonElement).disabled).toBe(true);expect(screen.getByText(/No payment has been taken/)).toBeTruthy()
})
