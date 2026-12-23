// Package deploymentgroupmachine is the Machine of the deployment group. It runs the
// operations of `store/worker/deploymentgroup` through Store and decides the result of each
// row from the facts they return.
//
// Steps: finish_creating (every component ready) and fail_creating (a component late) from
// creating, begin_terminating from creating, ready and failed, finish_terminating once no
// deployment of a component lives and no removed component is left.
//
// Actions: create_components and mark_ready (creating, ready), fail_components (ready), and
// end_components (creating, ready, failed, terminating): the termination of the deployments in
// the reverse order of the dependencies and the deletion of removed components.
//
// As for every Action (internal/reconcile), a group whose Action returned Applied is left out
// of it for Options.PollInterval (1 minute by default), so each stage of the dependencies can
// take that much longer. The dependency timeout is measured from database times: one near the
// poll interval can end a component that was made late.
package deploymentgroupmachine
