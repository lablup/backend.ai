// Package replicagroupmachine is the Machine of the replica group. It runs the operations of
// `store/worker/deployment` through Store and decides the result of each row from the facts
// they return.
//
// Steps: begin_deploying, finish_deploying, finish_rolling_back, begin_terminating and
// finish_terminating. In deploying, begin_terminating comes first, then finish_rolling_back.
//
// Actions: step (deploying) sets the next counts of the rolling deployment, align (ready) sets
// the counts of the primary group to the replica count, scale (deploying and ready) makes and
// ends the replicas to match the counts.
package replicagroupmachine
