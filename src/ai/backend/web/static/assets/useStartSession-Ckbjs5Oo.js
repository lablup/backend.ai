import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{H as i,K as a}from"./router-D2WCgla4.js";import{D as o,H as s,k as c,v as l}from"./helper-dmSoRLWa.js";import{$n as u,Gr as d,Zt as f,cr as p,ct as m,jn as h,lr as g,nr as _,rr as v,yt as y}from"./ui-DN0-KC5t.js";import{$ as b,D as x,P as S,R as C,St as w,et as ee,nt as T,o as E,ot as D,vt as O}from"./lodash-sjKXaic9.js";import{d as k}from"./useWebUIConfig-DWsdo99Q.js";import{r as A,t as j}from"./i18n-tvR15jpE.js";import{t as M}from"./relay-B3Lw2zIC.js";import{t as N}from"./Token-CevgWM47.js";import{t as P}from"./ResourceAllocationFormItems-BUzG8UTz.js";import{t as te}from"./TagsInput-CPypyL6_.js";import{i as ne}from"./BAIVFolderMountConfigInput-BJPJCpOV.js";import{u as re}from"./DefaultProviders-B9kjq-ae.js";import"./form-engine-CTctFvnP.js";import{D as ie,O as ae}from"./index-Ddeuh2Hd.js";import{r as F,t as I}from"./unifiedAcceleratorSlot-Cl6zmIRK.js";var L=n(),R=r(),z=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`installed`}],t={alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},n=[t,{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],r=[{alias:null,args:[{kind:`Variable`,name:`is_installed`,variableName:`installed`}],concreteType:`Image`,kind:`LinkedField`,name:`images`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`tag`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`registry`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`namespace`,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`labels`,plural:!0,selections:n,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`tags`,plural:!0,selections:n,storageKey:null},{alias:null,args:null,concreteType:`ResourceLimit`,kind:`LinkedField`,name:`resource_limits`,plural:!0,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`min`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`max`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useDefaultImagesWithFallbackQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useDefaultImagesWithFallbackQuery`,selections:r},params:{cacheID:`9ab17e1599bcc5bc00de2b9e9bba588d`,id:null,metadata:{},name:`useDefaultImagesWithFallbackQuery`,operationKind:`query`,text:`query useDefaultImagesWithFallbackQuery(
  $installed: Boolean
) {
  images(is_installed: $installed) {
    id
    tag
    registry
    architecture
    namespace
    labels {
      key
      value
    }
    tags {
      key
      value
    }
    resource_limits {
      key
      min
      max
    }
  }
}
`}}})();z.hash=`eb58e7ce4ab6b04c3bc41e67418d1142`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var B=e(t(),1),V=M(),H=z,oe=a(void 0),U=a(void 0),W=e=>v(e)?void 0:e,G=a(),K=()=>{"use memo";let e=(0,L.c)(11),t=k(),n;e[0]===t.defaultFileBrowserImage?n=e[1]:(n=W(t.defaultFileBrowserImage),e[0]=t.defaultFileBrowserImage,e[1]=n);let r=n,[a,o]=i(oe),s=(0,V.useRelayEnvironment)(),c;e[2]!==r||e[3]!==a||e[4]!==s||e[5]!==o?(c=()=>{r===void 0&&a===void 0&&(0,V.fetchQuery)(s,H,{installed:!0},{fetchPolicy:`store-or-network`}).toPromise().then(de).then(async e=>{let t=T(e);o(t?l(t):null)}).catch(()=>{o(null)})},e[2]=r,e[3]=a,e[4]=s,e[5]=o,e[6]=c):c=e[6];let u=(0,B.useEffectEvent)(c),d;e[7]===u?d=e[8]:(d=()=>{u()},e[7]=u,e[8]=d);let f;return e[9]===r?f=e[10]:(f=[r],e[9]=r,e[10]=f),(0,B.useEffect)(d,f),r??a},se=()=>{"use memo";let e=(0,L.c)(15),t=k(),n;e[0]===t.systemSSHImage?n=e[1]:(n=W(t.systemSSHImage),e[0]=t.systemSSHImage,e[1]=n);let r=n,[a,o]=i(U),[s,c]=i(G),u=(0,V.useRelayEnvironment)(),d;e[2]!==r||e[3]!==a||e[4]!==u||e[5]!==o||e[6]!==c?(d=()=>{r===void 0&&a===void 0&&(0,V.fetchQuery)(u,H,{installed:!0},{fetchPolicy:`store-or-network`}).toPromise().then(pe).then(async e=>{let t=T(e);o(t?l(t):null),c(t||void 0)}).catch(()=>{o(null)})},e[2]=r,e[3]=a,e[4]=u,e[5]=o,e[6]=c,e[7]=d):d=e[7];let f=(0,B.useEffectEvent)(d),p;e[8]===f?p=e[9]:(p=()=>{f()},e[8]=f,e[9]=p);let m;e[10]===r?m=e[11]:(m=[r],e[10]=r,e[11]=m),(0,B.useEffect)(p,m);let h=r??a,g=r?void 0:s,_;return e[12]!==h||e[13]!==g?(_={systemSSHImage:h,systemSSHImageInfo:g},e[12]=h,e[13]=g,e[14]=_):_=e[14],_},ce=()=>{"use memo";let e=(0,L.c)(6),t=(0,V.useRelayEnvironment)(),n=k(),{logger:r}=f(),i;e[0]===n.showNonInstalledImages?i=e[1]:(i=n.showNonInstalledImages?{}:{installed:!0},e[0]=n.showNonInstalledImages,e[1]=i);let a=i,s;return e[2]!==a||e[3]!==r||e[4]!==t?(s=async e=>{if(!e)return e;let{hasTag:n,hasArch:i}=o(e);if(n&&i)return e;try{let n=await(0,V.fetchQuery)(t,H,a,{fetchPolicy:`store-or-network`}).toPromise();return c(e,n==null?void 0:n.images)??e}catch(t){let n=t;return r.debug(`Failed to query images while resolving an image reference; keeping the original value`,{imageString:e,error:n}),e}},e[2]=a,e[3]=r,e[4]=t,e[5]=s):s=e[5],s};function le(e){var t;return(e==null?void 0:e.key)===`ai.backend.service-ports`&&(e==null||(t=e.value)==null?void 0:t.toLowerCase().includes(`filebrowser`))}function ue(e){var t;return e==null||(t=e.labels)==null?void 0:t.find(le)}function de(e){var t;return e==null||(t=e.images)==null?void 0:t.filter(ue)}function fe(e){var t;return(e==null?void 0:e.key)===`ai.backend.role`&&(e==null||(t=e.value)==null?void 0:t.toLowerCase().includes(`system`))}function q(e){var t;return e==null||(t=e.labels)==null?void 0:t.find(fe)}function pe(e){var t;return e==null||(t=e.images)==null?void 0:t.filter(q)}var J=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{kind:`Variable`,name:`id`,variableName:`id`}],n={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useStartSessionCreationQuery`,selections:[{alias:null,args:t,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`compute_session_node`,plural:!1,selections:[{args:null,kind:`FragmentSpread`,name:`BAINodeNotificationItemFragment`}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useStartSessionCreationQuery`,selections:[{alias:null,args:t,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`compute_session_node`,plural:!1,selections:[n,{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[r,i,a,o,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},n,o,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},i],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,n],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[r,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[a],storageKey:null}],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[r,i,o,a],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}]},params:{cacheID:`5a1ffb0d632cf08bed5f7239831f8c3a`,id:null,metadata:{},name:`useStartSessionCreationQuery`,operationKind:`query`,text:`query useStartSessionCreationQuery(
  $id: GlobalIDField!
) {
  compute_session_node(id: $id) {
    ...BAINodeNotificationItemFragment
    id
  }
}

fragment AppLaunchConfirmationModalFragment on ComputeSessionNode {
  id
  row_id
  name
  ...useBackendAIAppLauncherFragment
}

fragment AppLauncherModalFragment on ComputeSessionNode {
  id
  row_id
  name
  service_ports
  access_key
  ...useBackendAIAppLauncherFragment
  ...SFTPConnectionInfoModalFragment
  ...TensorboardPathModalFragment
  ...AppLaunchConfirmationModalFragment
}

fragment BAIComputeSessionNodeNotificationItemFragment on ComputeSessionNode {
  id
  name
  status
  status_info
  status_data
  ...SessionActionButtonsFragment
  ...SessionStatusBadgeFragment
}

fragment BAINodeNotificationItemFragment on Node {
  __isNode: __typename
  ... on ComputeSessionNode {
    __typename
    status
    name
    row_id
    ...BAIComputeSessionNodeNotificationItemFragment
  }
  ... on VFolder {
    __typename
    ...BAIVirtualFolderNodeNotificationItemV2Fragment
  }
  ... on VirtualFolderNode {
    __typename
    status
    ...BAIVirtualFolderNodeNotificationItemFragment
  }
  id
}

fragment BAIVirtualFolderNodeNotificationItemFragment on VirtualFolderNode {
  row_id
  id
  name
  status
}

fragment BAIVirtualFolderNodeNotificationItemV2Fragment on VFolder {
  id
  entityId
  metadata {
    name
  }
}

fragment ContainerCommitModalFragment on ComputeSessionNode {
  id
  name
  row_id
}

fragment ContainerLogModalFragment on ComputeSessionNode {
  id
  row_id
  name
  status
  access_key
  kernel_nodes {
    edges {
      node {
        id
        row_id
        container_id
        cluster_idx
        cluster_role
        cluster_hostname
      }
    }
  }
}

fragment SFTPConnectionInfoModalFragment on ComputeSessionNode {
  row_id
  vfolder_nodes {
    edges {
      node {
        name
        id
      }
    }
  }
}

fragment SessionActionButtonsFragment on ComputeSessionNode {
  id
  name
  row_id
  type
  status
  access_key
  service_ports
  commit_status
  user_id
  ...TerminateSessionModalFragment
  ...ContainerLogModalFragment
  ...ContainerCommitModalFragment
  ...AppLauncherModalFragment
  ...SFTPConnectionInfoModalFragment
  ...useBackendAIAppLauncherFragment
}

fragment SessionStatusBadgeFragment on ComputeSessionNode {
  id
  status
  status_info
  queue_position
  cluster_size
  kernel_nodes {
    edges {
      node {
        id
        status
      }
    }
  }
}

fragment TensorboardPathModalFragment on ComputeSessionNode {
  id
  row_id
  name
  ...useBackendAIAppLauncherFragment
}

fragment TerminateSessionModalFragment on ComputeSessionNode {
  id
  row_id
  name
  scaling_group
  access_key
  project_id
  kernel_nodes {
    edges {
      node {
        container_id
        agent_id
        id
      }
    }
  }
}

fragment useBackendAIAppLauncherFragment on ComputeSessionNode {
  name
  row_id
  vfolder_mounts
  scaling_group
  project_id
  service_ports
}
`}}})();J.hash=`7a350248b5a833005f531bd8caa3adec`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Y=1024,X=65535,me=({name:e=`ports`,...t})=>{let{t:n}=j(),r=k();return(0,R.jsx)(h.Item,{label:n(`session.launcher.PreOpenPortTitle`),name:e,tooltip:(0,R.jsx)(A,{i18nKey:`session.launcher.DescSetPreOpenPort`}),extra:n(`session.launcher.PreOpenPortRangeGuide`),rules:[()=>({validator(e,t){return Q(t).length<=r.maxCountForPreopenPorts?Promise.resolve():Promise.reject(Error(n(`session.launcher.PreOpenPortMaxCountLimit`,{count:r.maxCountForPreopenPorts})))}}),()=>({validator(e,t){return D(t,e=>parseInt(e).toString()===e||Z(e))?Promise.resolve():Promise.reject(Error(n(`session.launcher.InvalidPortFormat`)))}}),()=>({validator(e,t){let r=Q(t);return D(r,e=>e>=Y&&e<=X)?Promise.resolve():Promise.reject(Error(n(`session.launcher.PreOpenPortRange`)))}}),()=>({validator(e,t){let r=Q(t);return E(r).length===r.length?Promise.resolve():Promise.reject(Error(n(`session.launcher.DuplicatedPort`)))}})],...t,children:(0,R.jsx)(te,{tokenSeparators:[`,`,` `],"aria-label":n(`session.launcher.PreOpenPortTitle`),placeholder:``})})},he=({inValid:e,value:t,children:n,...r})=>(0,R.jsx)(N,{...r,color:!e&&ge(t)?`default`:`red`,label:n??t}),ge=e=>{if(Z(e)){let[t,n]=e.split(`:`).map(e=>parseInt(e));return t>=Y&&n<=X}return e===parseInt(e).toString()&&parseInt(e)>=Y&&parseInt(e)<=X},Z=e=>{let t=e.split(`:`);if(t.length===2){let[e,n]=t.map(e=>parseInt(e));return e<=n}return!1},_e=e=>{let[t,n]=e.split(`:`).map(e=>parseInt(e));return x(t,n+1)},Q=e=>w(p(e,e=>Z(e)?_e(e):parseInt(e))),ve=`session-launcher:`,$=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,L.c)(3),{upsertNotification:t}=re(),n=(0,V.useRelayEnvironment)(),r;return e[0]!==n||e[1]!==t?(r={upsertSessionNotification:async(e,r)=>{let i=p(e,e=>{let i=e.value;return(0,V.fetchQuery)(n,J,{id:y(`ComputeSessionNode`,i.sessionId)}).toPromise().then(e=>{let n=(e==null?void 0:e.compute_session_node)??null;n&&t({key:`${ve}${i.sessionId}`,node:n,open:!0,duration:0,...r==null?void 0:r[0]},r==null?void 0:r[1])})});return Promise.allSettled(i)}},e[0]=n,e[1]=t,e[2]=r):r=e[2],r},ye=()=>{"use memo";let e=(0,L.c)(22),{t}=j(),n=ie(),{upsertSessionNotification:r}=$(),i=ce(),a=s(),o=k(),[c]=ae(),l,f,h;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(l={autoEnabled:!0},f={enabled:!1,command:void 0,scheduleDate:void 0,timeoutEnabled:!1,timeout:void 0,timeoutUnit:`s`},h=[],e[0]=l,e[1]=f,e[2]=h):(l=e[0],f=e[1],h=e[2]);let y;e[3]===o.default_session_environment?y=e[4]:(y=o.default_session_environment&&{environments:xe(o.default_session_environment)},e[3]=o.default_session_environment,e[4]=y);let b;e[5]===Symbol.for(`react.memo_cache_sentinel`)?(b=S(P,[`resource`]),e[5]=b):b=e[5];let w=c||void 0,T;e[6]!==y||e[7]!==w?(T={sessionType:`interactive`,allocationPreset:`auto-select`,hpcOptimization:l,batch:f,envvars:h,...y,...b,resourceGroup:w},e[6]=y,e[7]=w,e[8]=T):T=e[8];let E=T,D,A;e[9]!==a||e[10]!==n||e[11]!==E||e[12]!==o.hideAgents||e[13]!==i||e[14]!==t?(A=e=>{let t=C({},E,e);return D(t)},D=async e=>{var r,s,c,l,f,h,y,b,C,w,T;let E=e.environments.manual||await i(e.environments.version||e.environments.environment),[D,k]=(E==null?void 0:E.split(`@`))??[],A=D===void 0?``:D,j=v(e.sessionName)?be():e.sessionName,M=e.projectName&&e.projectName!==n.name?{name:e.projectName,id:e.projectId}:{name:e.projectName||n.name,id:e.projectId||n.id},N={sessionName:j,kernelName:A,architecture:k,resources:{enqueueOnly:!0,...M.id?{project_id:M.id}:{group_name:M.name||void 0,domain:a._config.domainName},type:e.sessionType,cluster_mode:e.cluster_mode===`multi-node`&&e.cluster_size===1?`single-node`:e.cluster_mode,cluster_size:e.cluster_size,maxWaitSeconds:15,reuseIfExists:e.reuseIfExists??!1,...e.sessionType===`batch`?{starts_at:e.batch.enabled?e.batch.scheduleDate:void 0,startupCommand:e.batch.command}:{},...e.bootstrap_script?{bootstrap_script:e.bootstrap_script}:{},...e!=null&&(r=e.batch)!=null&&r.timeoutEnabled&&!u(e==null||(s=e.batch)==null?void 0:s.timeout)?{batchTimeout:d(e.batch.timeout)+(e==null||(c=e.batch)==null?void 0:c.timeoutUnit)}:void 0,...e.dependencies&&e.dependencies.length>0?{dependencies:e.dependencies}:{},...F((l=e.resource)==null?void 0:l.acceleratorType)?{tag:`${I}${(f=e.resource)==null?void 0:f.acceleratorType}`}:{},config:{...(e==null?void 0:e.resource)&&{resources:{cpu:e==null||(h=e.resource)==null?void 0:h.cpu,mem:e==null||(y=e.resource)==null?void 0:y.mem,...(b=e.resource)!=null&&b.acceleratorType&&(C=e.resource)!=null&&C.accelerator&&((w=e.resource)==null?void 0:w.accelerator)>0&&!F(e.resource.acceleratorType)?{[e.resource.acceleratorType]:e.resource.accelerator}:void 0}},scaling_group:e.resourceGroup,...(e==null?void 0:e.resource)&&{resource_opts:{shmem:e==null||(T=e.resource)==null?void 0:T.shmem}},...ne(e.vfolderMounts),environ:{...ee(e.envvars.map(Se)),...e.hpcOptimization.autoEnabled?{}:S(e.hpcOptimization,`autoEnabled`)},preopen_ports:Q(e.ports),...!o.hideAgents&&e.agent!==void 0&&!_(O(e.agent),[`auto`])?{agent_list:g(O(e.agent),Ce)}:void 0}}},P=p(x(e.num_of_sessions||1),n=>{let r=(e.num_of_sessions||1)>1?`${N.sessionName}-${m()}-${n}`:N.sessionName;return a.createIfNotExists(N.kernelName,r,N==null?void 0:N.resources,void 0,N.architecture).then(we).catch(e=>{var n;throw e!=null&&(n=e.message)!=null&&n.includes(`The session already exists`)?Error(t(`session.launcher.SessionAlreadyExists`)):e})});return Promise.allSettled(P).then(Te)},e[9]=a,e[10]=n,e[11]=E,e[12]=o.hideAgents,e[13]=i,e[14]=t,e[15]=D,e[16]=A):(D=e[15],A=e[16]);let M;return e[17]!==E||e[18]!==D||e[19]!==A||e[20]!==r?(M={startSession:D,startSessionWithDefault:A,defaultFormValues:E,upsertSessionNotification:r},e[17]=E,e[18]=D,e[19]=A,e[20]=r,e[21]=M):M=e[21],M},be=()=>{let e=``;for(let t=0;t<8;t++)e+=`ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789`.charAt(Math.floor(Math.random()*62));return e+`-session`},xe=e=>e.includes(`:`)?{version:e}:{environment:e};function Se(e){return[e.variable,e.value]}function Ce(e){return!!e}function we(e){return e}async function Te(e){return b(e,`status`)}export{K as a,he as i,ye as n,se as o,me as r,$ as t};
