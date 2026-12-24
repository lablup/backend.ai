import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,r as n}from"./framework-CVPMN6D0.js";import{Hn as r}from"./ui-Cg3KFr3t.js";import{Li as i,Qr as a,oi as o}from"./astryx-DnmuxL1V.js";import{t as s}from"./i18n-tvR15jpE.js";import{t as c}from"./lib-BsBaJsNk.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var l=e(t(),1),u=c(),d=n(),f=({copyable:e,defaultIcon:t,children:n,isDisabled:c,variant:f,...p})=>{let[m,h]=(0,l.useState)(!1),{t:g}=s(),_=async()=>{h(!0)};(0,l.useEffect)(()=>{if(m){let e=setTimeout(()=>{h(!1)},2e3);return()=>clearTimeout(e)}},[m]);let v=g(m?`sourceCodeViewer.Copied`:`sourceCodeViewer.Copy`),y=!!n;return(0,d.jsx)(r,{content:v,isEnabled:!c,isOpen:m?!0:void 0,children:(0,d.jsx)(u.CopyToClipboard,{text:(e==null?void 0:e.text)||``,onCopy:_,children:(0,d.jsx)(i,{label:y?n:v,isIconOnly:!y,isDisabled:c,icon:m?(0,d.jsx)(o,{}):t??(0,d.jsx)(a,{}),variant:f??(y?`secondary`:`ghost`),...p})})})};export{f as t};
