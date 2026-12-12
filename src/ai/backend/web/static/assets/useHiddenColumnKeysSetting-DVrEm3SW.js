import{i as e,r as t}from"./framework-CVPMN6D0.js";import{Gr as n,cr as r}from"./ui-DN0-KC5t.js";import{ft as i}from"./lodash-sjKXaic9.js";import{c as a,i as o,r as s,u as c}from"./DataGrid2-CHpEHBZs.js";import{k as l}from"./DefaultProviders-B9kjq-ae.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

ui-common `LazyDataGridSettingsModal` under its BUI name (FR-4096, #11620):
`open` → `isOpen`, `required` → `isAlwaysVisible`, `disableReorder` →
`isReorderable`, and one `onRequestClose(result?)` for Apply, cancel and a
failed load. The strings come from ui-common's catalog.
*/
var u=e(),d=t(),f=()=>{"use memo";let e=(0,u.c)(4),{isOpen:t,close:n,triggerProps:r}=o(),i;return e[0]!==n||e[1]!==t||e[2]!==r?(i={open:t,close:n,triggerProps:r},e[0]=n,e[1]=t,e[2]=r,e[3]=i):i=e[3],i},p=e=>{"use memo";let t=(0,u.c)(21),n,r,i,a,o,c;t[0]===e?(n=t[1],r=t[2],i=t[3],a=t[4],o=t[5],c=t[6]):({open:o,columns:n,visibleColumnKeys:c,disableReorder:r,onRequestClose:a,...i}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=a,t[5]=o,t[6]=c);let l;t[7]===a?l=t[8]:(l=e=>{e||a(void 0)},t[7]=a,t[8]=l);let f;t[9]===n?f=t[10]:(f=n.map(m),t[9]=n,t[10]=f);let p=!r,h;t[11]===a?h=t[12]:(h=e=>a(e),t[11]=a,t[12]=h);let g;return t[13]!==i||t[14]!==o||t[15]!==l||t[16]!==f||t[17]!==p||t[18]!==h||t[19]!==c?(g=(0,d.jsx)(s,{...i,isOpen:o,onOpenChange:l,columns:f,visibleColumnKeys:c,isReorderable:p,onApply:h}),t[13]=i,t[14]=o,t[15]=l,t[16]=f,t[17]=p,t[18]=h,t[19]=c,t[20]=g):g=t[20],g};function m(e){return{key:e.key,label:e.label,isAlwaysVisible:e.required}}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

QA-FINDINGS Q-13 — "My Environments, RBAC Management 의 table settings modal
에서만 다른 스타일을 갖고 있습니다. 다른 컴포넌트와 동일한 스타일을 유지하도록
수정이 필요합니다."

There are two column-settings surfaces in the app. Most tables use the one
`BAITable` renders for its `tableSettings` prop
(`BAITableSettingModal`): a `Dialog` with a title+subtitle header, an
unlabelled search field, drag-to-reorder handles, locked required columns and
Cancel/Apply. The five tables that predate that prop — `RoleNodes` (RBAC
Management), `CustomizedImageList` (My Environments), `ImageList`,
`ContainerRegistryList`, `AgentSummaryList` — reach this component instead,
which drew its own `BAIModal` + `Form` with a LABELLED search field, a 220px
box, no reordering and OK/Cancel. Same job, visibly different modal.

So this component keeps its own prop contract and its own persistence, and
DELEGATES the rendering. Those five tables store visibility as
`hiddenColumnKeys` through `useHiddenColumnKeysSetting`, while
`tableSettings` stores a richer `columnOverrides` record (hidden + order +
width); migrating them is a storage change that would drop users' saved
columns on first load, and it is not what the report asks for. Delegating gets
one look out of one implementation with no storage change and no call-site
edit.

Two behaviours are deliberately NOT forwarded, because this contract cannot
carry them:

- **Drag-to-reorder** is disabled (`disableReorder`). `hiddenColumnKeys` has
nowhere to put an order, so an order the user set would be silently lost on
close. The shared modal already hides its grip handles in that mode.
- **Required columns** are not marked. `BAIColumnsType` carries `required`,
but these five call sites never set it, so nothing would render differently.

The label flattening also comes from the shared helper now. The local
`onChangeTitleToString` walked only the DIRECT string children of an element,
so a header nesting its text one level deeper (a tooltip'd header, an icon +
label pair) produced `undefined` and the row showed its raw column key —
the same class of defect as Q-12, one narrower.
*/
var h=e=>{"use memo";let t=(0,u.c)(17),{open:n,onRequestClose:a,columns:o,hiddenColumnKeys:s}=e,c,l,f,m;if(t[0]!==o||t[1]!==s||t[2]!==n){let e=r(o,g);c=p,l=n,f=e;let a;t[7]===s?a=t[8]:(a=s??[],t[7]=s,t[8]=a),m=i(r(e,`key`),a),t[0]=o,t[1]=s,t[2]=n,t[3]=c,t[4]=l,t[5]=f,t[6]=m}else c=t[3],l=t[4],f=t[5],m=t[6];let h;t[9]===a?h=t[10]:(h=e=>a(e?{selectedColumnKeys:e.selectedColumnKeys}:void 0),t[9]=a,t[10]=h);let _;return t[11]!==c||t[12]!==l||t[13]!==f||t[14]!==m||t[15]!==h?(_=(0,d.jsx)(c,{open:l,columns:f,visibleColumnKeys:m,disableReorder:!0,onRequestClose:h}),t[11]=c,t[12]=l,t[13]=f,t[14]=m,t[15]=h,t[16]=_):_=t[16],_};function g(e){let t=n(e.key);return{key:t,label:a(c(e)).trim()||t,required:!!e.required}}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var _=e=>{let[t,n]=l(`hiddenColumnKeys.${e}`);return[t,n]};export{h as n,f as r,_ as t};
