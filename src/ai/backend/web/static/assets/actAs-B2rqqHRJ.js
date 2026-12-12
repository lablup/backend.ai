/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var e=()=>``,t=(typeof document<`u`?document.title:``)||`Backend.AI`,n=(e,n=t)=>e?`${e} · ${n}`:n,r=({pageLabel:t,actAsName:r,attentionCount:i=0})=>`${i>0?`(${i}) `:``}${r?`[${r}] `:``}${e()}${n(t)}`,i={},a=(e={})=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
i={...i,...e},document.title=r(i)},o=e=>{a({pageLabel:e})};
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
function s(){if(typeof crypto<`u`&&typeof crypto.randomUUID==`function`)return crypto.randomUUID();if(typeof crypto>`u`||typeof crypto.getRandomValues!=`function`)throw Error(`generateUUID requires crypto.randomUUID or crypto.getRandomValues`);return`10000000-1000-4000-8000-100000000000`.replace(/[018]/g,e=>{let t=Number(e);return(t^crypto.getRandomValues(new Uint8Array(1))[0]&15>>t/4).toString(16)})}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var c=`actAsHandoff`,l=`backendaiwebui.actAs`,u=`backendaiwebui.actAs.handoff.`,d=6e4,f=e=>{let t=e;return typeof(t==null?void 0:t.userId)==`string`&&t.userId.length>0&&typeof t.email==`string`&&typeof t.name==`string`&&(t.debug===void 0||typeof t.debug==`boolean`)},p=e=>{if(!e)return null;try{return JSON.parse(e)}catch{return null}},m=e=>{try{for(let t=localStorage.length-1;t>=0;t--){let n=localStorage.key(t);if(!(n!=null&&n.startsWith(u)))continue;let r=p(localStorage.getItem(n));(!r||e-r.createdAt>d)&&localStorage.removeItem(n)}}catch{}},h=()=>new URL(globalThis.isElectron?globalThis.electronInitialHref:`/`,window.location.href),g,_=null,v=()=>{try{let e=sessionStorage.getItem(l);if(e!==g){let t=p(e);g=e,_=f(t)?t:null}return _}catch{return null}},y=()=>{var e;return((e=v())==null?void 0:e.debug)===!0},b=e=>{let t=Date.now();m(t);let n=s(),r=u+n;try{localStorage.setItem(r,JSON.stringify({target:e,createdAt:t}))}catch{return!1}let i=h();i.hash=``,i.searchParams.set(c,n);let a=window.open(i.href,`_blank`);if(!a){try{localStorage.removeItem(r)}catch{}return!1}return a.opener=null,!0},x=()=>{let e=new URL(window.location.href),t=e.searchParams.get(c);if(!t)return;e.searchParams.delete(c),window.history.replaceState(window.history.state,``,e.href),globalThis.isElectron&&(globalThis.electronInitialHref=e.href);let n=u+t;try{let e=p(localStorage.getItem(n));localStorage.removeItem(n),e&&Date.now()-e.createdAt<=d&&f(e.target)&&sessionStorage.setItem(l,JSON.stringify(e.target))}catch{}},S=e=>{a({actAsName:e.name||e.email})},C=()=>{try{sessionStorage.removeItem(l)}catch{}window.close(),setTimeout(()=>{window.location.replace(h().href)},200)};export{y as a,o as c,v as i,a as l,S as n,b as o,C as r,s,x as t};
