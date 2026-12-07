import {afterEach,expect,it,vi} from 'vitest'
import {cleanup,fireEvent,render,screen,waitFor} from '@testing-library/react'
import Citations from './Citations'
import {api} from '../api'
afterEach(()=>{cleanup();vi.restoreAllMocks()})
it('offers catalog controls only in the admin portal and saves administrator fixed fines',async()=>{
 vi.spyOn(api,'get').mockImplementation(async(path)=>path==='/citations/meta'?{canConfigure:true,paymentsReady:false,emailReady:false}:{items:[]})
 const put=vi.spyOn(api,'put').mockResolvedValue({})
 const {unmount}=render(<Citations/>);await screen.findByText('No matching citations.')
 expect(screen.queryByLabelText('Administrator offense catalog')).toBeNull();unmount()
 render(<Citations configure/>);await screen.findByLabelText('Administrator offense catalog')
 fireEvent.change(screen.getByLabelText('Offense code'),{target:{value:'PARK'}})
 fireEvent.change(screen.getByLabelText('Offense description'),{target:{value:'Approved parking rule'}})
 fireEvent.change(screen.getByLabelText('Fixed fine (USD; zero for no fine)'),{target:{value:'25.00'}})
 fireEvent.submit(screen.getByRole('button',{name:'Save offense'}).closest('form')!)
 await waitFor(()=>expect(put).toHaveBeenCalledWith('/admin/citation-offenses',expect.objectContaining({code:'PARK',description:'Approved parking rule',amountCents:2500,active:true})))
})
