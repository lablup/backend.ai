import{i as e}from"./actAs-B2rqqHRJ.js";import{rr as t}from"./ui-DN0-KC5t.js";import{xt as n}from"./lodash-sjKXaic9.js";import{F as r,I as i,L as a,M as o,P as s,i as c,j as l}from"./DefaultProviders-CA85cwHm.js";import{i as u,n as d,r as f}from"./useAppConfig-oKV--KZ2.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var p=null,m=({store:m=c,send:h=()=>u(m),onError:g})=>{var _;p==null||p();let{status:v,configs:y}=m.get(f);if(v!==`loaded`)return()=>{};let b=!!e(),x=n((_=y.userConfig)==null?void 0:_[l]);x&&!b&&r(localStorage),i(h,e=>g(`Failed to save user settings`,e));let S=x||b?{}:s(localStorage);t(S)||(d(m,[l],S),h().then(()=>r(localStorage)).catch(e=>g(`Failed to copy user settings to userConfig`,e)));let C=()=>{document.visibilityState===`hidden`&&o()};document.addEventListener(`visibilitychange`,C),window.addEventListener(`pagehide`,o);let w=()=>{document.removeEventListener(`visibilitychange`,C),window.removeEventListener(`pagehide`,o),a(),p===w&&(p=null)};return p=w,w},h=()=>p==null?void 0:p();export{m as startAccountUserSettingsSync,h as stopAccountUserSettingsSync};
