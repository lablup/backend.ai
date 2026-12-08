import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{pr as t}from"./icons-Cm6SihIr.js";import{t as n}from"./compiler-runtime-B6mv2hSz.js";import{u as r}from"./DefaultProviders-BjEaWL4q.js";import{L as i,V as a,d as o}from"./useWebUIConfig-CaemH3-D.js";import{D as s,H as c,k as l,v as u}from"./helper-CWEq2B-F.js";import{t as d}from"./jsx-runtime-BapUIyWk.js";import{B as f,Ct as p,It as m,N as h,St as g,Ut as _,Vt as v,W as y,Z as ee,_t as b,at as x,it as S,mt as C,pt as w,s as T,vt as E}from"./lodash-DTqlnsfv.js";/* empty css            */import"./form-engine-BuAbx1rP.js";import{t as D}from"./useTranslation-CYXq39wS.js";import{t as O}from"./react-relay-B0k9xlR3.js";import{n as k}from"./useBAILogger-BIImp-Rv.js";import{t as A}from"./ResourceAllocationFormItems-CwqKSC_S.js";import{S as j,d as te}from"./helper-C9nxObhH.js";import{t as M}from"./Token-C2iUL246.js";import{t as N}from"./TagsInput-BGMpG_oL.js";import{i as ne}from"./BAIVFolderMountConfigInput-B2AQaP5-.js";import{n as re,t as ie}from"./useCurrentProject-BAa25MM-.js";import{_n as P,gn as F}from"./index-D9lMgafb.js";import{r as I,t as ae}from"./unifiedAcceleratorSlot-Cl6zmIRK.js";var L=n(),R=d(),z=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`installed`}],t={alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},n=[t,{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],r=[{alias:null,args:[{kind:`Variable`,name:`is_installed`,variableName:`installed`}],concreteType:`Image`,kind:`LinkedField`,name:`images`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`tag`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`registry`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`namespace`,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`labels`,plural:!0,selections:n,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`tags`,plural:!0,selections:n,storageKey:null},{alias:null,args:null,concreteType:`ResourceLimit`,kind:`LinkedField`,name:`resource_limits`,plural:!0,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`min`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`max`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useDefaultImagesWithFallbackQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useDefaultImagesWithFallbackQuery`,selections:r},params:{cacheID:`9ab17e1599bcc5bc00de2b9e9bba588d`,id:null,metadata:{},name:`useDefaultImagesWithFallbackQuery`,operationKind:`query`,text:`query useDefaultImagesWithFallbackQuery(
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
var B=e(t(),1),V=O(),H=z,U=a(void 0),W=a(void 0),G=e=>x(e)?void 0:e,K=a(),q=()=>{"use memo";let e=(0,L.c)(11),t=o(),n;e[0]===t.defaultFileBrowserImage?n=e[1]:(n=G(t.defaultFileBrowserImage),e[0]=t.defaultFileBrowserImage,e[1]=n);let r=n,[a,s]=i(U),c=(0,V.useRelayEnvironment)(),l;e[2]!==r||e[3]!==a||e[4]!==c||e[5]!==s?(l=()=>{r===void 0&&a===void 0&&(0,V.fetchQuery)(c,H,{installed:!0},{fetchPolicy:`store-or-network`}).toPromise().then(ue).then(async e=>{let t=E(e);s(t?u(t):null)}).catch(()=>{s(null)})},e[2]=r,e[3]=a,e[4]=c,e[5]=s,e[6]=l):l=e[6];let d=(0,B.useEffectEvent)(l),f;e[7]===d?f=e[8]:(f=()=>{d()},e[7]=d,e[8]=f);let p;return e[9]===r?p=e[10]:(p=[r],e[9]=r,e[10]=p),(0,B.useEffect)(f,p),r??a},oe=()=>{"use memo";let e=(0,L.c)(15),t=o(),n;e[0]===t.systemSSHImage?n=e[1]:(n=G(t.systemSSHImage),e[0]=t.systemSSHImage,e[1]=n);let r=n,[a,s]=i(W),[c,l]=i(K),d=(0,V.useRelayEnvironment)(),f;e[2]!==r||e[3]!==a||e[4]!==d||e[5]!==s||e[6]!==l?(f=()=>{r===void 0&&a===void 0&&(0,V.fetchQuery)(d,H,{installed:!0},{fetchPolicy:`store-or-network`}).toPromise().then(pe).then(async e=>{let t=E(e);s(t?u(t):null),l(t||void 0)}).catch(()=>{s(null)})},e[2]=r,e[3]=a,e[4]=d,e[5]=s,e[6]=l,e[7]=f):f=e[7];let p=(0,B.useEffectEvent)(f),m;e[8]===p?m=e[9]:(m=()=>{p()},e[8]=p,e[9]=m);let h;e[10]===r?h=e[11]:(h=[r],e[10]=r,e[11]=h),(0,B.useEffect)(m,h);let g=r??a,_=r?void 0:c,v;return e[12]!==g||e[13]!==_?(v={systemSSHImage:g,systemSSHImageInfo:_},e[12]=g,e[13]=_,e[14]=v):v=e[14],v},se=()=>{"use memo";let e=(0,L.c)(6),t=(0,V.useRelayEnvironment)(),n=o(),{logger:r}=k(),i;e[0]===n.showNonInstalledImages?i=e[1]:(i=n.showNonInstalledImages?{}:{installed:!0},e[0]=n.showNonInstalledImages,e[1]=i);let a=i,c;return e[2]!==a||e[3]!==r||e[4]!==t?(c=async e=>{if(!e)return e;let{hasTag:n,hasArch:i}=s(e);if(n&&i)return e;try{let n=await(0,V.fetchQuery)(t,H,a,{fetchPolicy:`store-or-network`}).toPromise();return l(e,n==null?void 0:n.images)??e}catch(t){let n=t;return r.debug(`Failed to query images while resolving an image reference; keeping the original value`,{imageString:e,error:n}),e}},e[2]=a,e[3]=r,e[4]=t,e[5]=c):c=e[5],c};function ce(e){var t;return(e==null?void 0:e.key)===`ai.backend.service-ports`&&(e==null||(t=e.value)==null?void 0:t.toLowerCase().includes(`filebrowser`))}function le(e){var t;return e==null||(t=e.labels)==null?void 0:t.find(ce)}function ue(e){var t;return e==null||(t=e.images)==null?void 0:t.filter(le)}function de(e){var t;return(e==null?void 0:e.key)===`ai.backend.role`&&(e==null||(t=e.value)==null?void 0:t.toLowerCase().includes(`system`))}function fe(e){var t;return e==null||(t=e.labels)==null?void 0:t.find(de)}function pe(e){var t;return e==null||(t=e.images)==null?void 0:t.filter(fe)}var J=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{kind:`Variable`,name:`id`,variableName:`id`}],n={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useStartSessionCreationQuery`,selections:[{alias:null,args:t,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`compute_session_node`,plural:!1,selections:[{args:null,kind:`FragmentSpread`,name:`BAINodeNotificationItemFragment`}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useStartSessionCreationQuery`,selections:[{alias:null,args:t,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`compute_session_node`,plural:!1,selections:[n,{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[r,i,a,o,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},n,o,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},i],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,n],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[r,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[a],storageKey:null}],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[r,i,o,a],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}]},params:{cacheID:`5a1ffb0d632cf08bed5f7239831f8c3a`,id:null,metadata:{},name:`useStartSessionCreationQuery`,operationKind:`query`,text:`query useStartSessionCreationQuery(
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
var Y=1024,X=65535,me=({name:e=`ports`,...t})=>{let{t:n}=D(),r=o();return(0,R.jsx)(P.Item,{label:n(`session.launcher.PreOpenPortTitle`),name:e,tooltip:(0,R.jsx)(F,{i18nKey:`session.launcher.DescSetPreOpenPort`}),extra:n(`session.launcher.PreOpenPortRangeGuide`),rules:[()=>({validator(e,t){return Q(t).length<=r.maxCountForPreopenPorts?Promise.resolve():Promise.reject(Error(n(`session.launcher.PreOpenPortMaxCountLimit`,{count:r.maxCountForPreopenPorts})))}}),()=>({validator(e,t){return p(t,e=>parseInt(e).toString()===e||Z(e))?Promise.resolve():Promise.reject(Error(n(`session.launcher.InvalidPortFormat`)))}}),()=>({validator(e,t){let r=Q(t);return p(r,e=>e>=Y&&e<=X)?Promise.resolve():Promise.reject(Error(n(`session.launcher.PreOpenPortRange`)))}}),()=>({validator(e,t){let r=Q(t);return T(r).length===r.length?Promise.resolve():Promise.reject(Error(n(`session.launcher.DuplicatedPort`)))}})],...t,children:(0,R.jsx)(N,{tokenSeparators:[`,`,` `],"aria-label":n(`session.launcher.PreOpenPortTitle`),placeholder:``})})},he=({inValid:e,value:t,children:n,...r})=>(0,R.jsx)(M,{...r,color:!e&&ge(t)?`default`:`red`,label:n??t}),ge=e=>{if(Z(e)){let[t,n]=e.split(`:`).map(e=>parseInt(e));return t>=Y&&n<=X}return e===parseInt(e).toString()&&parseInt(e)>=Y&&parseInt(e)<=X},Z=e=>{let t=e.split(`:`);if(t.length===2){let[e,n]=t.map(e=>parseInt(e));return e<=n}return!1},_e=e=>{let[t,n]=e.split(`:`).map(e=>parseInt(e));return h(t,n+1)},Q=e=>v(b(e,e=>Z(e)?_e(e):parseInt(e))),ve=`session-launcher:`,ye=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,L.c)(25),{t}=D(),n=ie(),{upsertNotification:i}=r(),a=(0,V.useRelayEnvironment)(),s=se(),l=c(),u=o(),[d]=re(),p,v,w;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(p={autoEnabled:!0},v={enabled:!1,command:void 0,scheduleDate:void 0,timeoutEnabled:!1,timeout:void 0,timeoutUnit:`s`},w=[],e[0]=p,e[1]=v,e[2]=w):(p=e[0],v=e[1],w=e[2]);let T;e[3]===u.default_session_environment?T=e[4]:(T=u.default_session_environment&&{environments:be(u.default_session_environment)},e[3]=u.default_session_environment,e[4]=T);let E;e[5]===Symbol.for(`react.memo_cache_sentinel`)?(E=f(A,[`resource`]),e[5]=E):E=e[5];let O=d||void 0,k;e[6]!==T||e[7]!==O?(k={sessionType:`interactive`,allocationPreset:`auto-select`,hpcOptimization:p,batch:v,envvars:w,...T,...E,resourceGroup:O},e[6]=T,e[7]=O,e[8]=k):k=e[8];let M=k,N,P;e[9]!==l||e[10]!==n||e[11]!==M||e[12]!==u.hideAgents||e[13]!==s||e[14]!==t?(P=e=>{let t=y({},M,e);return N(t)},N=async e=>{var r,i,a,o,c,d,p,v,y,w,T;let E=e.environments.manual||await s(e.environments.version||e.environments.environment),[D,O]=(E==null?void 0:E.split(`@`))??[],k=D===void 0?``:D,A={sessionName:x(e.sessionName)?$():e.sessionName,kernelName:k,architecture:O,resources:{enqueueOnly:!0,group_name:e.projectName||n.name||void 0,domain:l._config.domainName,type:e.sessionType,cluster_mode:e.cluster_mode===`multi-node`&&e.cluster_size===1?`single-node`:e.cluster_mode,cluster_size:e.cluster_size,maxWaitSeconds:15,reuseIfExists:e.reuseIfExists??!1,...e.sessionType===`batch`?{starts_at:e.batch.enabled?e.batch.scheduleDate:void 0,startupCommand:e.batch.command}:{},...e.bootstrap_script?{bootstrap_script:e.bootstrap_script}:{},...e!=null&&(r=e.batch)!=null&&r.timeoutEnabled&&!ee(e==null||(i=e.batch)==null?void 0:i.timeout)?{batchTimeout:_(e.batch.timeout)+(e==null||(a=e.batch)==null?void 0:a.timeoutUnit)}:void 0,...e.dependencies&&e.dependencies.length>0?{dependencies:e.dependencies}:{},...I((o=e.resource)==null?void 0:o.acceleratorType)?{tag:`${ae}${(c=e.resource)==null?void 0:c.acceleratorType}`}:{},config:{...(e==null?void 0:e.resource)&&{resources:{cpu:e==null||(d=e.resource)==null?void 0:d.cpu,mem:e==null||(p=e.resource)==null?void 0:p.mem,...(v=e.resource)!=null&&v.acceleratorType&&(y=e.resource)!=null&&y.accelerator&&((w=e.resource)==null?void 0:w.accelerator)>0&&!I(e.resource.acceleratorType)?{[e.resource.acceleratorType]:e.resource.accelerator}:void 0}},scaling_group:e.resourceGroup,...(e==null?void 0:e.resource)&&{resource_opts:{shmem:e==null||(T=e.resource)==null?void 0:T.shmem}},...ne(e.vfolderMounts),environ:{...C(e.envvars.map(xe)),...e.hpcOptimization.autoEnabled?{}:f(e.hpcOptimization,`autoEnabled`)},preopen_ports:Q(e.ports),...!u.hideAgents&&e.agent!==void 0&&!S(m(e.agent),[`auto`])?{agent_list:g(m(e.agent),Se)}:void 0}}},j=b(h(e.num_of_sessions||1),n=>{let r=(e.num_of_sessions||1)>1?`${A.sessionName}-${te()}-${n}`:A.sessionName;return l.createIfNotExists(A.kernelName,r,A==null?void 0:A.resources,void 0,A.architecture).then(Ce).catch(e=>{var n;throw e!=null&&(n=e.message)!=null&&n.includes(`The session already exists`)?Error(t(`session.launcher.SessionAlreadyExists`)):e})});return Promise.allSettled(j).then(we)},e[9]=l,e[10]=n,e[11]=M,e[12]=u.hideAgents,e[13]=s,e[14]=t,e[15]=N,e[16]=P):(N=e[15],P=e[16]);let F;e[17]!==a||e[18]!==i?(F=async(e,t)=>{let n=b(e,e=>{let n=e.value;return(0,V.fetchQuery)(a,J,{id:j(`ComputeSessionNode`,n.sessionId)}).toPromise().then(e=>{let r=(e==null?void 0:e.compute_session_node)??null;r&&i({key:`${ve}${n.sessionId}`,node:r,open:!0,duration:0,...t==null?void 0:t[0]},t==null?void 0:t[1])})});return Promise.allSettled(n)},e[17]=a,e[18]=i,e[19]=F):F=e[19];let R=F,z;return e[20]!==M||e[21]!==N||e[22]!==P||e[23]!==R?(z={startSession:N,startSessionWithDefault:P,defaultFormValues:M,upsertSessionNotification:R},e[20]=M,e[21]=N,e[22]=P,e[23]=R,e[24]=z):z=e[24],z},$=()=>{let e=``;for(let t=0;t<8;t++)e+=`ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789`.charAt(Math.floor(Math.random()*62));return e+`-session`},be=e=>e.includes(`:`)?{version:e}:{environment:e};function xe(e){return[e.variable,e.value]}function Se(e){return!!e}function Ce(e){return e}async function we(e){return w(e,`status`)}export{oe as a,q as i,me as n,he as r,ye as t};
