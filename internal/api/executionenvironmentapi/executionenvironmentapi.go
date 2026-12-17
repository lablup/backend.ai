// Package executionenvironmentapi holds the operations of the execution environment the REST
// handler and the GraphQL resolver call.
package executionenvironmentapi

import (
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
)

// Ops are the operations of the execution environment the API calls. The store methods
// document the permission and the failures of each.
type Ops interface {
	capability.Creator[executionenvironment.CreateInput, executionenvironment.ExecutionEnvironment]
	capability.Getter[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment]
	capability.Updater[entity.ExecutionEnvironmentID, executionenvironment.UpdateInput, executionenvironment.UpdateItem, executionenvironment.ExecutionEnvironment]
	capability.Purger[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment]
	capability.GlobalOffsetSearcher[executionenvironment.SearchInput, executionenvironment.ExecutionEnvironment]
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(executionenvironment.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
