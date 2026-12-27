// Package gpufit counts the GPU devices of a node that are free per device model and memory, and
// picks the node and the group that meet the requests of kernels (BEP-1105). The session
// placement, the schedule computation and the device status of a resource group share it: their
// stores read store/common/devicecount, convert it to Device and Hold and return the types here.
package gpufit
