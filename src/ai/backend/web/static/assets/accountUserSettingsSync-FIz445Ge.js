import{I as e,L as t,N as n,P as r,R as i,dt as a,i as o,z as s}from"./DefaultProviders-BjEaWL4q.js";import{Bt as c,at as l}from"./lodash-DTqlnsfv.js";import{i as u,n as d,r as f}from"./useAppConfig-C9TQEqh-.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var p=null,m=({store:m=o,send:h=()=>u(m),onError:g})=>{var _;p==null||p();let{status:v,configs:y}=m.get(f);if(v!==`loaded`)return()=>{};let b=!!a(),x=c((_=y.userConfig)==null?void 0:_[n]);x&&!b&&t(localStorage),i(h,e=>g(`Failed to save user settings`,e));let S=x||b?{}:e(localStorage);l(S)||(d(m,[n],S),h().then(()=>t(localStorage)).catch(e=>g(`Failed to copy user settings to userConfig`,e)));let C=()=>{document.visibilityState===`hidden`&&r()};document.addEventListener(`visibilitychange`,C),window.addEventListener(`pagehide`,r);let w=()=>{document.removeEventListener(`visibilitychange`,C),window.removeEventListener(`pagehide`,r),s(),p===w&&(p=null)};return p=w,w},h=()=>p==null?void 0:p();export{m as startAccountUserSettingsSync,h as stopAccountUserSettingsSync};
