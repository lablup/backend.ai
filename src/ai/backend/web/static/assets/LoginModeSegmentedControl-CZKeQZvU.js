import{i as e,r as t}from"./framework-CVPMN6D0.js";import"./ui-DN0-KC5t.js";import{t as n}from"./i18n-tvR15jpE.js";import{n as r,t as i}from"./BAISegmentedControlItem-DTbPH-_x.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var a=e(),o=t(),s=e=>{"use memo";let t=(0,a.c)(20),{connectionMode:s,onConnectionModeChange:c,signinModeDisabled:l}=e,{t:u}=n(),d;t[0]===c?d=t[1]:(d=e=>c(e),t[0]=c,t[1]=d);let f;t[2]===u?f=t[3]:(f=u(`login.Login`,{postProcess:[]}),t[2]=u,t[3]=f);let p=!!l,m=typeof l==`object`?l.reason:void 0,h;t[4]===u?h=t[5]:(h=u(`login.SessionMode`),t[4]=u,t[5]=h);let g;t[6]===h?g=t[7]:(g=(0,o.jsx)(i,{value:`SESSION`,label:h}),t[6]=h,t[7]=g);let _;t[8]===u?_=t[9]:(_=u(`login.APIMode`),t[8]=u,t[9]=_);let v;t[10]===_?v=t[11]:(v=(0,o.jsx)(i,{value:`API`,label:_}),t[10]=_,t[11]=v);let y;return t[12]!==s||t[13]!==d||t[14]!==f||t[15]!==p||t[16]!==m||t[17]!==g||t[18]!==v?(y=(0,o.jsxs)(r,{value:s,onChange:d,layout:`fill`,"aria-label":f,disabled:p,disabledMessage:m,children:[g,v]}),t[12]=s,t[13]=d,t[14]=f,t[15]=p,t[16]=m,t[17]=g,t[18]=v,t[19]=y):y=t[19],y};export{s as default};
