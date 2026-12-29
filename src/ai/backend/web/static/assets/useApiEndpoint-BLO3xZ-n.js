import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t}from"./framework-CVPMN6D0.js";import{U as n}from"./router-D2WCgla4.js";import{o as r}from"./useWebUIConfig-B2nW2rV8.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var i=e(t(),1),a=()=>{let e=n(r);return(0,i.useMemo)(()=>{let t=localStorage.getItem(`backendaiwebui.api_endpoint`);return t?t.replace(/^"+|"+$/g,``):e!=null&&e.api_endpoint?e.api_endpoint:``},[e])};export{a as t};
