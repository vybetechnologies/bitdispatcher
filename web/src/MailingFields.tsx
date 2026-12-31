export function MailingFields(){
 return <details className="col-span-full text-sm">
 <summary className="cursor-pointer text-slate-300">Mailing address · optional for local searches</summary>
 <div className="mt-2 grid grid-cols-2 gap-2">
 <label className="label col-span-full">Street address<input name="street" className="input" autoComplete="off" maxLength={150}/></label>
 <label className="label col-span-full">City<input name="city" className="input" autoComplete="off" maxLength={80}/></label>
 <label className="label">State<input name="region" className="input uppercase" maxLength={2} placeholder="ND"/></label>
 <label className="label">ZIP code<input name="zip" className="input" maxLength={10} inputMode="numeric"/></label>
 </div></details>
}
