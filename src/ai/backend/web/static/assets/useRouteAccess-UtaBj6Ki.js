import{S as e}from"./router-D2WCgla4.js";import{h as t,p as n,u as r}from"./index-DmgHpAuW.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var i=()=>{"use memo";let i=e(),a=n(),{isInvalid:o}=t(),{isCurrentPageBlocked:s}=r();if(o)return`defer`;let c;for(let e=i.length-1;e>=0;e--){var l;let t=(l=i[e])==null?void 0:l.handle;if(t!=null&&t.notFound)break;if(t!=null&&t.access){c=t.access;break}}return c&&!(c===`superadmin`||c===`admin`?a===`superadmin`:a!==`none`)?`unauthorized`:s?`blocked`:`allowed`};export{i as t};
