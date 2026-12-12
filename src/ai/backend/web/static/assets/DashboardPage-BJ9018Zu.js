import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{x as i}from"./router-D2WCgla4.js";import{G as a}from"./helper-D7yU-Rze.js";import{Z as o}from"./ui-DN0-KC5t.js";import{d as s}from"./misc-C85qb8Vi.js";import{t as c}from"./i18n-tvR15jpE.js";import{n as l,r as u,t as d}from"./panelCatalog-DZWsO8-1.js";import{z as f}from"./TotalResourceWithinResourceGroup-9kWtHqSr.js";import{u as p}from"./DefaultProviders-CA85cwHm.js";import{h as m}from"./index-DmgHpAuW.js";import{t as h}from"./useVFolderInvitations-CcpEnCz1.js";import g from"./SessionDetailAndContainerLogOpenerLegacy-C2NPDogU.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var _=n(),v=e(t(),1),y=`invitedFolders`,b=e=>{"use memo";let t=(0,_.c)(10),{project:n}=e,{t:r}=c(),{upsertNotification:i,clearNotification:a}=p(),[o]=h(n),s;t[0]!==a||t[1]!==o.length||t[2]!==r||t[3]!==i?(s=()=>{o.length<=0?a(y):i({key:y,message:r(`data.invitation.PendingInvitationsNotice`),to:{search:new URLSearchParams({invitation:`true`}).toString()},open:!0,duration:0})},t[0]=a,t[1]=o.length,t[2]=r,t[3]=i,t[4]=s):s=t[4];let l=(0,v.useEffectEvent)(s),u=o.length>0,d;t[5]===l?d=t[6]:(d=()=>{l()},t[5]=l,t[6]=d);let f=n==null?void 0:n.id,m;return t[7]!==u||t[8]!==f?(m=[u,f],t[7]=u,t[8]=f,t[9]=m):m=t[9],(0,v.useEffect)(d,m),null},x=e=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let t=e.startsWith(`?`)?e.slice(1):e;if(!t)return null;if(!t.includes(`=`))return{kind:`legacyGithub`,data:{url:`https://github.com/${t}`}};let n=new URLSearchParams(t);if(n.get(`type`)!==`url`)return null;try{let e=JSON.parse(n.get(`data`)??``);if(!e||typeof e!=`object`)return null;let{url:t,branch:r}=e;return{kind:`url`,data:{...typeof t==`string`?{url:t}:{},...typeof r==`string`?{branch:r}:{}}}}catch{return null}},S=e=>{let t=e.startsWith(`?`)?e.slice(1):e;if(!t.includes(`=`))return``;let n=new URLSearchParams(t);return n.delete(`type`),n.delete(`data`),n.toString()},C=r(),w=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,_.c)(14),t=i(),n=a(),r;e[0]===t.search?r=e[1]:(r=()=>x(t.search),e[0]=t.search,e[1]=r);let[s,c]=(0,v.useState)(r),u;e[2]!==t.hash||e[3]!==t.pathname||e[4]!==t.search||e[5]!==n?(u=()=>{x(t.search)&&n({pathname:t.pathname,search:S(t.search),hash:t.hash},{replace:!0})},e[2]=t.hash,e[3]=t.pathname,e[4]=t.search,e[5]=n,e[6]=u):u=e[6];let d=(0,v.useEffectEvent)(u),f;e[7]===d?f=e[8]:(f=()=>{d()},e[7]=d,e[8]=f);let p;e[9]===Symbol.for(`react.memo_cache_sentinel`)?(p=[],e[9]=p):p=e[9],(0,v.useEffect)(f,p);let m=!!s,h=s==null?void 0:s.data,g;e[10]===Symbol.for(`react.memo_cache_sentinel`)?(g=()=>c(null),e[10]=g):g=e[10];let y;return e[11]!==m||e[12]!==h?(y=(0,C.jsx)(o,{children:(0,C.jsx)(l,{open:m,initialTab:`notebook`,initialData:h,onCancel:g})}),e[11]=m,e[12]=h,e[13]=y):y=e[13],y},T=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,_.c)(14),{urlProjectName:t,resolvedId:n}=m(),r;e[0]!==n||e[1]!==t?(r=t&&n?{id:n,name:t}:null,e[0]=n,e[1]=t,e[2]=r):r=e[2];let i=r,a;e[3]===Symbol.for(`react.memo_cache_sentinel`)?(a={},e[3]=a):a=e[3];let o,c;e[4]===i?(o=e[5],c=e[6]):(o=(0,C.jsx)(u,{page:`project`,project:i,catalog:d,isRefetching:!1,queryRefs:a}),c=(0,C.jsx)(g,{project:i}),e[4]=i,e[5]=o,e[6]=c);let l;e[7]===Symbol.for(`react.memo_cache_sentinel`)?(l=(0,C.jsx)(w,{}),e[7]=l):l=e[7];let p;e[8]===i?p=e[9]:(p=(0,C.jsx)(s,{fallback:null,children:(0,C.jsx)(v.Suspense,{fallback:null,children:(0,C.jsx)(b,{project:i})})}),e[8]=i,e[9]=p);let h;return e[10]!==o||e[11]!==c||e[12]!==p?(h=(0,C.jsxs)(f,{children:[o,c,l,p]}),e[10]=o,e[11]=c,e[12]=p,e[13]=h):h=e[13],h};export{T as default};
