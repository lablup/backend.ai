/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var e=e=>{let t=e==null?void 0:e.announcement;return t&&typeof t==`object`&&!Array.isArray(t)?t:void 0},t=(e,t)=>{let n=e&&typeof e==`object`&&!Array.isArray(e)?{...e}:{};return t===void 0?delete n.announcement:n.announcement=t,Object.keys(n).length>0?n:void 0},n=e=>{let t=Array.from(e.trim());return t.length>120?`${t.slice(0,120).join(``).trimEnd()}…`:t.join(``)},r=e=>(e.body??``).trim().length>0||Array.from(e.title.trim()).length>120,i=e=>!!(e!=null&&e.enabled)&&e.title.trim().length>0;export{t as a,n as i,i as n,e as r,r as t};
