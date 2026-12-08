import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,n,r}from"./framework-CVPMN6D0.js";import{Hn as i,zn as a}from"./ui-DN0-KC5t.js";import{Da as o,_i as s,la as c}from"./astryx-Bz8_Hhsn.js";import{r as l}from"./BAIBoard-B_rVJH0r.js";import{n as u}from"./BAIIconWithTooltip-BUOE8hWx.js";var d=e(t(),1),f=r(),p=e(n(),1);function m({title:e,tooltip:t,tooltipIcon:n,endContent:r,inline:i=!1,className:a,...m}){let h=(0,d.useContext)(l),g=(0,d.useId)(),_=i?null:(h==null?void 0:h.claimHeader)??null;(0,d.useLayoutEffect)(()=>_?_(g):void 0,[_,g]);let v=(0,f.jsxs)(s,{gap:2,align:`center`,justify:`between`,wrap:`wrap`,className:[`uic-board-item-title`,a].filter(Boolean).join(` `),...m,children:[(0,f.jsxs)(s,{gap:2,align:`center`,wrap:`wrap`,className:`uic-board-item-title__group`,children:[typeof e==`string`?(0,f.jsx)(o,{level:5,children:e}):e,t?(0,f.jsx)(u,{icon:n??(0,f.jsx)(c,{icon:`info`}),content:t}):null]}),(0,f.jsx)(s,{gap:2,align:`center`,justify:`end`,className:`uic-board-item-title__group uic-board-item-title__end`,children:r})]});return!h||!_?v:h.headerOwner===g?h.headerSlot?(0,p.createPortal)(v,h.headerSlot):null:h.headerOwner===null?null:v}m.displayName=`BoardItemTitle`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Adapter over ui-common `BoardItemTitle` (FR-4054): keeps `extra` and the
CircleHelp tooltip glyph. In an untitled `BAIBoard` item, the first one renders
in the item's header row (ui-common `Board`); `inline` keeps it in the body.
*/
var h=({extra:e,tooltipIcon:t=(0,f.jsx)(a,{size:`1em`}),...n})=>{"use memo";let{title:r}=n;return(0,f.jsx)(m,{...n,title:typeof r==`string`||r==null?r:(0,f.jsx)(i,{direction:`column`,align:`stretch`,style:{flex:`0 1 auto`,minWidth:0},children:r}),tooltipIcon:t,endContent:e})};h.displayName=`BAIBoardItemTitle`;export{h as t};
