import{t as e}from"./jsx-runtime-BapUIyWk.js";import{n as t,t as n}from"./Skeleton-7NiiG1nY.js";import{t as r}from"./VStack-eC8llNC6.js";var i=e(),a=3,o=[140,180,100],s=`var(--size-element-sm)`,c=5,l=10,u=40,d=12,f=[[`45%`,`25%`],[`30%`,`40%`],[`55%`,`20%`]],p=`var(--size-element-sm)`;function m({rows:e=a,className:m,...h}){let g=0;return(0,i.jsxs)(r,{gap:3,align:`stretch`,className:[`uic-unit-grid-skeleton`,m].filter(Boolean).join(` `),...h,children:[(0,i.jsx)(t,{gap:3,align:`center`,children:o.map((e,t)=>(0,i.jsx)(n,{width:e,height:s,radius:2,index:g++},t))}),(0,i.jsx)(t,{gap:3,wrap:`wrap`,align:`center`,children:Array.from({length:c},(e,r)=>(0,i.jsxs)(t,{gap:1,align:`center`,children:[(0,i.jsx)(n,{width:l,height:l,radius:1,index:g++}),(0,i.jsx)(n,{width:u,height:d,radius:1,index:g++})]},r))}),Array.from({length:Math.max(0,e)},(e,r)=>{let a=f[r%f.length];return(0,i.jsx)(t,{gap:3,align:`center`,className:`uic-unit-grid-skeleton__row`,children:a.map((e,t)=>(0,i.jsx)(n,{width:e,height:p,radius:1,index:g++},t))},r)})]})}m.displayName=`UnitGridSkeleton`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

ui-common `UnitGridSkeleton` under its BUI name (FR-3569): the Suspense
fallback for `BAIResourceUnitGrid`.
*/
var h=m;export{h as t};
