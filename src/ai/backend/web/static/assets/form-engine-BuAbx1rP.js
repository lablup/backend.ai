import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{pr as t}from"./icons-Cm6SihIr.js";import{t as n}from"./jsx-runtime-BapUIyWk.js";/* empty css            */import{j as r}from"./usePressFeedback-2iW1mmwP.js";import{t as i}from"./useUicTranslator-B9Z8Xiy6.js";import{n as a}from"./catalog-BoL_bZxA.js";import{a as o}from"./context-LfNiHjlP.js";var s=Object.fromEntries([`label`,`type`,`len`,`min`,`max`,`pattern`].map(e=>[e,`\${${e}}`]));function c(e){let t=t=>e(t,s),n=e=>({len:t(`uic.Form.${e}Len`),min:t(`uic.Form.${e}Min`),max:t(`uic.Form.${e}Max`),range:t(`uic.Form.${e}Range`)});return{default:t(`uic.Form.default`),required:t(`uic.Form.required`),whitespace:t(`uic.Form.whitespace`),types:{string:t(`uic.Form.typeString`),number:t(`uic.Form.typeNumber`),object:t(`uic.Form.typeObject`),email:t(`uic.Form.typeEmail`),url:t(`uic.Form.typeUrl`)},string:n(`string`),number:n(`number`),array:n(`array`),pattern:{mismatch:t(`uic.Form.patternMismatch`)}}}var l=c((e,t)=>String(new r(a[e].defaultMessage,`en`).format(t)));function u(...e){let t={...l};return e.forEach(e=>{e&&Object.keys(e).forEach(n=>{let r=e[n],i=t[n];r&&typeof r==`object`&&i&&typeof i==`object`?t[n]={...i,...r}:t[n]=r})}),t}var d=e(t(),1),f=n();function p(){let e=i();return d.useMemo(()=>c(e),[e])}var m=({children:e,validateMessages:t,requiredMark:n,optionalLabel:r})=>{let i=d.useContext(o),a=d.useMemo(()=>({...i,...t===void 0?null:{validateMessages:t},...n===void 0?null:{requiredMark:n},...r===void 0?null:{optionalLabel:r}}),[i,t,n,r]);return(0,f.jsx)(o.Provider,{value:a,children:e})};
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Form engine, react-app entry: re-exports the engine (`@lablup/ui-common/Form`)
through `backend.ai-ui`'s `form-engine` alias, so `react/src` files keep
importing `../form-engine`. RE-EXPORTS ONLY, for the reason in
`packages/backend.ai-ui/src/form-engine/index.ts`.
*/
export{m as n,u as r,p as t};
