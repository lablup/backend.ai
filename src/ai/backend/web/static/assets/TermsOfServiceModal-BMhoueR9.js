import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,r as n}from"./framework-CVPMN6D0.js";import{K as r}from"./helper-D7yU-Rze.js";import{F as i,P as a}from"./ui-DN0-KC5t.js";import{t as o}from"./i18n-tvR15jpE.js";import{k as s}from"./DefaultProviders-CA85cwHm.js";import{V as c}from"./index-DmgHpAuW.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var l=e(t(),1),u=n(),d=()=>{let[e]=s(`selected_language`),t=globalThis.navigator.language&&globalThis.navigator.language.split(`-`)[0]===`ko`?`ko`:`en`,n=(0,l.useMemo)(()=>e?e===`ko`?`ko`:`en`:t,[e,t]),{data:i}=r({queryKey:[`privacyPolicy`,n],staleTime:18e5,gcTime:36e5,queryFn:()=>fetch(`/resources/documents/privacy-policy.${n}.html`).then(e=>e.text())});return(0,u.jsx)(c,{className:`bai-document-prose`,html:i})},f=({onRequestClose:e,...t})=>{let{t:n}=o();return(0,u.jsx)(a,{title:n(`webui.menu.PrivacyPolicy`),onCancel:e,footer:null,width:`80%`,...t,children:(0,u.jsx)(l.Suspense,{fallback:(0,u.jsx)(i,{rows:4}),children:(0,u.jsx)(d,{})})})},p=()=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let[e]=s(`selected_language`),t=globalThis.navigator.language&&globalThis.navigator.language.split(`-`)[0]===`ko`?`ko`:`en`,n=(0,l.useMemo)(()=>e?e===`ko`?`ko`:`en`:t,[e,t]),{data:i}=r({queryKey:[`termsOfService`,n],staleTime:18e5,gcTime:36e5,queryFn:()=>fetch(`/resources/documents/terms-of-service.${n}.html`).then(e=>e.text())});return(0,u.jsx)(c,{className:`bai-document-prose`,html:i})},m=({onRequestClose:e,...t})=>{let{t:n}=o();return(0,u.jsx)(a,{title:n(`webui.menu.TermsOfService`),onCancel:e,footer:null,width:`80%`,...t,children:(0,u.jsx)(l.Suspense,{fallback:(0,u.jsx)(i,{rows:4}),children:(0,u.jsx)(p,{})})})};export{f as n,m as t};
