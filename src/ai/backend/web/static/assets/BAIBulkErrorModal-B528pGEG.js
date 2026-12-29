import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{i as t,r as n}from"./framework-CVPMN6D0.js";import{L as r,Un as i}from"./ui-DN0-KC5t.js";import{Wr as a,_i as o,b as s,gi as c}from"./astryx-Bz8_Hhsn.js";import{x as l}from"./misc-C85qb8Vi.js";import{a as u,s as d,t as f}from"./DataGrid2-CHpEHBZs.js";var p=n(),m=720,h=10;function g({columns:e,data:t,idKey:n,description:l,descriptionTitle:u,title:d,width:g=m,..._}){let v=i();return(0,p.jsx)(r,{..._,width:g,title:d??(0,p.jsxs)(o,{gap:2,align:`center`,children:[(0,p.jsx)(a,{color:`currentColor`,size:`1em`,className:`uic-bulk-error-modal__icon`,"aria-hidden":!0}),v(`uic.BulkErrorModal.title`)]}),footer:null,children:(0,p.jsxs)(c,{gap:3,align:`stretch`,children:[l?(0,p.jsx)(s,{status:`error`,title:u??v(`uic.BulkErrorModal.errorOccurred`),description:l}):null,(0,p.jsx)(f,{columns:e,data:t,idKey:n,scrollWidth:`max-content`,pagination:{pageSize:h,hasPageSizeSelector:!1,isHiddenOnSinglePage:!0},isResizable:!1,density:`compact`,dividers:`grid`})]})})}var _=t(),v=e(l(),1),y=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

ui-common `BulkErrorModal` under its BUI name (FR-4096): `open` → `isOpen`,
`onRequestClose` → `onOpenChange(false)`, `alertDescription` → `description`,
and BAITable's `columns` / `dataSource` translated as BAITable does. The
header takes BAIModal's geometry; the strings come from ui-common's catalog.
*/
let t=(0,_.c)(22),n,r,i,a,o,s,c;t[0]===e?(n=t[1],r=t[2],i=t[3],a=t[4],o=t[5],s=t[6],c=t[7]):({open:c,columns:r,dataSource:i,alertDescription:n,onRequestClose:s,headerClassName:a,...o}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=a,t[5]=o,t[6]=s,t[7]=c);let l=c!==void 0&&c,f;t[8]===s?f=t[9]:(f=e=>{e||s()},t[8]=s,t[9]=f);let m;t[10]===a?m=t[11]:(m=(0,v.default)(`bai-modal__header`,a),t[10]=a,t[11]=m);let h;t[12]===r?h=t[13]:(h=d(u(r)),t[12]=r,t[13]=h);let y;return t[14]!==n||t[15]!==i||t[16]!==o||t[17]!==l||t[18]!==f||t[19]!==m||t[20]!==h?(y=(0,p.jsx)(g,{...o,isOpen:l,onOpenChange:f,headerClassName:m,columns:h,data:i,description:n}),t[14]=n,t[15]=i,t[16]=o,t[17]=l,t[18]=f,t[19]=m,t[20]=h,t[21]=y):y=t[21],y};export{y as t};
