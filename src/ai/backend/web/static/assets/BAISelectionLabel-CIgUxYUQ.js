import{r as e}from"./framework-CVPMN6D0.js";import{Un as t}from"./ui-DN0-KC5t.js";import{Aa as n,Ii as r,_i as i,ei as a,la as o}from"./astryx-Bz8_Hhsn.js";var s=e();function c({count:e,onClear:a,label:c,clearLabel:l,clearIcon:u}){let d=t();if(e<=0)return null;let f=l??d(`uic.SelectionLabel.clear`);return(0,s.jsxs)(i,{gap:1,align:`center`,children:[(0,s.jsx)(n,{children:c??d(`uic.SelectionLabel.selectedCount`,{count:e})}),a?(0,s.jsx)(r,{variant:`ghost`,size:`sm`,icon:u??(0,s.jsx)(o,{icon:`close`}),label:f,tooltip:f,onClick:a}):null]})}c.displayName=`SelectionLabel`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Adapter over ui-common `SelectionLabel` (FR-4054): keeps `onClearSelection`
and the CircleX clear glyph. The strings come from ui-common's catalog.
*/
var l=({onClearSelection:e,clearIcon:t=(0,s.jsx)(a,{}),...n})=>{"use memo";return(0,s.jsx)(c,{...n,clearIcon:t,onClear:e})};export{l as t};
