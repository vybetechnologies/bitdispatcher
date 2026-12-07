const origin='https://cad.lakesareasecurity.com'
const publicAPI=new Set(['/api/public/citations/lookup','/api/public/citations/checkout','/api/public/citations/stripe-webhook'])
export default {
 async fetch(request){
  const url=new URL(request.url)
  if(url.hostname!=='citations.lakesareasecurity.com')return new Response('Not found',{status:404})
  const api=publicAPI.has(url.pathname)
  const asset=url.pathname==='/'||['/las-logo.webp','/inter.woff2','/favicon.svg'].includes(url.pathname)||/^\/assets\/[a-zA-Z0-9._-]+$/.test(url.pathname)
  if((!api&&!asset)||(api&&request.method!=='POST')||(asset&&!['GET','HEAD'].includes(request.method)))return new Response('Not found',{status:404})
  const headers=new Headers(request.headers)
  headers.delete('cookie');headers.delete('authorization');headers.delete('host');headers.delete('x-forwarded-host')
  const target=new URL(url.pathname+url.search,origin)
  const response=await fetch(target,{method:request.method,headers,body:api?request.body:undefined,redirect:'manual'})
  const out=new Response(response.body,response)
  out.headers.delete('set-cookie')
  out.headers.set('Referrer-Policy','no-referrer');out.headers.set('X-Content-Type-Options','nosniff');out.headers.set('X-Frame-Options','DENY')
  out.headers.set('X-Robots-Tag','noindex, nofollow')
  if(api||url.pathname==='/')out.headers.set('Cache-Control','no-store')
  return out
 }
}
