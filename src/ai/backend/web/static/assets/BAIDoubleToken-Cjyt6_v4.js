import{i as e,r as t}from"./framework-CVPMN6D0.js";import{X as n}from"./ui-DN0-KC5t.js";import{_i as r}from"./astryx-Bz8_Hhsn.js";import{t as i}from"./Token-CevgWM47.js";import{n as a,t as o}from"./BAITextHighlighter-Bbday6Kz.js";var s=t();function c({values:e=[],highlightKeyword:t}){if(e.length===0)return null;let n=e.map(e=>typeof e==`string`?{label:e,color:`blue`}:e),o=t!==void 0;return(0,s.jsx)(r,{gap:0,align:`center`,className:`uic-double-token`,children:n.map((e,n)=>{if(!e.label)return null;let r=e.endContent===void 0?o?(0,s.jsx)(a,{keyword:t,children:e.label}):void 0:e.endContent;return(0,s.jsx)(i,{className:`uic-double-token__item`,color:e.color??`blue`,label:e.label,isLabelHidden:r!==void 0,endContent:r},n)})})}c.displayName=`DoubleToken`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

ui-common `DoubleToken` under its BUI name (FR-4096): a welded run of Tokens
for a settled pair; the live counterpart is `BAIDoubleBadge`.
*/
var l=e(),u=e=>{"use memo";let t=(0,l.c)(11),r,i,a;t[0]===e?(r=t[1],i=t[2],a=t[3]):({values:a,highlightKeyword:r,...i}=e,t[0]=e,t[1]=r,t[2]=i,t[3]=a);let u;t[4]!==r||t[5]!==a?(u=a==null?void 0:a.map(e=>{if(typeof e==`string`)return e;let{copyable:t,...i}=e;return!t||i.endContent!==void 0?i:{...i,endContent:(0,s.jsx)(n,{copyable:{text:i.label},inheritColor:!0,children:r===void 0?i.label:(0,s.jsx)(o,{keyword:r,children:i.label})})}}),t[4]=r,t[5]=a,t[6]=u):u=t[6];let d=u,f;return t[7]!==r||t[8]!==i||t[9]!==d?(f=(0,s.jsx)(c,{...i,highlightKeyword:r,values:d}),t[7]=r,t[8]=i,t[9]=d,t[10]=f):f=t[10],f};export{u as t};
