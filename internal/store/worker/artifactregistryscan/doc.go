// Package workerartifactregistryscan is the store of the scan Machine of the artifact
// registry. Each method is one transaction that checks the condition of its transition again
// under the row lock, writes the change with its history row and returns what it moved.
//
// A scan runs as a storage operation, registered in runtime_objects under
// artifactregistry.ScanObjectID when the scan begins. finish_scan reads its observation and
// upserts the artifacts and the revisions the scan found. A scan that imports a model also
// requests the import of its revision with the credential of the scan, and settles on the
// revision.
package workerartifactregistryscan
