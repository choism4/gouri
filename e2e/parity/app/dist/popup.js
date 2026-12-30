(async () => {
 const wait = () => new Promise(r=>setTimeout(r,900))
 let seq=0
 const send=(event,data)=>window.__TAURI_INTERNALS__.invoke('trace_obs',{doc:'popup',seq:++seq,event,data})
 const selected=await window.__TAURI_INTERNALS__.invoke("popup_case")
 await wait()
 for (const [i,open] of [()=>window.open(),()=>window.open(''),()=>window.open('about:blank'),()=>window.open('about:blank'),()=>window.open(),()=>window.open()].entries()){
  if(i!==selected) continue
  try {
   const p=open()
   if(!p){await send('null',{i});continue}
   p.document.write('<button>written</button>')
   p.document.close()
   await send('opened',{i,body:p.document.body.textContent,closed:p.closed})
   if(i===0 || i===2){p.close();p.close()}
   if(i===1 || i===3)p.setTimeout(p.close.bind(p),0)
   await wait()
   await wait()
   await send('after',{i,closed:p.closed})
  } catch(e){await send('error',{i,error:String(e)})}
 }
 await send('done',{})
})()
