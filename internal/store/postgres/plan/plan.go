// Package plan reads the result of EXPLAIN (FORMAT JSON).
package plan

import (
	"encoding/json"
	"fmt"
)

type planNode struct {
	NodeType     string     `json:"Node Type"`
	RelationName string     `json:"Relation Name"`
	Plans        []planNode `json:"Plans"`
}

// SeqScans returns the relation of every Seq Scan, at any depth, in the result of
// EXPLAIN (FORMAT JSON): CTEs, subqueries and joins included.
func SeqScans(plan []byte) ([]string, error) {
	var results []struct{ Plan planNode }
	if err := json.Unmarshal(plan, &results); err != nil {
		return nil, fmt.Errorf("parse the plan: %w", err)
	}
	var rels []string
	var walk func(n planNode)
	walk = func(n planNode) {
		if n.NodeType == "Seq Scan" {
			rels = append(rels, n.RelationName)
		}
		for _, c := range n.Plans {
			walk(c)
		}
	}
	for _, r := range results {
		walk(r.Plan)
	}
	return rels, nil
}
