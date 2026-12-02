import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{Rn as t,pn as n,pr as r}from"./icons-Cm6SihIr.js";import{t as i}from"./jsx-runtime-BapUIyWk.js";import{t as a}from"./Tooltip-D19T2WA4.js";import{t as o}from"./Button-DLHLqFcE.js";import{t as s}from"./useTranslation-CYXq39wS.js";import{t as c}from"./lib-4lwCNTMC.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var l=e(r(),1),u=c(),d=i(),f=({copyable:e,defaultIcon:r,children:i,isDisabled:c,variant:f,...p})=>{let[m,h]=(0,l.useState)(!1),{t:g}=s(),_=async()=>{h(!0)};(0,l.useEffect)(()=>{if(m){let e=setTimeout(()=>{h(!1)},2e3);return()=>clearTimeout(e)}},[m]);let v=g(m?`sourceCodeViewer.Copied`:`sourceCodeViewer.Copy`),y=!!i;return(0,d.jsx)(a,{content:c?void 0:v,isOpen:m?!0:void 0,children:(0,d.jsx)(u.CopyToClipboard,{text:(e==null?void 0:e.text)||``,onCopy:_,children:(0,d.jsx)(o,{label:y?i:v,isIconOnly:!y,isDisabled:c,icon:m?(0,d.jsx)(t,{}):r??(0,d.jsx)(n,{}),variant:f??(y?`secondary`:`ghost`),...p})})})};export{f as t};
