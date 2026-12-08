import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{pr as t}from"./icons-Cm6SihIr.js";import{t as n}from"./compiler-runtime-B6mv2hSz.js";import{u as r}from"./DefaultProviders-BjEaWL4q.js";import{G as i,ht as a}from"./helper-CWEq2B-F.js";import{t as o}from"./jsx-runtime-BapUIyWk.js";/* empty css            */import{z as s}from"./TotalResourceWithinResourceGroup-Cc6PsTWr.js";import{t as c}from"./useTranslation-CYXq39wS.js";import{n as l,r as u,t as d}from"./panelCatalog-CxcXc5La.js";import{i as f}from"./useCurrentUserProjectRoles-DREiDlrV.js";import{en as p,xt as m}from"./index-D9lMgafb.js";import{t as h}from"./useVFolderInvitations-DdAj4bYy.js";import g from"./SessionDetailAndContainerLogOpenerLegacy-DwmcVxlp.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var _=n(),v=e(t(),1),y=`invitedFolders`,b=e=>{"use memo";let t=(0,_.c)(10),{project:n}=e,{t:i}=c(),{upsertNotification:a,clearNotification:o}=r(),[s]=h(n),l;t[0]!==o||t[1]!==s.length||t[2]!==i||t[3]!==a?(l=()=>{s.length<=0?o(y):a({key:y,message:i(`data.invitation.PendingInvitationsNotice`),to:{search:new URLSearchParams({invitation:`true`}).toString()},open:!0,duration:0})},t[0]=o,t[1]=s.length,t[2]=i,t[3]=a,t[4]=l):l=t[4];let u=(0,v.useEffectEvent)(l),d=s.length>0,f;t[5]===u?f=t[6]:(f=()=>{u()},t[5]=u,t[6]=f);let p=n==null?void 0:n.id,m;return t[7]!==d||t[8]!==p?(m=[d,p],t[7]=d,t[8]=p,t[9]=m):m=t[9],(0,v.useEffect)(f,m),null},x=e=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let t=e.startsWith(`?`)?e.slice(1):e;if(!t)return null;if(!t.includes(`=`))return{kind:`legacyGithub`,data:{url:`https://github.com/${t}`}};let n=new URLSearchParams(t);if(n.get(`type`)!==`url`)return null;try{let e=JSON.parse(n.get(`data`)??``);if(!e||typeof e!=`object`)return null;let{url:t,branch:r}=e;return{kind:`url`,data:{...typeof t==`string`?{url:t}:{},...typeof r==`string`?{branch:r}:{}}}}catch{return null}},S=e=>{let t=e.startsWith(`?`)?e.slice(1):e;if(!t.includes(`=`))return``;let n=new URLSearchParams(t);return n.delete(`type`),n.delete(`data`),n.toString()},C=o(),w=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,_.c)(14),t=a(),n=i(),r;e[0]===t.search?r=e[1]:(r=()=>x(t.search),e[0]=t.search,e[1]=r);let[o,s]=(0,v.useState)(r),c;e[2]!==t.hash||e[3]!==t.pathname||e[4]!==t.search||e[5]!==n?(c=()=>{x(t.search)&&n({pathname:t.pathname,search:S(t.search),hash:t.hash},{replace:!0})},e[2]=t.hash,e[3]=t.pathname,e[4]=t.search,e[5]=n,e[6]=c):c=e[6];let u=(0,v.useEffectEvent)(c),d;e[7]===u?d=e[8]:(d=()=>{u()},e[7]=u,e[8]=d);let f;e[9]===Symbol.for(`react.memo_cache_sentinel`)?(f=[],e[9]=f):f=e[9],(0,v.useEffect)(d,f);let m=!!o,h=o==null?void 0:o.data,g;e[10]===Symbol.for(`react.memo_cache_sentinel`)?(g=()=>s(null),e[10]=g):g=e[10];let y;return e[11]!==m||e[12]!==h?(y=(0,C.jsx)(p,{children:(0,C.jsx)(l,{open:m,initialTab:`notebook`,initialData:h,onCancel:g})}),e[11]=m,e[12]=h,e[13]=y):y=e[13],y},T=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,_.c)(14),{urlProjectName:t,resolvedId:n}=f(),r;e[0]!==n||e[1]!==t?(r=t&&n?{id:n,name:t}:null,e[0]=n,e[1]=t,e[2]=r):r=e[2];let i=r,a;e[3]===Symbol.for(`react.memo_cache_sentinel`)?(a={},e[3]=a):a=e[3];let o,c;e[4]===i?(o=e[5],c=e[6]):(o=(0,C.jsx)(u,{page:`project`,project:i,catalog:d,isRefetching:!1,queryRefs:a}),c=(0,C.jsx)(g,{project:i}),e[4]=i,e[5]=o,e[6]=c);let l;e[7]===Symbol.for(`react.memo_cache_sentinel`)?(l=(0,C.jsx)(w,{}),e[7]=l):l=e[7];let p;e[8]===i?p=e[9]:(p=(0,C.jsx)(m,{children:(0,C.jsx)(v.Suspense,{fallback:null,children:(0,C.jsx)(b,{project:i})})}),e[8]=i,e[9]=p);let h;return e[10]!==o||e[11]!==c||e[12]!==p?(h=(0,C.jsxs)(s,{children:[o,c,l,p]}),e[10]=o,e[11]=c,e[12]=p,e[13]=h):h=e[13],h};export{T as default};
