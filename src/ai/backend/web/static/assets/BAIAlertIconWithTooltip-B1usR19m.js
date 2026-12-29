import{r as e}from"./framework-CVPMN6D0.js";import{t}from"./BAIIconWithTooltip-BUOE8hWx.js";import{sn as n}from"./icons-qWF6-uW3.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

`BAIAlertIconWithTooltip` on Astryx (to-astryx phase 3, ticket A).

A hover-explained warning/error glyph. antd `Tooltip` -> Astryx `Tooltip`
(MAPPING §4, DIRECT): `title` -> `content`, `placement` splits into
`placement` + `alignment`. The public surface keeps antd's `title`, so the 9
call sites in 5 files do not change.

The icon colour is the one thing Astryx's closed enums cannot carry (the glyph
is a bare lucide SVG, not an Astryx component), so it reads the status token
directly — `--color-warning` / `--color-error` are the same seeds antd's
`colorWarning` / `colorError` resolved to, so the hue is legacy-identical in
both modes (P19: names checked against the built theme).
*/
var r=e(),i=({iconProps:e,type:i,title:a,placement:o})=>(0,r.jsx)(t,{content:a,placement:o,icon:(0,r.jsx)(n,{style:{color:i===`warning`?`var(--color-warning)`:i===`error`?`var(--color-error)`:void 0},...e})});export{i as t};
