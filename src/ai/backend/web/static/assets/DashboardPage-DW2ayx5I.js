import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{S as i}from"./router-BAVgsFoR.js";import{G as a}from"./helper-DVZEHe3d.js";import{Z as o}from"./ui-Cg3KFr3t.js";import{f as s}from"./misc-BNc0QFgL.js";import{t as c}from"./i18n-tvR15jpE.js";import{n as l,r as u,t as d}from"./panelCatalog-H40TtDZG.js";import{z as f}from"./TotalResourceWithinResourceGroup-CH2Fwj4Q.js";import{u as p}from"./DefaultProviders-CzhMJg0D.js";import{A as m,h}from"./index-DaK1R0r2.js";import{t as g}from"./useVFolderInvitations-5Cs3k-Ss.js";import _ from"./SessionDetailAndContainerLogOpenerLegacy-DCv7785b.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var v=n(),y=e(t(),1),b=`invitedFolders`,x=e=>{"use memo";let t=(0,v.c)(10),{project:n}=e,{t:r}=c(),{upsertNotification:i,clearNotification:a}=p(),[o]=g(n),s;t[0]!==a||t[1]!==o.length||t[2]!==r||t[3]!==i?(s=()=>{o.length<=0?a(b):i({key:b,message:r(`data.invitation.PendingInvitationsNotice`),to:{search:new URLSearchParams({invitation:`true`}).toString()},open:!0,duration:0})},t[0]=a,t[1]=o.length,t[2]=r,t[3]=i,t[4]=s):s=t[4];let l=(0,y.useEffectEvent)(s),u=o.length>0,d;t[5]===l?d=t[6]:(d=()=>{l()},t[5]=l,t[6]=d);let f=n==null?void 0:n.id,m;return t[7]!==u||t[8]!==f?(m=[u,f],t[7]=u,t[8]=f,t[9]=m):m=t[9],(0,y.useEffect)(d,m),null},S=e=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let t=e.startsWith(`?`)?e.slice(1):e;if(!t)return null;if(!t.includes(`=`))return{kind:`legacyGithub`,data:{url:`https://github.com/${t}`}};let n=new URLSearchParams(t);if(n.get(`type`)!==`url`)return null;try{let e=JSON.parse(n.get(`data`)??``);if(!e||typeof e!=`object`)return null;let{url:t,branch:r}=e;return{kind:`url`,data:{...typeof t==`string`?{url:t}:{},...typeof r==`string`?{branch:r}:{}}}}catch{return null}},C=e=>{let t=e.startsWith(`?`)?e.slice(1):e;if(!t.includes(`=`))return``;let n=new URLSearchParams(t);return n.delete(`type`),n.delete(`data`),n.toString()},w=r(),T=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,v.c)(14),t=i(),n=a(),r=m(),s;e[0]===t.search?s=e[1]:(s=()=>S(t.search),e[0]=t.search,e[1]=s);let[c,u]=(0,y.useState)(s),d;e[2]!==t.hash||e[3]!==t.pathname||e[4]!==t.search||e[5]!==n?(d=()=>{S(t.search)&&n({pathname:t.pathname,search:C(t.search),hash:t.hash},{replace:!0})},e[2]=t.hash,e[3]=t.pathname,e[4]=t.search,e[5]=n,e[6]=d):d=e[6];let f=(0,y.useEffectEvent)(d),p;e[7]===f?p=e[8]:(p=()=>{f()},e[7]=f,e[8]=p);let h;e[9]===Symbol.for(`react.memo_cache_sentinel`)?(h=[],e[9]=h):h=e[9],(0,y.useEffect)(p,h);let g=!!c&&!r.isLoading&&!r.isMissing,_=c==null?void 0:c.data,b;e[10]===Symbol.for(`react.memo_cache_sentinel`)?(b=()=>u(null),e[10]=b):b=e[10];let x;return e[11]!==g||e[12]!==_?(x=(0,w.jsx)(o,{children:(0,w.jsx)(l,{open:g,initialTab:`notebook`,initialData:_,onCancel:b})}),e[11]=g,e[12]=_,e[13]=x):x=e[13],x},E=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,v.c)(16),{urlProjectName:t,resolvedId:n}=h(),r;e[0]!==n||e[1]!==t?(r=t&&n?{id:n,name:t}:null,e[0]=n,e[1]=t,e[2]=r):r=e[2];let i=r,a;e[3]===Symbol.for(`react.memo_cache_sentinel`)?(a={},e[3]=a):a=e[3];let o,c;e[4]===i?(o=e[5],c=e[6]):(o=(0,w.jsx)(u,{page:`project`,project:i,catalog:d,isRefetching:!1,queryRefs:a}),c=(0,w.jsx)(_,{project:i}),e[4]=i,e[5]=o,e[6]=c);let l=i==null?void 0:i.id,p;e[7]===l?p=e[8]:(p=(0,w.jsx)(T,{},l),e[7]=l,e[8]=p);let m;e[9]===i?m=e[10]:(m=(0,w.jsx)(s,{fallback:null,children:(0,w.jsx)(y.Suspense,{fallback:null,children:(0,w.jsx)(x,{project:i})})}),e[9]=i,e[10]=m);let g;return e[11]!==o||e[12]!==c||e[13]!==p||e[14]!==m?(g=(0,w.jsxs)(f,{children:[o,c,p,m]}),e[11]=o,e[12]=c,e[13]=p,e[14]=m,e[15]=g):g=e[15],g};export{E as default};
