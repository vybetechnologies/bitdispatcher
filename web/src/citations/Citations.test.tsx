import {afterEach,expect,it,vi} from 'vitest'
import {cleanup,fireEvent,render,screen,waitFor} from '@testing-library/react'
import Citations,{cents} from './Citations'
import {api} from '../api'
afterEach(()=>{cleanup();vi.restoreAllMocks()})
it('requires authority selection before presenting the citation fields',async()=>{
 vi.spyOn(api,'get').mockImplementation(async(path)=>path==='/citations/offenses'?{items:[{code:'RULE',description:'Test violation',authority:'las-property',amountCents:0,active:true}]}:{items:[],paymentsReady:false,emailReady:false})
 render(<Citations/>);fireEvent.click(screen.getByRole('button',{name:'New citation'}))
 expect(screen.queryByLabelText('Linked person record ID')).toBeNull()
 fireEvent.click(screen.getByRole('button',{name:/Government-delegated citation/}))
 expect(screen.getByLabelText('Applicable rule / client authorization / government delegation reference')).toBeTruthy()
 expect(screen.getByLabelText('Linked person record ID')).toBeTruthy()
})
it('preserves no-fine notices and saves the selected authority with the person record link',async()=>{
 vi.spyOn(api,'get').mockImplementation(async(path)=>path==='/citations/offenses'?{items:[{code:'RULE',description:'Test violation',authority:'las-property',amountCents:0,active:true}]}:{items:[],paymentsReady:false,emailReady:false})
 const draft={number:'LAS-2026-000001',version:1,status:'draft',subject:{name:'Test Subject'},violations:[{code:'RULE',description:'Test violation',amountCents:0}],fine:false,amountCents:0}
 const post=vi.spyOn(api,'post').mockResolvedValue(draft)
 render(<Citations initialPerson="P1"/>);fireEvent.click(screen.getByRole('button',{name:'New citation'}));fireEvent.click(screen.getByRole('button',{name:/LAS property \/ contract/}))
 fireEvent.change(screen.getByLabelText('Applicable rule / client authorization / government delegation reference'),{target:{value:'Property rule fixture'}})
 fireEvent.change(screen.getByLabelText('Violation location'),{target:{value:'Synthetic property'}})
 await waitFor(()=>expect(screen.getByRole('option',{name:/RULE/})).toBeTruthy())
 fireEvent.change(screen.getByLabelText('Approved offense'),{target:{value:'RULE'}})
 fireEvent.click(screen.getByRole('button',{name:'Save draft'}))
 await waitFor(()=>expect(post).toHaveBeenCalledWith('/citations',expect.objectContaining({authority:'las-property',personId:'P1',fine:false,violations:[{code:'RULE',description:'Test violation',amountCents:0}]})))
})
it('converts decimal fines to exact cents and refuses negative or fractional-cent values',()=>{expect(cents('25.01')).toBe(2501);expect(cents('0.50')).toBe(50);expect(()=>cents('1.001')).toThrow();expect(()=>cents('-1')).toThrow()})
