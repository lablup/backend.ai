import{rr as e}from"./ui-DN0-KC5t.js";import{o as t,xt as n}from"./lodash-sjKXaic9.js"
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
;var r=e=>{let t=Math.max(0,Math.min(100,e));if(t<50)return 0;if(t>=80)return 4;let n=(t-50)/30;return 1+Math.min(2,Math.floor(n*3))},i=[`resource`,`kernel`],a=[`1`,`2`,`4`,`8`],o=[`serpentine`,`wordwrap`],s={gridMode:`resource`,gridResource:`cpu`,gridMetric:`cpu_util`,gridMemUnit:`1`,gridLayout:`serpentine`},c=[`RUNNING`,`RUNNING_DEGRADED`,`TERMINATING`],l=[`PENDING`,`SCHEDULED`,`PREPARING`,`PREPARED`,`PULLING`,`CREATING`],u=e=>l.includes(e),d=e=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Pure data layer for the session resource grid (FR-3570): slot-map parsing,
per-slot/metric utilization lookup, and session→unit-cell quantization.
Colors are passed in as resolved fill strings so this module stays
theme-agnostic and unit-testable.
*/
try{let t=JSON.parse(e||`{}`);return n(t)?t:{}}catch{return{}}},f=(t,n)=>{let r=d(t),i=e(r);return{slots:i?d(n):r,slotsAreRequested:i}},p=e=>e===`cpu`?`cpu_util`:e===`mem`?`mem`:`${e.split(`.`)[0].replace(/-/g,`_`)}_util`,m=e=>`${e.split(`.`)[0].replace(/-/g,`_`)}_mem`,h=e=>e.endsWith(`:mem`)?{slot:e.slice(0,-4),dimension:`mem`}:{slot:e,dimension:`util`},g=(e,t)=>(parseFloat(e[h(t).slot]??`0`)||0)>0,_=(e,t)=>{let n=e[t],r=n?parseFloat(n.pct??``):NaN;return Number.isFinite(r)?r:null},v=(e,t,n)=>{if(!c.includes(e))return null;let{slot:r,dimension:i}=h(n);return _(t,i===`mem`?m(r):p(r))},y=(e,t,n)=>c.includes(e)?_(t,n):null,b=(e,t)=>e===null||!Number.isFinite(e)?t.noData:t.bins[r(e)],x=(e,t)=>{let{mode:n,resource:r,metric:i,memUnitGiB:a,fills:o,maxUnits:s=256}=t;if(n===`kernel`){let t=e.kernels.slice(0,s).map(e=>({color:b(y(e.status,e.liveStat,i),o)}));return t.length>0?t:[{color:o.noData}]}let{slot:c,dimension:l}=h(r),u;if(l===`mem`){var d;let t=parseFloat(((d=e.liveStat[m(c)])==null?void 0:d.capacity)??``);u=Number.isFinite(t)&&t>0?t/(a*2**30):0}else{let t=parseFloat(e.slots[c]??`0`)||0;u=c===`mem`?t/(a*2**30):t}let f=Math.floor(u+1e-9),p=u-f,g=b(v(e.status,e.liveStat,r),o),_=Array.from({length:Math.min(f,s)},()=>({color:g}));return p>1e-6&&_.length<s&&_.push({color:g,fraction:p}),_.length>0?_:[{color:o.noData}]},S=e=>t([`cpu`,`mem`,...e.flatMap(e=>Object.keys(e.slots).filter(e=>e!==`cpu`&&e!==`mem`))]),C=e=>S(e).flatMap(t=>t!==`cpu`&&t!==`mem`&&e.some(e=>m(t)in e.liveStat)?[t,`${t}:mem`]:[t]),w=e=>t(e.flatMap(e=>e.kernels.flatMap(e=>Object.keys(e.liveStat)))).sort((e,t)=>{let n=e=>e.includes(`_util`)?0:e===`mem`?1:e.includes(`_mem`)?2:3;return n(e)-n(t)||e.localeCompare(t)});export{m as a,o as c,x as d,g as f,u as i,a as l,b as m,w as n,h as o,v as p,C as r,f as s,s as t,i as u};
