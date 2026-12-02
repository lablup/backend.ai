import{$t as e}from"./lodash-DTqlnsfv.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
function t(e){let{origin:t,pathname:n}=new URL(e.trim()),r=n===`/`?`/models`:`${n}/models`;return new URL(r,t).toString()}var n=3e4;async function r(r,i){let a;try{a=await fetch(t(r),{headers:{Authorization:i?`Bearer ${i}`:``},signal:AbortSignal.timeout(n)})}catch(e){return{data:[],error:{kind:e instanceof DOMException&&(e.name===`TimeoutError`||e.name===`AbortError`)?`timeout`:`network`}}}if(!a.ok)return{data:[],error:{kind:`http`,status:a.status}};try{let t=await a.json();return e(t==null?void 0:t.data)?{data:t.data.map(e=>({id:e.id,name:e.id}))}:{data:[],error:{kind:`invalid-response`}}}catch{return{data:[],error:{kind:`invalid-response`}}}}export{r as t};
