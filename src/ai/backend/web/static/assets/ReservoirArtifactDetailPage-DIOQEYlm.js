import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{Xt as t,d as n,ln as r,pr as i,q as a}from"./icons-Cm6SihIr.js";import{t as o}from"./compiler-runtime-B6mv2hSz.js";import{X as s,it as c,st as l,u}from"./DefaultProviders-BjEaWL4q.js";import{vt as d}from"./helper-CWEq2B-F.js";import{t as f}from"./jsx-runtime-BapUIyWk.js";import{B as ee,St as te,_t as p,at as m,bt as ne,gt as h,tt as re,w as g}from"./lodash-DTqlnsfv.js";/* empty css            */import{N as _,lt as v}from"./usePressFeedback-2iW1mmwP.js";import{a as y,t as ie}from"./app-shim-BUe1BTDg.js";import{t as b}from"./Tooltip-D19T2WA4.js";import{t as ae}from"./Heading-DRNESZOl.js";import{t as oe}from"./Button-DLHLqFcE.js";import{t as x}from"./BAIFlex-BfQDEWcp.js";import"./form-engine-BuAbx1rP.js";import{t as se}from"./useTranslation-CYXq39wS.js";import{t as S}from"./useBAIi18n-B2qdeZuC.js";import{t as ce}from"./BAIButton-BBp1ft4b.js";import{t as C}from"./Badge-DV3o-0I6.js";import{r as w,t as T}from"./BAIMetadataList-IdwIC8wZ.js";import{t as le}from"./hooks-Bw9Y422o.js";import{t as ue}from"./react-relay-B0k9xlR3.js";import{n as de}from"./useBAILogger-BIImp-Rv.js";import{t as fe}from"./useToggle-lMQatHNm.js";import{i as pe}from"./useMountableVFolders-B7M5mrZB.js";import{a as me,l as E,u as D}from"./helper-C9nxObhH.js";import{t as he}from"./BAISelect-sUvZ9Bkt.js";import{t as O}from"./dayjs.min-PJVk-kyH.js";import{t as k}from"./BAIGraphQLPropertyFilter-DHfsOX1H.js";import{t as A}from"./BAIQuestionIconWithTooltip-C_jmYiwl.js";import{t as j}from"./BAIText-WpGROU8L.js";import{t as ge}from"./BAIModal-Br9GAXEB.js";import{t as _e}from"./Banner-4AaGLXUx.js";import{o as ve,u as ye}from"./FolderExplorerOpener-BMrOM8wp.js";import{t as M}from"./BAITable-wHJx_AL9.js";import{a as N,i as P,n as F,r as be,t as xe}from"./BAIImportArtifactModal-DODME_6x.js";import{t as Se}from"./BAIEntityLabelTargetCell-FCGoSouL.js";import{t as I}from"./BAIScopedVFolderSelect-CMPtDZIW.js";import{r as Ce}from"./pathBuilder-BpKje1m9.js";import{Vt as we,_n as L,en as Te,fn as Ee,t as De,un as R}from"./index-D9lMgafb.js";import{t as z}from"./AutoUpdateFetchKeyButton-C01KnxgK.js";import{n as B}from"./reactPaginationQueryOptions-XzZ4vp-4.js";import{t as Oe}from"./FolderCreateModal-D56vS1JQ.js";var V={argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`BAIArtifactRevisionTableArtifactRevisionFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`size`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{args:null,kind:`FragmentSpread`,name:`BAIArtifactStatusBadgeFragment`},{args:null,kind:`FragmentSpread`,name:`BAIArtifactRevisionDownloadButtonFragment`},{args:null,kind:`FragmentSpread`,name:`BAIArtifactRevisionDeleteButtonFragment`}],type:`ArtifactRevision`,abstractKey:null};V.hash=`4b886a8f1069332114e0162802fc049f`;var ke={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`BAIArtifactRevisionTableLatestRevisionFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],type:`ArtifactRevision`,abstractKey:null};ke.hash=`7598c47b813de8a7d1823fd229eeda60`;var H=e(O(),1),Ae=e(s(),1),U=ue(),W=f();H.default.extend(Ae.default);var je=({artifactRevisionFrgmt:e,latestRevisionFrgmt:t,customizeColumns:n,...r})=>{let{t:i}=S(),a=(0,U.useFragment)(V,e),o=(0,U.useFragment)(ke,t),s=p(E([{title:i(`comp:BAIArtifactRevisionTable.Version`),dataIndex:`version`,key:`version`,render:(e,t)=>(0,W.jsx)(`div`,{children:(0,W.jsxs)(x,{align:`center`,gap:`xs`,children:[(0,W.jsx)(j,{monospace:!0,strong:!0,children:e}),o&&o.id===t.id&&(0,W.jsx)(C,{variant:`info`,label:`Latest`}),t.status===`PULLED`&&(0,W.jsx)(C,{variant:`neutral`,label:t.status})]})})},{title:i(`comp:BAIArtifactRevisionTable.Status`),dataIndex:`status`,key:`status`,render:(e,t)=>(0,W.jsx)(N,{artifactRevisionFrgmt:t})},{title:i(`comp:BAIArtifactRevisionTable.Size`),dataIndex:`size`,key:`size`,render:e=>{var t;return e?(0,W.jsx)(j,{monospace:!0,children:(t=me(e,`auto`))==null?void 0:t.displayValue}):(0,W.jsx)(j,{monospace:!0,children:`N/A`})}},{title:i(`comp:BAIArtifactTable.Updated`),dataIndex:`updatedAt`,key:`updatedAt`,render:e=>e?(0,W.jsx)(j,{type:`secondary`,title:(0,H.default)(e).toString(),children:(0,H.default)(e).fromNow()}):`N/A`}])),c=n?n(s):s;return(0,W.jsx)(M,{scroll:{x:`max-content`},rowKey:e=>e.id,resizable:!0,columns:c,dataSource:a,...r})},G={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`BAIPullingArtifactRevisionAlertFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null}],type:`ArtifactRevision`,abstractKey:null};G.hash=`e6966f472baffdb60ebb71b731174e9e`;var K=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`CancelImportArtifactPayload`,kind:`LinkedField`,name:`cancelImportArtifact`,plural:!1,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`artifactRevision`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIPullingArtifactRevisionAlertCancelMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIPullingArtifactRevisionAlertCancelMutation`,selections:t},params:{cacheID:`2b4debfb8df103ad97421b0869b31402`,id:null,metadata:{},name:`BAIPullingArtifactRevisionAlertCancelMutation`,operationKind:`mutation`,text:`mutation BAIPullingArtifactRevisionAlertCancelMutation(
  $input: CancelArtifactInput!
) {
  cancelImportArtifact(input: $input) {
    artifactRevision {
      id
      status
    }
  }
}
`}}})();K.hash=`18b2b20bc4ed731fcd89e1469e73b49c`;var Me=({pullingArtifactRevisionFrgmt:e,onOk:t})=>{let{t:n}=S(),{modal:r,message:i}=ie.useApp(),a=(0,U.useFragment)(G,e),[o,s]=(0,U.useMutation)(K);return(0,W.jsx)(we,{type:`info`,showIcon:!0,title:n(`comp:BAIPullingArtifactRevisionAlert.VersionIsPullingNow`,{version:a.version}),action:(0,W.jsx)(ce,{type:`text`,onClick:()=>{r.confirm({title:n(`comp:BAIPullingArtifactRevisionAlert.CancelPull`),content:(0,W.jsxs)(x,{direction:`column`,align:`stretch`,children:[(0,W.jsxs)(j,{children:[n(`comp:BAIPullingArtifactRevisionAlert.YouAreAboutToCancelThisVersion`),`:`,(0,W.jsxs)(j,{strong:!0,children:[`\xA0`,a.version]})]}),(0,W.jsx)(`br`,{}),(0,W.jsxs)(j,{type:`danger`,children:[(0,W.jsxs)(j,{type:`danger`,strong:!0,children:[n(`comp:BAIPullingArtifactRevisionAlert.WARNING`),`:`]}),`\xA0`,n(`comp:BAIPullingArtifactRevisionAlert.CancelingWillRestartThePulling`)]})]}),cancelText:n(`general.button.Close`),okButtonProps:{danger:!0,loading:s},onOk:()=>{o({variables:{input:{artifactRevisionId:a.fieldId}},onCompleted:(e,r)=>{r&&r.length>0?r.forEach(e=>i.error(e.message??n(`comp:BAIPullingArtifactRevisionAlert.FailedToCancelThePulling`))):(t==null||t(),i.success(n(`comp:BAIPullingArtifactRevisionAlert.VersionPullCanceledSuccessfully`,{version:a.version})))},onError:e=>{i.error(e.message??n(`comp:BAIPullingArtifactRevisionAlert.FailedToCancelThePulling`))}})}})},children:n(`general.button.Cancel`)})})},Ne=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{kind:`Variable`,name:`input`,variableName:`input`}],n={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIDeleteArtifactRevisionsModalCleanupVersionMutation`,selections:[{alias:null,args:t,concreteType:`CleanupArtifactRevisionsPayload`,kind:`LinkedField`,name:`cleanupArtifactRevisions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`artifactRevisions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ArtifactRevisionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIDeleteArtifactRevisionsModalCleanupVersionMutation`,selections:[{alias:null,args:t,concreteType:`CleanupArtifactRevisionsPayload`,kind:`LinkedField`,name:`cleanupArtifactRevisions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`artifactRevisions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ArtifactRevisionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n,{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`03897a25039ccf906a0013edbae95224`,id:null,metadata:{},name:`BAIDeleteArtifactRevisionsModalCleanupVersionMutation`,operationKind:`mutation`,text:`mutation BAIDeleteArtifactRevisionsModalCleanupVersionMutation(
  $input: CleanupArtifactRevisionsInput!
) {
  cleanupArtifactRevisions(input: $input) {
    artifactRevisions {
      edges {
        node {
          status
          id
        }
      }
    }
  }
}
`}}})();Ne.hash=`a1b18aa3dacff842d5e39ba15c4e3994`;var Pe={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`BAIDeleteArtifactRevisionsModalArtifactFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{args:null,kind:`FragmentSpread`,name:`BAIArtifactDescriptionsFragment`}],type:`Artifact`,abstractKey:null};Pe.hash=`8eac061158289fcc677ac78d52d22410`;var q={argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`BAIDeleteArtifactRevisionsModalArtifactRevisionFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`size`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null}],type:`ArtifactRevision`,abstractKey:null};q.hash=`621b082dd3c1f76c46533833531e4ecd`;var Fe=({selectedArtifactFrgmt:e,selectedArtifactRevisionFrgmt:t,onOk:n,onCancel:r,...i})=>{let{t:a}=S(),{token:o}=v(),[s,c]=(0,U.useMutation)(Ne),l=(0,U.useFragment)(Pe,e),u=(0,U.useFragment)(q,t),d=u.filter(e=>e.status!==`PULLING`&&e.status!==`SCANNED`),f=[{title:a(`comp:BAIDeleteArtifactModal.Version`),dataIndex:`version`,key:`version`,render:e=>(0,W.jsx)(j,{monospace:!0,children:e}),width:`50%`},{title:a(`comp:BAIDeleteArtifactModal.Size`),dataIndex:`size`,key:`size`,render:e=>{var t;return(0,W.jsx)(j,{monospace:!0,children:e?(t=me(e,`auto`))==null?void 0:t.displayValue:`N/A`})}}];return(0,W.jsx)(Te,{children:(0,W.jsx)(ge,{title:a(`comp:BAIDeleteArtifactModal.RemoveVersions`),centered:!0,onOk:e=>{s({variables:{input:{artifactRevisionIds:d.map(e=>e.fieldId)}},onCompleted:(t,r)=>{if(r&&r.length>0){r.forEach(e=>{y.error(e.message??a(`comp:BAIDeleteArtifactModal.FailedToRemoveVersions`))});return}let i=t.cleanupArtifactRevisions;i?(y.success(a(`comp:BAIDeleteArtifactModal.SuccessFullyRemoved`,{count:i.artifactRevisions.edges.length})),n(e)):y.error(a(`comp:BAIDeleteArtifactModal.FailedToRemoveVersions`))},onError:e=>{y.error(e.message??a(`comp:BAIDeleteArtifactModal.FailedToRemoveVersions`))}})},onCancel:e=>{r(e)},okText:a(`general.button.Remove`),cancelText:a(`general.button.Cancel`),okButtonProps:{danger:!0,loading:c,disabled:m(d)||c},...i,children:(0,W.jsxs)(x,{direction:`column`,gap:`sm`,align:`stretch`,children:[d.length===u.length?null:(0,W.jsx)(we,{icon:(0,W.jsx)(A,{title:a(`comp:BAIDeleteArtifactModal.OnlyVersionsNotInPULLINGOrSCANNED`),iconProps:{style:{color:o(`--color-info`)}},style:{marginRight:o(`--spacing-2`)}}),showIcon:!0,title:a(`comp:BAIDeleteArtifactModal.ExcludedVersions`,{count:u.length-d.length})}),l&&(0,W.jsx)(F,{artifactFrgmt:l}),(0,W.jsx)(M,{columns:E(f),dataSource:D(u),pagination:{showSizeChanger:!1}})]})})})},J={argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`BAIArtifactRevisionDeleteButtonFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null}],type:`ArtifactRevision`,abstractKey:null};J.hash=`de15aa32192b0f0d63e3bd7f5f90d2b6`;var Y=({revisionsFrgmt:e,...t})=>{let{token:r}=v(),i=(0,U.useFragment)(J,e).some(e=>e.status!==`SCANNED`&&e.status!==`PULLING`),a=t.disabled||t.loading||!i;return(0,W.jsx)(ce,{icon:(0,W.jsx)(n,{size:`1em`}),disabled:a,type:`text`,style:{color:r(a?`--color-text-disabled`:`--color-error`),background:r(a?`--color-bg-container-disabled`:`--color-error-bg`),...t.style},...ee(t,[`style`,`disabled`,`loading`])})},X=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`id`},n={defaultValue:null,kind:`LocalArgument`,name:`limit`},r={defaultValue:null,kind:`LocalArgument`,name:`offset`},i=[{kind:`Variable`,name:`id`,variableName:`id`}],a={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},l=[s,{alias:null,args:null,kind:`ScalarField`,name:`url`,storageKey:null}],u={alias:null,args:null,concreteType:`SourceInfo`,kind:`LinkedField`,name:`registry`,plural:!1,selections:l,storageKey:null},d={alias:null,args:null,concreteType:`SourceInfo`,kind:`LinkedField`,name:`source`,plural:!1,selections:l,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},ee={kind:`Literal`,name:`orderBy`,value:[{direction:`DESC`,field:`VERSION`},{direction:`DESC`,field:`UPDATED_AT`}]},te=[{kind:`Literal`,name:`filter`,value:{status:{equals:`PULLING`}}},ee],p={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},m={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},ne={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},h={alias:null,args:null,kind:`ScalarField`,name:`cursor`,storageKey:null},re={alias:null,args:null,concreteType:`PageInfo`,kind:`LinkedField`,name:`pageInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`endCursor`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`hasNextPage`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`hasPreviousPage`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`startCursor`,storageKey:null}],storageKey:null},g={kind:`ClientExtension`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`__id`,storageKey:null}]},_=[{kind:`Literal`,name:`limit`,value:1},ee],v={alias:null,args:null,kind:`ScalarField`,name:`size`,storageKey:null},y={alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null},ie={args:null,kind:`FragmentSpread`,name:`BAIImportArtifactModalArtifactRevisionFragment`},b=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},ee],ae=[{kind:`Literal`,name:`is_active`,value:!0},{kind:`Literal`,name:`type`,value:[`MODEL_STORE`]}],oe={alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null};return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`ReservoirArtifactDetailPageQuery`,selections:[{alias:null,args:i,concreteType:`Artifact`,kind:`LinkedField`,name:`artifact`,plural:!1,selections:[a,o,s,{args:null,kind:`FragmentSpread`,name:`BAIArtifactTypeTokenFragment`},c,u,d,f,{alias:`pullingArtifactRevisions`,args:te,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`__ReservoirArtifactDetailPage_pullingArtifactRevisions_connection`,plural:!1,selections:[p,{alias:null,args:null,concreteType:`ArtifactRevisionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,m,{args:null,kind:`FragmentSpread`,name:`BAIPullingArtifactRevisionAlertFragment`},ne],storageKey:null},h],storageKey:null},re,g],storageKey:`__ReservoirArtifactDetailPage_pullingArtifactRevisions_connection(filter:{"status":{"equals":"PULLING"}},orderBy:[{"direction":"DESC","field":"VERSION"},{"direction":"DESC","field":"UPDATED_AT"}])`},{alias:`latestVersion`,args:_,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`revisions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ArtifactRevisionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,v,y,m,ie,{args:null,kind:`FragmentSpread`,name:`BAIArtifactRevisionTableLatestRevisionFragment`}],storageKey:null}],storageKey:null}],storageKey:`revisions(limit:1,orderBy:[{"direction":"DESC","field":"VERSION"},{"direction":"DESC","field":"UPDATED_AT"}])`},{alias:null,args:b,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`revisions`,plural:!1,selections:[p,{alias:null,args:null,concreteType:`ArtifactRevisionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,m,{args:null,kind:`FragmentSpread`,name:`BAIArtifactRevisionTableArtifactRevisionFragment`},ie,{args:null,kind:`FragmentSpread`,name:`BAIDeleteArtifactRevisionsModalArtifactRevisionFragment`},{args:null,kind:`FragmentSpread`,name:`BAIArtifactRevisionDeleteButtonFragment`},{args:null,kind:`FragmentSpread`,name:`BAIArtifactRevisionDownloadButtonFragment`},{args:null,kind:`FragmentSpread`,name:`ImportArtifactRevisionToFolderButtonFragment`},{args:null,kind:`FragmentSpread`,name:`ImportArtifactRevisionToFolderModalArtifactRevisionFragment`}],storageKey:null}],storageKey:null}],storageKey:null},{args:null,kind:`FragmentSpread`,name:`BAIImportArtifactModalArtifactFragment`},{args:null,kind:`FragmentSpread`,name:`BAIDeleteArtifactRevisionsModalArtifactFragment`}],storageKey:null},{alias:null,args:ae,concreteType:`Group`,kind:`LinkedField`,name:`groups`,plural:!0,selections:[{args:null,kind:`FragmentSpread`,name:`ImportArtifactRevisionToFolderModalModelStoreProjectsFragment`}],storageKey:`groups(is_active:true,type:["MODEL_STORE"])`}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,r,n,e],kind:`Operation`,name:`ReservoirArtifactDetailPageQuery`,selections:[{alias:null,args:i,concreteType:`Artifact`,kind:`LinkedField`,name:`artifact`,plural:!1,selections:[a,o,s,{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},c,u,d,f,{alias:`pullingArtifactRevisions`,args:te,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`revisions`,plural:!1,selections:[p,{alias:null,args:null,concreteType:`ArtifactRevisionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,m,oe,y,ne],storageKey:null},h],storageKey:null},re,g],storageKey:`revisions(filter:{"status":{"equals":"PULLING"}},orderBy:[{"direction":"DESC","field":"VERSION"},{"direction":"DESC","field":"UPDATED_AT"}])`},{alias:`pullingArtifactRevisions`,args:te,filters:[`filter`,`orderBy`],handle:`connection`,key:`ReservoirArtifactDetailPage_pullingArtifactRevisions`,kind:`LinkedHandle`,name:`revisions`},{alias:`latestVersion`,args:_,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`revisions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ArtifactRevisionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,v,y,m,oe],storageKey:null}],storageKey:null}],storageKey:`revisions(limit:1,orderBy:[{"direction":"DESC","field":"VERSION"},{"direction":"DESC","field":"UPDATED_AT"}])`},{alias:null,args:b,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`revisions`,plural:!1,selections:[p,{alias:null,args:null,concreteType:`ArtifactRevisionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,m,y,v,f,oe],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:ae,concreteType:`Group`,kind:`LinkedField`,name:`groups`,plural:!0,selections:[a,s],storageKey:`groups(is_active:true,type:["MODEL_STORE"])`}]},params:{cacheID:`a6e802855c2409693ae1093619db2233`,id:null,metadata:{connection:[{count:null,cursor:null,direction:`bidirectional`,path:[`artifact`,`pullingArtifactRevisions`]}]},name:`ReservoirArtifactDetailPageQuery`,operationKind:`query`,text:`query ReservoirArtifactDetailPageQuery(
  $id: ID!
  $offset: Int!
  $limit: Int!
  $filter: ArtifactRevisionFilter!
) {
  artifact(id: $id) {
    id
    entityId
    name
    ...BAIArtifactTypeTokenFragment
    description
    registry {
      name
      url
    }
    source {
      name
      url
    }
    updatedAt
    pullingArtifactRevisions: revisions(filter: {status: {equals: PULLING}}, orderBy: [{field: VERSION, direction: DESC}, {field: UPDATED_AT, direction: DESC}]) {
      count
      edges {
        node {
          id
          status
          ...BAIPullingArtifactRevisionAlertFragment
          __typename
        }
        cursor
      }
      pageInfo {
        endCursor
        hasNextPage
        hasPreviousPage
        startCursor
      }
    }
    latestVersion: revisions(limit: 1, orderBy: [{field: VERSION, direction: DESC}, {field: UPDATED_AT, direction: DESC}]) {
      edges {
        node {
          id
          size
          version
          status
          ...BAIImportArtifactModalArtifactRevisionFragment
          ...BAIArtifactRevisionTableLatestRevisionFragment
        }
      }
    }
    revisions(offset: $offset, limit: $limit, orderBy: [{field: VERSION, direction: DESC}, {field: UPDATED_AT, direction: DESC}], filter: $filter) {
      count
      edges {
        node {
          id
          status
          ...BAIArtifactRevisionTableArtifactRevisionFragment
          ...BAIImportArtifactModalArtifactRevisionFragment
          ...BAIDeleteArtifactRevisionsModalArtifactRevisionFragment
          ...BAIArtifactRevisionDeleteButtonFragment
          ...BAIArtifactRevisionDownloadButtonFragment
          ...ImportArtifactRevisionToFolderButtonFragment
          ...ImportArtifactRevisionToFolderModalArtifactRevisionFragment
        }
      }
    }
    ...BAIImportArtifactModalArtifactFragment
    ...BAIDeleteArtifactRevisionsModalArtifactFragment
  }
  groups(is_active: true, type: ["MODEL_STORE"]) {
    ...ImportArtifactRevisionToFolderModalModelStoreProjectsFragment
  }
}

fragment BAIArtifactDescriptionsFragment on Artifact {
  name
  description
  source {
    name
    url
  }
  ...BAIArtifactTypeTokenFragment
}

fragment BAIArtifactRevisionDeleteButtonFragment on ArtifactRevision {
  status
}

fragment BAIArtifactRevisionDownloadButtonFragment on ArtifactRevision {
  status
}

fragment BAIArtifactRevisionTableArtifactRevisionFragment on ArtifactRevision {
  id
  version
  size
  status
  updatedAt
  ...BAIArtifactStatusBadgeFragment
  ...BAIArtifactRevisionDownloadButtonFragment
  ...BAIArtifactRevisionDeleteButtonFragment
}

fragment BAIArtifactRevisionTableLatestRevisionFragment on ArtifactRevision {
  id
}

fragment BAIArtifactStatusBadgeFragment on ArtifactRevision {
  status
}

fragment BAIArtifactTypeTokenFragment on Artifact {
  type
}

fragment BAIDeleteArtifactRevisionsModalArtifactFragment on Artifact {
  id
  ...BAIArtifactDescriptionsFragment
}

fragment BAIDeleteArtifactRevisionsModalArtifactRevisionFragment on ArtifactRevision {
  id
  fieldId
  version
  size
  status
}

fragment BAIImportArtifactModalArtifactFragment on Artifact {
  id
  entityId
  name
  ...BAIArtifactDescriptionsFragment
}

fragment BAIImportArtifactModalArtifactRevisionFragment on ArtifactRevision {
  id
  fieldId
  version
  size
  status
}

fragment BAIPullingArtifactRevisionAlertFragment on ArtifactRevision {
  id
  fieldId
  status
  version
}

fragment ImportArtifactRevisionToFolderButtonFragment on ArtifactRevision {
  status
}

fragment ImportArtifactRevisionToFolderModalArtifactRevisionFragment on ArtifactRevision {
  id
  fieldId
}

fragment ImportArtifactRevisionToFolderModalModelStoreProjectsFragment on Group {
  id
  name
}
`}}})();X.hash=`a67fbf1a7f8fc8cbd337a59681eaab16`;var Z={argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`ImportArtifactRevisionToFolderButtonFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null}],type:`ArtifactRevision`,abstractKey:null};Z.hash=`fb4797e7e04df882a22890d1e13925c2`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Q=({revisionsFrgmt:e,...n})=>{let{token:r}=v(),i=(0,U.useFragment)(Z,e),a=!g(i,e=>e.status===`SCANNED`)||n.disabled||n.loading;return(0,W.jsx)(ce,{icon:(0,W.jsx)(t,{}),disabled:a,type:`text`,style:{color:r(a?`--color-text-disabled`:`--color-info`),background:r(a?`--color-bg-container-disabled`:`--color-info-bg`),...n.style},...ee(n,[`disabled`,`loading`])})},Ie=o(),Le={argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`ImportArtifactRevisionToFolderModalArtifactRevisionFragment`,selections:[{kind:`RequiredField`,field:{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},action:`THROW`},{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],type:`ArtifactRevision`,abstractKey:null};Le.hash=`c861ecf6447307347af2aee9efb8f8fa`;var Re={argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`ImportArtifactRevisionToFolderModalModelStoreProjectsFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],type:`Group`,abstractKey:null};Re.hash=`03c2ef0be48adf59428cecc52d866468`;var ze=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},n=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`ImportArtifactsPayload`,kind:`LinkedField`,name:`importArtifacts`,plural:!1,selections:[{alias:null,args:null,concreteType:`ArtifactRevisionConnection`,kind:`LinkedField`,name:`artifactRevisions`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ArtifactRevisionImportTask`,kind:`LinkedField`,name:`tasks`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`taskId`,storageKey:null},{alias:null,args:null,concreteType:`ArtifactRevision`,kind:`LinkedField`,name:`artifactRevision`,plural:!1,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null},{alias:null,args:null,concreteType:`Artifact`,kind:`LinkedField`,name:`artifact`,plural:!1,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`ImportArtifactRevisionToFolderModalMutation`,selections:n,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`ImportArtifactRevisionToFolderModalMutation`,selections:n},params:{cacheID:`262f08ff2a989f5cccb0d71fe230e8ac`,id:null,metadata:{},name:`ImportArtifactRevisionToFolderModalMutation`,operationKind:`mutation`,text:`mutation ImportArtifactRevisionToFolderModalMutation(
  $input: ImportArtifactsInput!
) {
  importArtifacts(input: $input) {
    artifactRevisions {
      count
    }
    tasks {
      taskId
      artifactRevision {
        id
        version
        artifact {
          id
          entityId
          name
        }
      }
    }
  }
}
`}}})();ze.hash=`259eea7c2fef122ffd906edd5d7b9a4c`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var $=e(i(),1),Be=e=>{"use memo";let t=(0,Ie.c)(113),n,r,i,o;t[0]===e?(n=t[1],r=t[2],i=t[3],o=t[4]):({selectedArtifactRevisionFrgmt:o,modelStoreProjectsFrgmt:r,onOk:i,...n}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=o);let{t:s}=se(),{token:c}=v(),{message:l}=ie.useApp(),u=(0,$.useRef)(null),d=(0,$.useRef)(null),[f,ee]=fe(!1),{toggle:h}=ee,{logger:re}=de(),g=(0,U.useFragment)(Le,o),_=(0,U.useFragment)(Re,r),y=p(te(_,Ve),He),[ae,oe]=(0,$.useState)(),S;t[5]!==_||t[6]!==ae?(S=ne(_,e=>(e==null?void 0:e.id)===ae)??(_==null?void 0:_[0]),t[5]=_,t[6]=ae,t[7]=S):S=t[7];let C=S,[w,T]=(0,U.useMutation)(ze),le;t[8]===g?le=t[9]:(le=p(g,Ue),t[8]=g,t[9]=le);let ue=le,me=ge,E;t[10]===s?E=t[11]:(E=s(`importArtifactRevisionToFolderModal.ImportToFolder`),t[10]=s,t[11]=E);let D;t[12]===s?D=t[13]:(D=s(`importArtifactRevisionToFolderModal.Import`),t[12]=s,t[13]=D);let O;t[14]!==T||t[15]!==g?(O=T||m(g),t[14]=T,t[15]=g,t[16]=O):O=t[16];let k;t[17]!==T||t[18]!==O?(k={loading:T,disabled:O},t[17]=T,t[18]=O,t[19]=k):k=t[19];let A;t[20]!==w||t[21]!==re||t[22]!==l||t[23]!==i||t[24]!==ue||t[25]!==g||t[26]!==s?(A=e=>{var t;(t=u.current)==null||t.validateFields().then(t=>{m(g)?l.error(s(`importArtifactRevisionToFolderModal.NoArtifactsSelected`)):w({variables:{input:{artifactRevisionIds:ue,vfolderId:t.vfolderId||null,options:{force:!0}}},onCompleted:(n,r)=>{var a;if(r&&r.length>0){r.forEach(e=>l.error(e.message??s(`importArtifactRevisionToFolderModal.FailedToImport`)));return}let o=n.importArtifacts;if(!o)l.error(s(`importArtifactRevisionToFolderModal.FailedToImport`));else if(((a=o.artifactRevisions)==null?void 0:a.count)>0){l.success(s(`importArtifactRevisionToFolderModal.SuccessfullyImported`));let n=o.tasks.filter(We).map(Ge);i==null||i(e,n,t.vfolderId)}else l.error(s(`importArtifactRevisionToFolderModal.FailedToImport`))},onError:e=>{l.error(e.message??s(`importArtifactRevisionToFolderModal.FailedToImport`))}})}).catch(e=>{re.error(`ImportArtifactRevisionToFolderModal: Form validation failed`,{error:e})})},t[20]=w,t[21]=re,t[22]=l,t[23]=i,t[24]=ue,t[25]=g,t[26]=s,t[27]=A):A=t[27];let j=L,ve;t[28]===Symbol.for(`react.memo_cache_sentinel`)?(ve=[`onChange`,`onBlur`],t[28]=ve):ve=t[28];let ye=x,M;t[29]===s?M=t[30]:(M=s(`importArtifactRevisionToFolderModal.OverwriteWarning`),t[29]=s,t[30]=M);let N;t[31]===c?N=t[32]:(N=c(`--spacing-5`),t[31]=c,t[32]=N);let P;t[33]===N?P=t[34]:(P={marginBottom:N},t[33]=N,t[34]=P);let F;t[35]!==M||t[36]!==P?(F=(0,W.jsx)(_e,{role:`alert`,status:`warning`,title:M,style:P}),t[35]=M,t[36]=P,t[37]=F):F=t[37];let be=L,xe;t[38]===s?xe=t[39]:(xe=s(`importArtifactRevisionToFolderModal.ModelStoreProject`),t[38]=s,t[39]=xe);let Se=he,Ce=(C==null?void 0:C.id)??void 0,we=m(y),Te=m(y)?`error`:void 0,Ee=m(y)?s(`importArtifactRevisionToFolderModal.FailedToRetrieveModelStoreProject`):void 0,R;t[40]===oe?R=t[41]:(R=e=>{var t;oe(e),(t=u.current)==null||t.setFieldsValue({vfolderId:void 0})},t[40]=oe,t[41]=R);let z;t[42]!==Se||t[43]!==y||t[44]!==Ce||t[45]!==we||t[46]!==Te||t[47]!==Ee||t[48]!==R?(z=(0,W.jsx)(Se,{"data-testid":`import-artifact-model-store-project-select`,value:Ce,options:y,disabled:we,status:Te,tooltip:Ee,popupMatchSelectWidth:!1,onChange:R}),t[42]=Se,t[43]=y,t[44]=Ce,t[45]=we,t[46]=Te,t[47]=Ee,t[48]=R,t[49]=z):z=t[49];let B;t[50]!==be.Item||t[51]!==xe||t[52]!==z?(B=(0,W.jsx)(be.Item,{label:xe,children:z}),t[50]=be.Item,t[51]=xe,t[52]=z,t[53]=B):B=t[53];let V;t[54]===s?V=t[55]:(V=s(`importArtifactRevisionToFolderModal.FolderMountForModelStore`),t[54]=s,t[55]=V);let ke;t[56]===Symbol.for(`react.memo_cache_sentinel`)?(ke=[{required:!0}],t[56]=ke):ke=t[56];let H;t[57]===s?H=t[58]:(H=s(`importArtifactRevisionToFolderModal.FolderMountForModelStore`),t[57]=s,t[58]=H);let Ae=!(C!=null&&C.id),je;t[59]===C?je=t[60]:(je={project:C!=null&&C.id?[{value:C.id}]:[]},t[59]=C,t[60]=je);let G;t[61]!==H||t[62]!==Ae||t[63]!==je?(G=(0,W.jsx)(L.Item,{name:`vfolderId`,noStyle:!0,children:(0,W.jsx)(I,{ref:d,label:H,isLabelHidden:!0,filter:pe,isDisabled:Ae,scope:je})}),t[61]=H,t[62]=Ae,t[63]=je,t[64]=G):G=t[64];let K;t[65]===s?K=t[66]:(K=s(`importArtifactRevisionToFolderModal.FailedToRetrieveModelStoreProject`),t[65]=s,t[66]=K);let Me=!(C!=null&&C.id),Ne;t[67]===Symbol.for(`react.memo_cache_sentinel`)?(Ne=(0,W.jsx)(a,{}),t[67]=Ne):Ne=t[67];let Pe=!(C!=null&&C.id),q;t[68]===h?q=t[69]:(q=()=>{h()},t[68]=h,t[69]=q);let Fe;t[70]!==Pe||t[71]!==q?(Fe=(0,W.jsx)(ce,{icon:Ne,"data-testid":`import-artifact-create-folder-button`,disabled:Pe,onClick:q}),t[70]=Pe,t[71]=q,t[72]=Fe):Fe=t[72];let J;t[73]!==K||t[74]!==Me||t[75]!==Fe?(J=(0,W.jsx)(b,{content:K,isEnabled:Me,children:Fe}),t[73]=K,t[74]=Me,t[75]=Fe,t[76]=J):J=t[76];let Y;t[77]!==G||t[78]!==J?(Y=(0,W.jsxs)(x,{gap:`xs`,align:`center`,children:[G,J]}),t[77]=G,t[78]=J,t[79]=Y):Y=t[79];let X;t[80]!==V||t[81]!==Y?(X=(0,W.jsx)(L.Item,{label:V,name:`vfolderId`,rules:ke,children:Y}),t[80]=V,t[81]=Y,t[82]=X):X=t[82];let Z;t[83]!==ye||t[84]!==F||t[85]!==B||t[86]!==X?(Z=(0,W.jsxs)(ye,{direction:`column`,align:`stretch`,children:[F,B,X]}),t[83]=ye,t[84]=F,t[85]=B,t[86]=X,t[87]=Z):Z=t[87];let Q;t[88]!==j||t[89]!==ve||t[90]!==Z?(Q=(0,W.jsx)(j,{ref:u,layout:`vertical`,preserve:!1,validateTrigger:ve,children:Z}),t[88]=j,t[89]=ve,t[90]=Z,t[91]=Q):Q=t[91];let Be;t[92]!==me||t[93]!==n||t[94]!==E||t[95]!==Q||t[96]!==D||t[97]!==k||t[98]!==A?(Be=(0,W.jsx)(me,{title:E,okText:D,centered:!0,...n,okButtonProps:k,onOk:A,children:Q}),t[92]=me,t[93]=n,t[94]=E,t[95]=Q,t[96]=D,t[97]=k,t[98]=A,t[99]=Be):Be=t[99];let Ke;t[100]===C?Ke=t[101]:(Ke=C??{},t[100]=C,t[101]=Ke);let qe;t[102]===Ke?qe=t[103]:(qe=De(Ke),t[102]=Ke,t[103]=qe);let Je;t[104]===h?Je=t[105]:(Je=e=>{if(h(),e){var t,n;(t=u.current)==null||t.setFieldsValue({vfolderId:e.entityId}),(n=d.current)==null||n.refetch()}},t[104]=h,t[105]=Je);let Ye;t[106]!==f||t[107]!==qe||t[108]!==Je?(Ye=(0,W.jsx)(Oe,{open:f,project:qe,initialValidate:!0,folderType:`model_project`,onRequestClose:Je}),t[106]=f,t[107]=qe,t[108]=Je,t[109]=Ye):Ye=t[109];let Xe;return t[110]!==Be||t[111]!==Ye?(Xe=(0,W.jsxs)(W.Fragment,{children:[Be,Ye]}),t[110]=Be,t[111]=Ye,t[112]=Xe):Xe=t[112],Xe};function Ve(e){return!!(e!=null&&e.id)}function He(e){return{label:e.name,value:e.id}}function Ue(e){return e.fieldId}function We(e){return e.taskId!=null}function Ge(e){let t=e.artifactRevision.artifact;return{taskId:e.taskId,version:e.artifactRevision.version,artifact:{id:t.entityId,name:t.name??``}}}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
H.default.extend(Ae.default);var Ke=()=>{var e,t,n,i,a,o;let{token:s}=v(),{t:f}=se(),ee=R(`artifact`),{upsertNotification:ne}=u(),{artifactId:g}=d(),[y,ie]=c(le),[b,S]=(0,$.useState)([]),[ce,C]=(0,$.useState)([]),[ue,de]=(0,$.useState)([]),[fe,pe]=(0,$.useState)([]),[E,he]=ye({filter:ve(e=>e).withDefault({})},{history:`replace`}),O=JSON.stringify(E.filter),{baiPaginationOption:A,tablePaginationOption:ge,setTablePaginationOption:_e}=B({current:1,pageSize:10}),M=(0,$.useMemo)(()=>({id:g??``,offset:A.offset,limit:A.limit,filter:JSON.parse(O||`{}`)}),[g,A.limit,A.offset,O]),N=(0,$.useDeferredValue)(M),F=(0,$.useDeferredValue)(y),{artifact:I,groups:we}=(0,U.useLazyLoadQuery)(X,N,{fetchKey:F===`first`?void 0:F,fetchPolicy:F===`first`?`store-and-network`:`network-only`}),L=I==null||(e=I.latestVersion)==null||(e=e.edges[0])==null?void 0:e.node,Te=D(I==null||(t=I.pullingArtifactRevisions)==null?void 0:t.edges.map(e=>e==null?void 0:e.node)),De={key:`control`,title:f(`general.Control`),fixed:!0,required:!0,render:(e,t)=>{var n;let r=t.status;return(0,W.jsxs)(x,{gap:`xs`,children:[(0,W.jsx)(P,{size:`small`,title:f(`reservoirPage.PullThisVersion`),revisionsFrgmt:[t],loading:r===`PULLING`||r===`VERIFYING`,onClick:()=>{var e;I==null||(e=I.revisions)==null||(e=e.edges)==null||e.forEach(e=>{e.node.id===t.id&&de([e.node])})}}),(0,W.jsx)(Q,{size:`small`,title:f(`importArtifactRevisionToFolderModal.ImportToFolder`),revisionsFrgmt:p(te(I==null||(n=I.revisions)==null?void 0:n.edges,e=>e.node.id===t.id),`node`),onClick:()=>{var e;I==null||(e=I.revisions)==null||(e=e.edges)==null||e.forEach(e=>{e.node.id===t.id&&pe([e.node])})}}),(0,W.jsx)(Y,{size:`small`,title:f(`reservoirPage.RemoveThisVersion`),revisionsFrgmt:[t],onClick:()=>{var e;I==null||(e=I.revisions)==null||(e=e.edges)==null||e.forEach(e=>{e.node.id===t.id&&C([e.node])})}})]})}};return(0,W.jsxs)(`div`,{children:[(0,W.jsxs)(x,{align:`center`,style:{marginBottom:s(`--spacing-6`)},justify:`between`,children:[(0,W.jsxs)(x,{align:`center`,gap:`xs`,children:[(0,W.jsx)(ae,{level:3,children:I==null?void 0:I.name}),I&&(0,W.jsx)(be,{artifactTypeFrgmt:I})]}),(0,W.jsx)(z,{settingId:`reservoir-artifact-detail`,value:y,loading:F!==y,onChange:()=>{ie()}})]}),Te.length>0&&(0,W.jsx)(x,{direction:`column`,gap:`sm`,align:`stretch`,style:{marginBottom:s(`--spacing-5`)},children:Te.map(e=>(0,W.jsx)(Me,{pullingArtifactRevisionFrgmt:e,onOk:()=>{ie()}},e.id))}),(0,W.jsxs)(Ee,{title:f(`reservoirPage.BasicInformation`),showDivider:!0,extra:(0,W.jsx)(oe,{variant:`primary`,icon:(0,W.jsx)(r,{size:16}),onClick:()=>{L&&de([L])},isDisabled:!L||L.status!==`SCANNED`,label:L?f(`reservoirPage.PullLatestVersion`,{version:L.version}):`N/A`}),style:{marginBottom:s(`--spacing-5`)},children:[(0,W.jsxs)(T,{columns:2,children:[(0,W.jsx)(w,{label:f(`reservoirPage.Name`),children:I==null?void 0:I.name}),(0,W.jsx)(w,{label:f(`reservoirPage.Type`),children:I&&(0,W.jsx)(be,{artifactTypeFrgmt:I})}),(0,W.jsx)(w,{label:f(`reservoirPage.Size`),children:(0,W.jsx)(j,{monospace:!0,children:L!=null&&L.size?(n=me(L.size,`auto`))==null?void 0:n.displayValue:`N/A`})}),(0,W.jsx)(w,{label:f(`reservoirPage.Source`),children:I!=null&&I.source?(0,W.jsx)(l,{href:I.source.url??``,target:`_blank`,children:I.source.name||`N/A`}):`N/A`}),(0,W.jsx)(w,{label:f(`reservoirPage.Registry`),children:(0,W.jsx)(_,{children:I!=null&&I.registry?`${I.registry.name} (${I.registry.url})`:`N/A`})})]}),(0,W.jsxs)(T,{columns:`single`,children:[(0,W.jsx)(w,{label:f(`reservoirPage.LastUpdated`),children:I!=null&&I.updatedAt?(0,H.default)(I==null?void 0:I.updatedAt).format(`lll`):`N/A`}),(0,W.jsx)(w,{label:f(`reservoirPage.Description`),children:I!=null&&I.description?(0,W.jsx)(_,{as:`p`,display:`block`,children:I.description}):`N/A`}),ee&&I&&(0,W.jsx)(w,{label:f(`entityLabel.Labels`),children:(0,W.jsx)(Se,{entityType:`artifact`,entityId:I.entityId,name:I.name})})]})]}),(0,W.jsx)(Ee,{title:f(`reservoirPage.VersionList`),showDivider:!0,style:{marginBottom:s(`--spacing-5`)},styles:{body:{padding:`${s(`--spacing-3`)} ${s(`--spacing-6`)} ${s(`--spacing-6`)} ${s(`--spacing-6`)}`}},children:(0,W.jsxs)(x,{direction:`column`,gap:`sm`,align:`stretch`,children:[(0,W.jsxs)(x,{align:`stretch`,justify:`between`,children:[(0,W.jsx)(k,{combinationMode:`AND`,onChange:e=>{he({filter:e??{}})},filterProperties:[{fixedOperator:`equals`,propertyLabel:f(`reservoirPage.Status`),key:`status`,type:`enum`,options:p([`SCANNED`,`PULLING`,`PULLED`,`VERIFYING`,`NEEDS_APPROVAL`,`FAILED`,`AVAILABLE`,`REJECTED`],e=>({label:e,value:e}))},{fixedOperator:`contains`,propertyLabel:f(`reservoirPage.Version`),key:`version`,type:`string`},{propertyLabel:f(`reservoirPage.Size`),key:`size`,type:`number`,operators:[`equals`,`greaterThan`,`greaterOrEqual`,`lessThan`,`lessOrEqual`]}]}),b.length>0?(0,W.jsxs)(x,{gap:`xs`,children:[(0,W.jsxs)(_,{children:[b.length,` selected`]}),(0,W.jsx)(P,{type:`default`,title:f(`reservoirPage.PullSelectedVersions`),revisionsFrgmt:b.flatMap(e=>e.data),onClick:()=>{I&&de(b.flatMap(e=>e.data))}}),(0,W.jsx)(Q,{type:`default`,title:f(`importArtifactRevisionToFolderModal.ImportToFolder`),revisionsFrgmt:b.flatMap(e=>e.data),onClick:()=>{I&&pe(h(b,e=>e.data))}}),(0,W.jsx)(Y,{title:f(`reservoirPage.RemoveSelectedVersions`),style:{borderColor:s(`--color-border-emphasized`)},revisionsFrgmt:b.flatMap(e=>e.data),onClick:()=>{I&&C(b.flatMap(e=>e.data))}})]}):null]}),(0,W.jsx)(je,{artifactRevisionFrgmt:D(I==null||(i=I.revisions)==null||(i=i.edges)==null?void 0:i.map(e=>e.node)),latestRevisionFrgmt:I==null||(a=I.latestVersion)==null||(a=a.edges[0])==null?void 0:a.node,loading:N!==M,pagination:{current:ge.current,pageSize:ge.pageSize,total:(I==null||(o=I.revisions)==null?void 0:o.count)??0,onChange:(e,t)=>{re(e)&&re(t)&&_e({current:e,pageSize:t})}},onRow:e=>({onClick:t=>{var n;t.stopPropagation();let r=t.target;if(r.closest(`button`)||r.closest(`a`)||!I)return;let i=(n=I.revisions)==null||(n=n.edges.find(t=>t.node.id===e.id))==null?void 0:n.node;i&&S(t=>{let n=t.filter(t=>t.id!==e.id);return n.length===t.length?[...t,{id:e.id,data:i}]:n})}}),rowSelection:{type:`checkbox`,onChange:e=>{if(!(I!=null&&I.revisions))return;let t=I.revisions,n=t.edges.map(e=>e.node.id);S(r=>{let i=r.filter(e=>!n.includes(e.id)),a=t.edges.filter(t=>e.includes(t.node.id)).map(e=>({id:e.node.id,data:e.node}));return i.concat(a)})},selectedRowKeys:b.map(e=>e.id)},customizeColumns:e=>[e[0],e[1],De,...e.slice(2)]})]})}),(0,W.jsx)(xe,{selectedArtifactFrgmt:I??null,selectedArtifactRevisionFrgmt:ue,open:!!I&&!m(ue),connectionIds:I!=null&&I.pullingArtifactRevisions?[I.pullingArtifactRevisions.__id]:void 0,onOk:(e,t)=>{de([]),t.forEach(e=>{ne({message:f(`reservoirPage.PullingArtifact`,{name:e.artifact.name,version:e.version}),type:`info`,open:!0,duration:0,backgroundTask:{status:`pending`,taskId:e.taskId,promise:null,percent:0,onChange:{resolved:(t,n)=>({type:`success`,message:f(`reservoirPage.SuccessFullyPulledArtifact`,{name:e.artifact.name,version:e.version}),showIcon:!0,toText:f(`reservoirPage.GoToArtifact`),to:Ce(`admin`,`reservoir/${e.artifact.id}`)}),rejected:(t,n)=>f(`reservoirPage.FailedToPullArtifact`,{name:e.artifact.name,version:e.version})}}})})},onCancel:()=>{de([])}}),(0,W.jsx)(Fe,{selectedArtifactFrgmt:I??null,selectedArtifactRevisionFrgmt:ce,onOk:()=>{C([])},onCancel:()=>{C([])},open:!!I&&!m(ce)}),(0,W.jsx)(Be,{selectedArtifactRevisionFrgmt:fe,modelStoreProjectsFrgmt:D(we??[]),onOk:(e,t,n)=>{pe([]),ie(),t.forEach(e=>{ne({message:f(`importArtifactRevisionToFolderModal.ImportingArtifact`,{name:e.artifact.name,version:e.version}),type:`info`,open:!0,duration:0,backgroundTask:{status:`pending`,taskId:e.taskId,promise:null,percent:0,onChange:{resolved:(t,r)=>({type:`success`,message:f(`importArtifactRevisionToFolderModal.SuccessfullyImportedArtifact`,{name:e.artifact.name,version:e.version}),showIcon:!0,toText:f(n?`data.folders.OpenAFolder`:`reservoirPage.GoToArtifact`),to:n?{search:new URLSearchParams({folder:n}).toString()}:`/reservoir/${e.artifact.id}`}),rejected:(t,n)=>f(`importArtifactRevisionToFolderModal.FailedToImportArtifact`,{name:e.artifact.name,version:e.version})}}})})},onCancel:()=>{pe([])},open:!!I&&!m(fe)})]})};export{Ke as default};
