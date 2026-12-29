import{i as e,r as t}from"./framework-CVPMN6D0.js";import{Dn as n,Yn as r,cr as i,kn as a}from"./ui-DN0-KC5t.js";import{t as o}from"./relay-B3Lw2zIC.js";import{t as s}from"./BAISelect-BGQL7HgM.js";import{t as c}from"./CheckboxInput-coELvT6C.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

`BAICheckbox` keeps antd's `Checkbox` surface (`checked`, `children` as the
inline label, `disabled`) over ui-common's `CheckboxInput`, which reads the
enclosing `Form.Item`'s status itself.

PILOT-DECISION — an unlabelled checkbox (a permission-matrix cell) falls back
to the translated `general.Select` as its `aria-label`, as `BAIButton`'s
icon-only fallback does.
*/
var l=e(),u=t(),d=e=>{"use memo";let t=(0,l.c)(25),r,i,o,s,d,f,p,m,h;t[0]===e?(r=t[1],i=t[2],o=t[3],s=t[4],d=t[5],f=t[6],p=t[7],m=t[8],h=t[9]):({checked:r,value:h,indeterminate:s,disabled:o,children:i,label:f,isLabelHidden:d,onChange:p,...m}=e,t[0]=e,t[1]=r,t[2]=i,t[3]=o,t[4]=s,t[5]=d,t[6]=f,t[7]=p,t[8]=m,t[9]=h);let{t:g}=a(),_;t[10]!==i||t[11]!==f?(_=f??n(i),t[10]=i,t[11]=f,t[12]=_):_=t[12];let v=_,y=v!==``,b=d??!y,x=s?`indeterminate`:h??r??!1,S;t[13]!==y||t[14]!==b||t[15]!==v||t[16]!==g?(S=b?y?v:g(`general.Select`):void 0,t[13]=y,t[14]=b,t[15]=v,t[16]=g,t[17]=S):S=t[17];let C=b?void 0:v,w;return t[18]!==o||t[19]!==p||t[20]!==m||t[21]!==x||t[22]!==S||t[23]!==C?(w=(0,u.jsx)(c,{...m,value:x,"aria-label":S,disabled:o,onChange:p,children:C}),t[18]=o,t[19]=p,t[20]=m,t[21]=x,t[22]=S,t[23]=C,t[24]=w):w=t[24],w},f=(function(){var e=[{alias:null,args:null,concreteType:`ProjectResourcePolicy`,kind:`LinkedField`,name:`project_resource_policies`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`BAIProjectResourcePolicySelectQuery`,selections:e,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`BAIProjectResourcePolicySelectQuery`,selections:e},params:{cacheID:`39cc27464533ff3c069e6a09e9c9f6d7`,id:null,metadata:{},name:`BAIProjectResourcePolicySelectQuery`,operationKind:`query`,text:`query BAIProjectResourcePolicySelectQuery {
  project_resource_policies {
    id
    name
  }
}
`}}})();f.hash=`14c444e2cf01f37216116304c1d4efa1`;var p=o(),m=({...e})=>{let{project_resource_policies:t}=(0,p.useLazyLoadQuery)(f,{},{});return(0,u.jsx)(s,{options:i(r(t,`name`),e=>({label:e==null?void 0:e.name,value:e==null?void 0:e.name})),showSearch:!0,...e})},h=/is already assigned to user/,g=e=>h.test(e.message)
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
;export{m as n,d as r,g as t};
